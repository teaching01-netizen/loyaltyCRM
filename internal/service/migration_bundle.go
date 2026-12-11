package service

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Bundle format (doc 09): one zip holding manifest.json plus one CSV per
// entity (store.BundleSpecs) and media-index.csv. Caps are enforced before
// any byte is trusted (INV-3): entry allowlist, count/size ceilings, then
// SHA-256 verification of every file against the manifest. A bundle that
// fails any check applies zero rows because ParseBundleZip returns nothing.

const BundleSchemaVersion = 1

const (
	maxBundleBytes       = 64 << 20
	maxBundleFileBytes   = 64 << 20
	maxBundleTotalBytes  = 256 << 20
	maxBundleEntries     = 16
	mediaIndexFile       = "media-index.csv"
	mediaIndexColumns    = "id,filename,content_type,byte_size,sha256,created_at"
	bundleManifestFile   = "manifest.json"
	bundleSourceInstance = "checkin"
)

// BundleManifest is the zip's contract file.
type BundleManifest struct {
	SchemaVersion  int             `json:"schemaVersion"`
	GeneratedAt    string          `json:"generatedAt"`
	Range          BundleRange     `json:"range"`
	SourceInstance string          `json:"sourceInstance"`
	Files          []BundleFileRef `json:"files"`
}

// BundleRange is the export window (dates are Asia/Bangkok calendar days).
type BundleRange struct {
	From string `json:"from"`
	To   string `json:"to"`
	TZ   string `json:"tz"`
}

// BundleFileRef is one file's row count and hash.
type BundleFileRef struct {
	Name   string `json:"name"`
	Rows   int    `json:"rows"`
	SHA256 string `json:"sha256"`
}

// QuarantineNote is one row refused at parse time (the diff adds more).
type QuarantineNote struct {
	Entity string
	Key    string
	Reason string
}

func bundleCSVBytes(header []string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	if err := w.WriteAll(rows); err != nil {
		return nil, err
	}
	w.Flush()
	return buf.Bytes(), nil
}

func hashHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// BuildBundleZip renders files (spec file -> data rows, no header) plus the
// media index into a deterministic zip: fixed entry order, zip timestamps
// pinned to generatedAt, so the same rows re-export byte-identical.
func BuildBundleZip(files map[string][][]string, generatedAt time.Time, rng BundleRange) ([]byte, BundleManifest, error) {
	names := []string{}
	payloads := map[string][]byte{}
	for _, sp := range store.BundleSpecs {
		b, err := bundleCSVBytes(sp.Columns, files[sp.File])
		if err != nil {
			return nil, BundleManifest{}, err
		}
		payloads[sp.File] = b
		names = append(names, sp.File)
	}
	mediaHeader := strings.Split(mediaIndexColumns, ",")
	mb, err := bundleCSVBytes(mediaHeader, files[mediaIndexFile])
	if err != nil {
		return nil, BundleManifest{}, err
	}
	payloads[mediaIndexFile] = mb
	names = append(names, mediaIndexFile)

	manifest := BundleManifest{
		SchemaVersion:  BundleSchemaVersion,
		GeneratedAt:    generatedAt.UTC().Format(time.RFC3339),
		Range:          rng,
		SourceInstance: bundleSourceInstance,
	}
	rowCount := func(name string) int {
		if name == mediaIndexFile {
			return len(files[mediaIndexFile])
		}
		return len(files[name])
	}
	for _, n := range names {
		manifest.Files = append(manifest.Files, BundleFileRef{Name: n, Rows: rowCount(n), SHA256: hashHex(payloads[n])})
	}
	manBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, BundleManifest{}, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name string, b []byte) error {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: generatedAt.UTC()}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
	for _, n := range names {
		if err := write(n, payloads[n]); err != nil {
			return nil, BundleManifest{}, err
		}
	}
	if err := write(bundleManifestFile, append(manBytes, '\n')); err != nil {
		return nil, BundleManifest{}, err
	}
	if err := zw.Close(); err != nil {
		return nil, BundleManifest{}, err
	}
	return buf.Bytes(), manifest, nil
}

func bundleAllowedNames() map[string]store.BundleSpec {
	allowed := map[string]store.BundleSpec{}
	for _, sp := range store.BundleSpecs {
		allowed[sp.File] = sp
	}
	return allowed
}

// ParseBundleZip validates and parses one uploaded bundle. It returns the
// valid rows per spec file (headers consumed), the manifest, and the rows it
// quarantined with reasons. Any structural failure — oversize, unknown or
// traversal entry, hash or row-count mismatch, wrong schema version, bad
// header — is an error and nothing is staged (INV-3).
func ParseBundleZip(data []byte) (map[string][][]string, BundleManifest, []QuarantineNote, error) {
	if len(data) > maxBundleBytes {
		return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle is larger than 64 MiB.")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That file is not a readable bundle zip.")
	}
	if len(zr.File) > maxBundleEntries {
		return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle has too many files.")
	}
	allowed := bundleAllowedNames()
	entries := map[string][]byte{}
	var total uint64
	seen := map[string]bool{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := f.Name
		if name != bundleManifestFile && name != mediaIndexFile {
			if _, ok := allowed[name]; !ok {
				// Allowlist matching is also the traversal defence: entry
				// names are never joined into paths, and anything that is
				// not exactly a known file is refused.
				return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle contains an unexpected file: "+name)
			}
		}
		if seen[name] {
			return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle contains a duplicate file: "+name)
		}
		seen[name] = true
		if f.UncompressedSize64 > maxBundleFileBytes {
			return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle contains a file that is too large.")
		}
		total += f.UncompressedSize64
		if total > maxBundleTotalBytes {
			return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle expands beyond the size limit.")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle could not be read.")
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxBundleFileBytes+1))
		rc.Close()
		if err != nil || len(b) > maxBundleFileBytes {
			return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle could not be read.")
		}
		entries[name] = b
	}
	manBytes, ok := entries[bundleManifestFile]
	if !ok {
		return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle has no manifest.json.")
	}
	var manifest BundleManifest
	if err := json.Unmarshal(manBytes, &manifest); err != nil {
		return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle's manifest is not readable.")
	}
	if manifest.SchemaVersion != BundleSchemaVersion {
		return nil, BundleManifest{}, nil, errs.FieldValidation("file",
			fmt.Sprintf("That bundle is schema version %d; this build reads version %d.", manifest.SchemaVersion, BundleSchemaVersion))
	}
	byName := map[string]BundleFileRef{}
	for _, fr := range manifest.Files {
		if _, dup := byName[fr.Name]; dup {
			return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle's manifest lists a file twice.")
		}
		byName[fr.Name] = fr
	}
	for name := range entries {
		if name == bundleManifestFile {
			continue
		}
		if _, ok := byName[name]; !ok {
			return nil, BundleManifest{}, nil, errs.FieldValidation("file", "That bundle contains a file its manifest does not list: "+name)
		}
	}

	files := map[string][][]string{}
	var notes []QuarantineNote
	verify := func(name string, header []string, spec *store.BundleSpec) error {
		fr, ok := byName[name]
		raw, present := entries[name]
		if !present {
			if spec != nil {
				return errs.FieldValidation("file", "That bundle is missing "+name+".")
			}
			return nil // media index is optional
		}
		if !ok {
			return errs.FieldValidation("file", "That bundle's manifest does not list "+name+".")
		}
		if hashHex(raw) != strings.ToLower(fr.SHA256) {
			return errs.FieldValidation("file", "That bundle's "+name+" does not match its manifest hash. Nothing was imported.")
		}
		r := csv.NewReader(bytes.NewReader(raw))
		r.FieldsPerRecord = -1
		recs, err := r.ReadAll()
		if err != nil || len(recs) == 0 {
			return errs.FieldValidation("file", "That bundle's "+name+" is not readable CSV.")
		}
		if !equalStrings(recs[0], header) {
			return errs.FieldValidation("file", "That bundle's "+name+" has unexpected columns.")
		}
		rows := recs[1:]
		if len(rows) != fr.Rows {
			return errs.FieldValidation("file", "That bundle's "+name+" row count does not match its manifest.")
		}
		if spec == nil {
			files[name] = rows
			return nil
		}
		valid, quar := validateBundleRows(*spec, rows)
		files[name] = valid
		notes = append(notes, quar...)
		return nil
	}
	for _, sp := range store.BundleSpecs {
		spec := sp
		if err := verify(sp.File, sp.Columns, &spec); err != nil {
			return nil, BundleManifest{}, nil, err
		}
	}
	if err := verify(mediaIndexFile, strings.Split(mediaIndexColumns, ","), nil); err != nil {
		return nil, BundleManifest{}, nil, err
	}
	if files[mediaIndexFile] == nil {
		files[mediaIndexFile] = [][]string{}
	}
	return files, manifest, notes, nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// --- row validation -----------------------------------------------------------
// Parse-time quarantine: a row that cannot be cast by the apply SQL (bad
// uuid/int/bool/timestamp), violates a check the database would enforce
// (zero ledger points, bad W-code, bad phone), or lacks a required field
// never reaches staging. Reference/key collisions are the diff's job.

var (
	wcodeRe = regexp.MustCompile(`^W[0-9]{6}$`)
	phoneRe = regexp.MustCompile(`^[0-9]{10}$`)
)

var uuidColumns = map[string]bool{
	"student_id": true, "teacher_id": true, "created_by": true, "updated_by": true,
	"enrolled_by": true, "actor_id": true, "resolved_by": true, "closed_by": true,
}
var intColumns = map[string]bool{
	"role_id": true, "campaign_id": true, "course_id": true, "session_id": true,
	"reward_id": true, "redemption_id": true, "corrects_entry_id": true,
	"campaign_limit": true, "limit_per_student": true, "limit_participation_points": true,
	"points": true, "ordering": true, "seq": true, "qr_rotation": true,
}
var bigintIDEntities = map[string]bool{
	"roles": true, "campaigns": true, "courses": true, "rewards": true,
	"sessions": true, "checkins": true, "ledger": true, "redemptions": true,
}
var uuidIDEntities = map[string]bool{"users": true, "students": true}
var tsColumns = map[string]bool{
	"created_at": true, "updated_at": true, "terminated_at": true, "expires_at": true,
	"enrolled_at": true, "starts_at": true, "ends_at": true, "closed_at": true,
	"checked_in_at": true, "resolved_at": true,
}
var dateColumns = map[string]bool{"starts_on": true, "ends_on": true}

func parseBundleTS(v string) bool {
	if v == "" {
		return true
	}
	if _, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return true
	}
	_, err := time.Parse("2006-01-02 15:04:05", v)
	return err == nil
}

func rowKey(entity string, cols []string, row []string) string {
	idx := map[string]int{}
	for i, c := range cols {
		idx[c] = i
	}
	get := func(c string) string {
		if i, ok := idx[c]; ok && i < len(row) {
			return row[i]
		}
		return ""
	}
	switch entity {
	case "students":
		return get("wcode")
	case "users":
		return get("email")
	case "campaigns":
		if get("code") != "" {
			return get("code")
		}
		return get("id")
	case "enrollments":
		return get("course_id") + ":" + get("student_id")
	case "course_campaigns":
		return get("course_id") + ":" + get("campaign_id") + ":" + get("purpose")
	case "checkins":
		return get("session_id") + ":" + get("student_id")
	default:
		return get("id")
	}
}

func validateBundleRows(spec store.BundleSpec, rows [][]string) ([][]string, []QuarantineNote) {
	valid := make([][]string, 0, len(rows))
	var notes []QuarantineNote
	colIdx := map[string]int{}
	for i, c := range spec.Columns {
		colIdx[c] = i
	}
	quar := func(row []string, reason string) {
		key := rowKey(spec.Entity, spec.Columns, row)
		if key == "" && len(row) > 0 {
			key = row[0]
		}
		notes = append(notes, QuarantineNote{Entity: spec.Entity, Key: key, Reason: reason})
	}
	for _, row := range rows {
		if len(row) != len(spec.Columns) {
			quar(row, "wrong number of columns")
			continue
		}
		get := func(c string) string { return row[colIdx[c]] }
		reason := ""
		// id columns by entity family.
		if bigintIDEntities[spec.Entity] {
			if _, err := strconv.ParseInt(get("id"), 10, 64); err != nil {
				reason = "id is not a number"
			}
		} else if uuidIDEntities[spec.Entity] {
			if _, err := uuid.Parse(get("id")); err != nil {
				reason = "id is not a valid identifier"
			}
		}
		if reason == "" {
		outer:
			for i, col := range spec.Columns {
				v := row[i]
				switch {
				case uuidColumns[col]:
					if v != "" {
						if _, err := uuid.Parse(v); err != nil {
							reason = col + " is not a valid identifier"
							break outer
						}
					}
				case intColumns[col]:
					if v != "" {
						if _, err := strconv.ParseInt(v, 10, 64); err != nil {
							reason = col + " is not a whole number"
							break outer
						}
					}
				case col == "is_active":
					if v != "true" && v != "false" {
						reason = "is_active must be true or false"
						break outer
					}
				case tsColumns[col]:
					if !parseBundleTS(v) {
						reason = col + " is not a readable timestamp"
						break outer
					}
				case dateColumns[col]:
					if _, err := time.Parse("2006-01-02", v); err != nil {
						reason = col + " is not a readable date"
						break outer
					}
				}
			}
		}
		if reason == "" {
			reason = validateBundleRowRules(spec.Entity, colIdx, row)
		}
		if reason != "" {
			quar(row, reason)
			continue
		}
		valid = append(valid, row)
	}
	return valid, notes
}

func validateBundleRowRules(entity string, idx map[string]int, row []string) string {
	get := func(c string) string {
		if i, ok := idx[c]; ok {
			return row[i]
		}
		return ""
	}
	switch entity {
	case "students":
		if !wcodeRe.MatchString(get("wcode")) {
			return "bad W-code"
		}
		if get("first_name_en") == "" || get("last_name_en") == "" {
			return "missing name"
		}
		if get("phone") != "" && !phoneRe.MatchString(get("phone")) {
			return "bad phone format"
		}
		if get("parent_phone") != "" && !phoneRe.MatchString(get("parent_phone")) {
			return "bad parent phone format"
		}
	case "users":
		if get("email") == "" || get("full_name") == "" || get("password_hash") == "" || get("role_id") == "" {
			return "missing email, name, password hash, or role"
		}
	case "roles":
		if get("name") == "" {
			return "missing role name"
		}
	case "campaigns":
		pts, _ := strconv.Atoi(get("points"))
		if pts <= 0 {
			return "points must be positive"
		}
		switch get("kind") {
		case "attendance", "enrollment", "normal", "specify_course":
		default:
			return "unknown campaign kind"
		}
		if get("name") == "" {
			return "missing campaign name"
		}
	case "courses":
		if get("name") == "" || get("starts_on") == "" || get("ends_on") == "" {
			return "missing name or cycle dates"
		}
		if get("ends_on") < get("starts_on") {
			return "cycle ends before it starts"
		}
	case "rewards":
		pts, _ := strconv.Atoi(get("points"))
		if pts <= 0 {
			return "points must be positive"
		}
		if get("starts_on") == "" || get("ends_on") == "" || get("ends_on") < get("starts_on") {
			return "missing or inverted reward window"
		}
	case "sessions":
		switch get("status") {
		case "scheduled", "live", "closed", "cancelled":
		default:
			return "unknown session status"
		}
		seq, _ := strconv.Atoi(get("seq"))
		if seq <= 0 {
			return "session sequence must be positive"
		}
	case "checkins":
		switch get("source") {
		case "qr", "manual", "import":
		default:
			return "unknown check-in source"
		}
	case "ledger":
		pts, _ := strconv.Atoi(get("points"))
		if pts == 0 {
			return "zero-points ledger row"
		}
		switch get("origin") {
		case "class", "campaign", "adjustment", "redemption":
		default:
			return "unknown ledger origin"
		}
		if get("created_at") == "" {
			return "missing ledger timestamp"
		}
	case "redemptions":
		switch get("status") {
		case "awaiting", "delivered", "rejected", "cancelled":
		default:
			return "unknown redemption status"
		}
	case "course_campaigns":
		switch get("purpose") {
		case "enrollment", "attendance", "other":
		default:
			return "unknown course-campaign purpose"
		}
	}
	return ""
}
