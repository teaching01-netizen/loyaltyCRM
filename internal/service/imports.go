package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/xlsx"
)

// MaxImportRows bounds one upload. Imports are staff bulk operations, not
// streams: a file bigger than this is almost certainly the wrong file.
const MaxImportRows = 5000

// ImportResult is one import's outcome: the batch record, how many rows
// landed, and a sentence per refused row. Partial success is the contract —
// good rows are created, bad rows change nothing and are named.
type ImportResult struct {
	BatchID   int64               `json:"batch_id"`
	Kind      string              `json:"kind"`
	Total     int                 `json:"total"`
	Succeeded int                 `json:"succeeded"`
	Failures  []ImportFailureView `json:"failures"`
	// Enrolment imports only (S05): enrollment success is reported apart
	// from its award outcome, so an enrolled-but-unpaid row is never
	// silently counted as fully done.
	//
	// Enrolled is the number of DISTINCT students enrolled in the course
	// after this call: students newly added by this import plus distinct
	// queued students who were already enrolled before it (duplicate
	// rows for one student count once, first row wins). The award
	// partition of those distinct students is: Awarded (paid by this
	// call) + AlreadyPaid (paid exactly-once earlier) + AwardRefused
	// (a campaign exists but refused them) + NoCampaign (the course has
	// no enrolment campaign). AlreadyEnrolled is the already-enrolled
	// part of Enrolled.
	Enrolled        int `json:"enrolled,omitempty"`
	Awarded         int `json:"awarded,omitempty"`
	AwardRefused    int `json:"award_refused,omitempty"`
	AlreadyPaid     int `json:"already_paid,omitempty"`
	AlreadyEnrolled int `json:"already_enrolled,omitempty"`
	NoCampaign      int `json:"no_campaign,omitempty"`
}

// Importer runs spreadsheet imports through the same service writes the
// screens use, so an imported student is validated exactly like a typed one.
// Consumer interfaces for Importer: exactly the repository methods it calls.
type importerStudents interface {
	ByWCode(ctx context.Context, wcode string) (domain.Student, error)
}

type importerImports interface {
	Start(ctx context.Context, q store.Querier, kind, filename string, total int, actorID *uuid.UUID) (int64, error)
	Finish(ctx context.Context, q store.Querier, id int64, total, succeeded int, failures []store.ImportFailure, status string) error
}

// importerAuditer is the Importer module's transaction seam: audited
// transactions plus pool reads outside one. *store.Store satisfies it.
type importerAuditer interface {
	store.Querier
	Audited(ctx context.Context, fn func(q store.Querier) (*store.AuditSpec, error)) error
}

type Importer struct {
	db       importerAuditer
	admin    *Admin
	ledger   *Ledger
	students importerStudents
	imports  importerImports
}

func NewImporter(tx importerAuditer, students importerStudents, imports importerImports, admin *Admin, ledger *Ledger) *Importer {
	return &Importer{
		db:       tx,
		admin:    admin,
		ledger:   ledger,
		students: students,
		imports:  imports,
	}
}

// Templates is the downloadable header + example rows for one import kind.
// The examples use the demo term's own shapes, so a filled template imports
// cleanly back into a fresh system after the W-codes are changed.
func Templates(kind string) (string, [][]string, bool) {
	switch kind {
	case "students":
		return "students-template.xlsx", [][]string{
			{"wcode", "first_name", "last_name", "nickname", "school", "phone", "parent_phone"},
			{"W240567", "Payton", "Rodboon", "Payton", "Example School", "0810000567", "0810000568"},
			{"W250001", "Araya", "Example", "Araya", "", "0820000001", ""},
		}, true
	case "enrollments":
		return "enrollments-template.xlsx", [][]string{
			{"wcode"},
			{"W240567"},
			{"W250001"},
		}, true
	case "campaigns":
		return "campaigns-template.xlsx", [][]string{
			{"code", "name", "kind", "points", "limit_per_student", "is_active"},
			{"C0101", "Example bonus", "normal", "20", "1", "true"},
			{"C0102", "Example enrolment", "enrollment", "25", "", "true"},
		}, true
	case "courses":
		return "courses-template.xlsx", [][]string{
			{"name", "detail", "teacher_email", "starts_on", "ends_on", "is_active", "limit_participation_points", "enrollment_campaign_code", "attendance_campaign_code", "class_count"},
			{"Example Course (Oct - Dec 2026)", "A demo course.", "", "2026-10-01", "2026-12-20", "true", "10", "C0102", "", "0"},
		}, true
	case "campaign-awards":
		return "campaign-awards-template.xlsx", [][]string{
			{"wcode"},
			{"W240567"},
			{"W250001"},
		}, true
	}
	return "", nil, false
}

type ImportKind string

const (
	SheetStudents       ImportKind = "Students"
	SheetCampaigns      ImportKind = "Campaigns"
	SheetCourses        ImportKind = "Courses"
	SheetEnrollments    ImportKind = "Enrollments"
	SheetCampaignAwards ImportKind = "CampaignAwards"
)

var requiredColumns = map[ImportKind][]string{
	SheetStudents:       {"wcode", "first_name", "last_name"},
	SheetCampaigns:      {"code", "name", "kind", "points"},
	SheetCourses:        {"name", "starts_on", "ends_on"},
	SheetEnrollments:    {"wcode"},
	SheetCampaignAwards: {"wcode"},
}

// PreviewImport uses the same structural checks as apply, without starting a batch.
func PreviewImport(data []byte, kind ImportKind) ([][]string, error) {
	sh, err := parseSheet(data, kind)
	if err != nil {
		return nil, err
	}
	return append([][]string{sh.columns}, sh.rows...), nil
}

type sheet struct {
	columns []string
	header  map[string]int
	rows    [][]string // data rows only; sheet row number is index+2
}

func parseSheet(data []byte, kind ImportKind) (sheet, error) {
	required, ok := requiredColumns[kind]
	if !ok {
		return sheet{}, errs.FieldValidation("file", "Unknown import template.")
	}
	all, err := xlsx.Read(data)
	if err != nil {
		return sheet{}, errs.FieldValidation("file", "That file is not a readable spreadsheet. Use the template.")
	}
	if len(all) == 0 {
		return sheet{}, errs.FieldValidation("file", "The spreadsheet is empty. Use the template.")
	}
	header := make(map[string]int, len(all[0]))
	for i, h := range all[0] {
		key := strings.ToLower(strings.TrimSpace(h))
		key = strings.ReplaceAll(key, " ", "_")
		if key != "" {
			header[key] = i
		}
	}
	var missing []string
	for _, name := range required {
		if _, ok := header[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return sheet{}, errs.FieldValidation("file",
			"Missing column(s): "+strings.Join(missing, ", ")+". Download the template and fill it in.")
	}
	body := all[1:]
	// Drop trailing blank rows the writer left behind.
	for len(body) > 0 && isBlankRow(body[len(body)-1]) {
		body = body[:len(body)-1]
	}
	if len(body) > MaxImportRows {
		return sheet{}, errs.FieldValidation("file",
			"That file has more than "+strconv.Itoa(MaxImportRows)+" rows. Split it into smaller imports.")
	}
	return sheet{columns: all[0], header: header, rows: body}, nil
}

func isBlankRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func (s sheet) cell(row []string, name string) string {
	idx, ok := s.header[name]
	if !ok || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

// ImportFailureView is one refused import row as the result shows it. The
// service owns this shape; the store row it maps from stays in the store.
type ImportFailureView struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// detachedCtx derives a short-lived context that survives the request's
// cancellation. Batch bookkeeping must not die with the client connection:
// an interrupted import still needs its batch closed and audited, which is
// the evidence that the partially imported rows are expected.
func detachedCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

// startBatch opens the batch record BEFORE the first row is written. The
// previous shape recorded the batch only at the end, so an interrupted
// import left committed rows with no evidence they were ever imported.
func (imp *Importer) startBatch(ctx context.Context, kind, filename string, total int, actor domain.User) (int64, ImportResult, error) {
	dctx, cancel := detachedCtx(ctx)
	defer cancel()
	var prior ImportResult
	id, err := imp.imports.Start(dctx, imp.db, kind, filename, total, &actor.ID)
	if store.IsUniqueViolation(err, "import_batches_operation") {
		raw, lookupErr := store.ImportReceipt(dctx, imp.db, actor.ID, kind, ActImport)
		if lookupErr != nil {
			return 0, prior, errs.Internal(lookupErr)
		}
		if len(raw) == 0 {
			return 0, prior, errs.Conflict("This import already started. Check the imported records before uploading another file.")
		}
		if err := json.Unmarshal(raw, &prior); err != nil {
			return 0, ImportResult{}, errs.Internal(err)
		}
		return 0, prior, nil
	}
	if err != nil {
		return 0, prior, errs.Internal(err)
	}
	return id, prior, nil
}

// importBreakdown is an enrolment import's truthful award partition
// (S05), persisted in the batch audit row so the counts survive the
// response even if the staff member navigates away.
type importBreakdown struct {
	Enrolled        int
	Awarded         int
	AwardRefused    int
	AlreadyPaid     int
	AlreadyEnrolled int
	NoCampaign      int
}

// finishBatch closes the batch and writes its audit row together, on a
// detached context for the reason above. interrupted marks an import the
// request context cut short: counts then describe the partial landing.
func (imp *Importer) finishBatch(ctx context.Context, batchID int64, kind string, total, succeeded int, failures []store.ImportFailure, interrupted bool, actor domain.User) (ImportResult, error) {
	return imp.finishBatchBreakdown(ctx, batchID, kind, total, succeeded, failures, interrupted, actor, nil)
}

// finishBatchBreakdown is finishBatch with the enrolment breakdown (S05)
// recorded in the audit After map and returned on the result. The counts
// are computed by the caller BEFORE finishing, because the batch row and
// its audit commit here, once, at the end.
func (imp *Importer) finishBatchBreakdown(ctx context.Context, batchID int64, kind string, total, succeeded int, failures []store.ImportFailure, interrupted bool, actor domain.User, breakdown *importBreakdown) (ImportResult, error) {
	status := "completed"
	if interrupted {
		status = "failed"
	}
	dctx, cancel := detachedCtx(ctx)
	defer cancel()
	err := imp.db.Audited(dctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := imp.imports.Finish(dctx, tx, batchID, total, succeeded, failures, status); err != nil {
			return nil, err
		}
		after := map[string]any{"kind": kind, "succeeded": succeeded, "failed": len(failures), "status": status}
		if breakdown != nil {
			after["enrolled"] = breakdown.Enrolled
			after["awarded"] = breakdown.Awarded
			after["award_refused"] = breakdown.AwardRefused
			after["already_paid"] = breakdown.AlreadyPaid
			after["already_enrolled"] = breakdown.AlreadyEnrolled
			after["no_campaign"] = breakdown.NoCampaign
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActImport, Entity: "import", EntityID: strconv.FormatInt(batchID, 10), Before: nil, After: after}, nil
	})
	if err != nil {
		return ImportResult{}, errs.Internal(err)
	}
	views := make([]ImportFailureView, 0, len(failures))
	for _, f := range failures {
		views = append(views, ImportFailureView{Row: f.Row, Message: f.Message})
	}
	result := ImportResult{BatchID: batchID, Kind: kind, Total: total, Succeeded: succeeded, Failures: views}
	if breakdown != nil {
		result.Enrolled = breakdown.Enrolled
		result.Awarded = breakdown.Awarded
		result.AwardRefused = breakdown.AwardRefused
		result.AlreadyPaid = breakdown.AlreadyPaid
		result.AlreadyEnrolled = breakdown.AlreadyEnrolled
		result.NoCampaign = breakdown.NoCampaign
	}
	return result, nil
}

// interruptedAt reports whether the request context has ended the import,
// recording the stopping row as the one failure entry for the unprocessed
// remainder (per-row entries for thousands of untouched rows would bury
// the signal).
func interruptedAt(ctx context.Context, failures []store.ImportFailure, nextRow int) ([]store.ImportFailure, bool) {
	if ctx.Err() == nil {
		return failures, false
	}
	return append(failures, store.ImportFailure{Row: nextRow, Message: "Import interrupted before this row."}), true
}

func fail(failures []store.ImportFailure, row int, err error) []store.ImportFailure {
	return append(failures, store.ImportFailure{Row: row, Message: errs.As(err).Detail})
}

// ImportStudents creates students from wcode, first_name, last_name and the
// optional nickname, school, phone, parent_phone, avatar_url columns.
func (imp *Importer) ImportStudents(ctx context.Context, data []byte, filename string, actor domain.User) (ImportResult, error) {
	sh, err := parseSheet(data, SheetStudents)
	if err != nil {
		return ImportResult{}, err
	}
	batchID, prior, err := imp.startBatch(ctx, "students", filename, len(sh.rows), actor)
	if err != nil || batchID == 0 {
		return prior, err
	}
	var failures []store.ImportFailure
	succeeded := 0
	interrupted := false
	for i, row := range sh.rows {
		if failures, interrupted = interruptedAt(ctx, failures, i+2); interrupted {
			break
		}
		_, err := imp.admin.CreateStudent(ctx, StudentDraft{
			WCode:       sh.cell(row, "wcode"),
			FirstNameEN: sh.cell(row, "first_name"),
			LastNameEN:  sh.cell(row, "last_name"),
			Nickname:    sh.cell(row, "nickname"),
			School:      sh.cell(row, "school"),
			Phone:       sh.cell(row, "phone"),
			ParentPhone: sh.cell(row, "parent_phone"),
			AvatarURL:   sh.cell(row, "avatar_url"),
		}, actor)
		if err != nil {
			failures = fail(failures, i+2, err)
			continue
		}
		succeeded++
	}
	return imp.finishBatch(ctx, batchID, "students", len(sh.rows), succeeded, failures, interrupted, actor)
}

// ImportCampaigns creates point rules from code, name, kind, points and the
// optional limit_per_student and is_active columns.
func (imp *Importer) ImportCampaigns(ctx context.Context, data []byte, filename string, actor domain.User) (ImportResult, error) {
	sh, err := parseSheet(data, SheetCampaigns)
	if err != nil {
		return ImportResult{}, err
	}
	batchID, prior, err := imp.startBatch(ctx, "campaign", filename, len(sh.rows), actor)
	if err != nil || batchID == 0 {
		return prior, err
	}
	var failures []store.ImportFailure
	succeeded := 0
	interrupted := false
	for i, row := range sh.rows {
		if failures, interrupted = interruptedAt(ctx, failures, i+2); interrupted {
			break
		}
		// S06: parse in signed 32-bit bounds BEFORE any narrowing, so a
		// value like 4294967306 is refused instead of wrapping to 10.
		points64, err := strconv.ParseInt(sh.cell(row, "points"), 10, 32)
		if err != nil {
			failures = fail(failures, i+2, errs.FieldValidation("points", "Points must be a whole number in range."))
			continue
		}
		var limit *int32
		if raw := sh.cell(row, "limit_per_student"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || n <= 0 {
				failures = fail(failures, i+2, errs.FieldValidation("limit_per_student", "Limit must be a positive whole number in range, or blank."))
				continue
			}
			v := int32(n)
			limit = &v
		}
		isActive, err := parseBoolStrict(sh.cell(row, "is_active"), true)
		if err != nil {
			failures = fail(failures, i+2, errs.FieldValidation("is_active", "Active must be true or false, or blank."))
			continue
		}
		_, err = imp.admin.CreateCampaign(ctx, CampaignDraft{
			Code:            sh.cell(row, "code"),
			Name:            sh.cell(row, "name"),
			Kind:            domain.CampaignKind(strings.ToLower(sh.cell(row, "kind"))),
			Points:          int32(points64),
			LimitPerStudent: limit,
			IsActive:        isActive,
		}, actor)
		if err != nil {
			failures = fail(failures, i+2, err)
			continue
		}
		succeeded++
	}
	return imp.finishBatch(ctx, batchID, "campaign", len(sh.rows), succeeded, failures, interrupted, actor)
}

// ImportCourses creates courses. Teacher and campaign columns name existing
// records (teacher_email, *_campaign_code) so a row can never invent a
// teacher or point rule by typo — it fails with the row instead.
func (imp *Importer) ImportCourses(ctx context.Context, data []byte, filename string, actor domain.User) (ImportResult, error) {
	sh, err := parseSheet(data, SheetCourses)
	if err != nil {
		return ImportResult{}, err
	}
	staff, err := imp.admin.Staff(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	teacherByEmail := make(map[string]uuid.UUID, len(staff))
	for _, s := range staff {
		teacherByEmail[strings.ToLower(s.Email)] = s.ID
	}
	campaigns, err := imp.admin.Campaigns(ctx, "")
	if err != nil {
		return ImportResult{}, err
	}
	campaignByCode := make(map[string]int64, len(campaigns))
	for _, c := range campaigns {
		if c.Code != "" {
			campaignByCode[strings.ToUpper(c.Code)] = c.ID
		}
	}

	batchID, prior, err := imp.startBatch(ctx, "courses", filename, len(sh.rows), actor)
	if err != nil || batchID == 0 {
		return prior, err
	}
	var failures []store.ImportFailure
	succeeded := 0
	interrupted := false
	for i, row := range sh.rows {
		rowNo := i + 2
		if failures, interrupted = interruptedAt(ctx, failures, rowNo); interrupted {
			break
		}
		starts, ok1 := xlsx.ParseDateCell(sh.cell(row, "starts_on"))
		ends, ok2 := xlsx.ParseDateCell(sh.cell(row, "ends_on"))
		if !ok1 || !ok2 {
			failures = fail(failures, rowNo, errs.FieldValidation("starts_on", "Dates must look like 2026-10-01."))
			continue
		}
		isActive, berr := parseBoolStrict(sh.cell(row, "is_active"), true)
		if berr != nil {
			failures = fail(failures, rowNo, errs.FieldValidation("is_active", "Active must be true or false, or blank."))
			continue
		}
		classCount, cerr := parseClassCount(sh.cell(row, "class_count"))
		if cerr != nil {
			failures = fail(failures, rowNo, errs.FieldValidation("class_count", "Classes must be a whole number in range, or blank."))
			continue
		}
		draft := CourseDraft{
			Name:       sh.cell(row, "name"),
			Detail:     sh.cell(row, "detail"),
			ImageURL:   sh.cell(row, "image_url"),
			StartsOn:   starts,
			EndsOn:     ends,
			IsActive:   isActive,
			ClassCount: classCount,
		}
		if email := sh.cell(row, "teacher_email"); email != "" {
			id, found := teacherByEmail[strings.ToLower(email)]
			if !found {
				failures = fail(failures, rowNo, errs.FieldValidation("teacher_email", "No staff account has that email."))
				continue
			}
			draft.TeacherID = &id
		}
		if raw := sh.cell(row, "limit_participation_points"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || n <= 0 {
				failures = fail(failures, rowNo, errs.FieldValidation("limit_participation_points", "Limit must be a positive whole number in range, or blank."))
				continue
			}
			v := int32(n)
			draft.LimitPoints = &v
		}
		for column, target := range map[string]**int64{
			"enrollment_campaign_code": &draft.EnrollmentCampaign,
			"attendance_campaign_code": &draft.AttendanceCampaign,
		} {
			raw := sh.cell(row, column)
			if raw == "" {
				continue
			}
			id, found := campaignByCode[strings.ToUpper(raw)]
			if !found {
				failures = fail(failures, rowNo, errs.FieldValidation(column, "No campaign has that code."))
				continue
			}
			*target = &id
		}
		if len(failures) > 0 && failures[len(failures)-1].Row == rowNo {
			continue
		}
		if _, err := imp.admin.CreateCourse(ctx, draft, actor); err != nil {
			failures = fail(failures, rowNo, err)
			continue
		}
		succeeded++
	}
	return imp.finishBatch(ctx, batchID, "courses", len(sh.rows), succeeded, failures, interrupted, actor)
}

// ImportEnrollments enrols the W-codes in the file into one course, in
// chunks the enrol service accepts. Enrolment-campaign awards ride along
// through Admin.Enroll.
func (imp *Importer) ImportEnrollments(ctx context.Context, courseID int64, data []byte, filename string, actor domain.User) (ImportResult, error) {
	sh, err := parseSheet(data, SheetEnrollments)
	if err != nil {
		return ImportResult{}, err
	}
	batchID, prior, err := imp.startBatch(ctx, "enrollments", filename, len(sh.rows), actor)
	if err != nil || batchID == 0 {
		return prior, err
	}
	type pending struct {
		rowNo int
		id    uuid.UUID
	}
	var queue []pending
	var failures []store.ImportFailure
	interrupted := false
	// S05: dedupe by student, first row wins. A duplicated W-code used
	// to be enrolled (and counted) twice; it now lands once, under its
	// first row number, and later duplicates change nothing.
	seenStudents := make(map[uuid.UUID]bool)
	for i, row := range sh.rows {
		if failures, interrupted = interruptedAt(ctx, failures, i+2); interrupted {
			break
		}
		student, err := imp.students.ByWCode(ctx, domain.NormalizeWCode(sh.cell(row, "wcode")))
		if err != nil {
			if store.IsNotFound(err) {
				failures = fail(failures, i+2, errs.NotEnrolled())
			} else {
				failures = fail(failures, i+2, errs.Internal(err))
			}
			continue
		}
		if seenStudents[student.ID] {
			continue
		}
		seenStudents[student.ID] = true
		queue = append(queue, pending{rowNo: i + 2, id: student.ID})
	}
	succeeded := 0
	enrolledTotal, awardedTotal, awardRefusedTotal := 0, 0, 0
	alreadyPaidTotal, alreadyEnrolledTotal, noCampaignTotal := 0, 0, 0
	for start := 0; !interrupted && start < len(queue); start += 500 {
		if failures, interrupted = interruptedAt(ctx, failures, queue[start].rowNo); interrupted {
			break
		}
		end := start + 500
		if end > len(queue) {
			end = len(queue)
		}
		chunk := queue[start:end]
		ids := make([]uuid.UUID, len(chunk))
		for i, p := range chunk {
			ids[i] = p.id
		}
		res, err := imp.admin.Enroll(ctx, courseID, ids, actor)
		if err != nil {
			for _, p := range chunk {
				failures = fail(failures, p.rowNo, err)
			}
			continue
		}
		// S05: the enrolment committed for the whole chunk; a refused
		// award never un-enrols. Report enrollment success apart from
		// award refusals, per original row, instead of counting the
		// chunk as one blanket success.
		succeeded += len(chunk)
		// S05: Enrolled counts DISTINCT students enrolled after this
		// call (the queue is deduped, so len(chunk) is distinct): the
		// newly added (res.Added) plus those already enrolled before
		// the call (the rest of the chunk). The award partition below
		// is over that same distinct set.
		alreadyEnrolledChunk := len(chunk) - res.Added
		if alreadyEnrolledChunk < 0 {
			alreadyEnrolledChunk = 0
		}
		enrolledTotal += res.Added + alreadyEnrolledChunk
		alreadyEnrolledTotal += alreadyEnrolledChunk
		awardedTotal += res.Awarded
		alreadyPaidTotal += res.AlreadyPaid
		if res.NoCampaign {
			noCampaignTotal += len(chunk)
		}
		if len(res.AwardFailures) > 0 {
			refused := make(map[string]string, len(res.AwardFailures))
			for _, f := range res.AwardFailures {
				refused[f.ID] = f.Detail
			}
			for _, p := range chunk {
				if detail, bad := refused[p.id.String()]; bad {
					failures = append(failures, store.ImportFailure{Row: p.rowNo, Message: "Enrolled, but the enrolment award was refused: " + detail})
					awardRefusedTotal++
				}
			}
		}
	}
	// S05: the breakdown is computed before finishing so finishBatch
	// persists it in the audit row and returns it on the result.
	breakdown := &importBreakdown{
		Enrolled:        enrolledTotal,
		Awarded:         awardedTotal,
		AwardRefused:    awardRefusedTotal,
		AlreadyPaid:     alreadyPaidTotal,
		AlreadyEnrolled: alreadyEnrolledTotal,
		NoCampaign:      noCampaignTotal,
	}
	return imp.finishBatchBreakdown(ctx, batchID, "enrollments", len(sh.rows), succeeded, failures, interrupted, actor, breakdown)
}

// ImportCampaignAwards gives one campaign's points to the W-codes in the
// file, one ledger write per student, recording refusals per row.
type campaignImportKey struct{}

func WithCampaignImportID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, campaignImportKey{}, id)
}
func (imp *Importer) ImportCampaignAwards(ctx context.Context, campaignID int64, data []byte, filename string, actor domain.User) (ImportResult, error) {
	sh, err := parseSheet(data, SheetCampaignAwards)
	if err != nil {
		return ImportResult{}, err
	}
	nonce, _ := ctx.Value(campaignImportKey{}).(string)
	digest := sha256.Sum256(data)
	op := uuid.NewSHA1(actor.ID, append([]byte(strconv.FormatInt(campaignID, 10)+":"+nonce+":"), digest[:]...))
	seen := map[uuid.UUID]bool{}
	batchID, prior, err := imp.startBatch(ctx, "campaign_awards", filename, len(sh.rows), actor)
	if err != nil || batchID == 0 {
		return prior, err
	}
	var failures []store.ImportFailure
	succeeded := 0
	interrupted := false
	for i, row := range sh.rows {
		if failures, interrupted = interruptedAt(ctx, failures, i+2); interrupted {
			break
		}
		student, err := imp.students.ByWCode(ctx, domain.NormalizeWCode(sh.cell(row, "wcode")))
		if err != nil {
			if store.IsNotFound(err) {
				failures = fail(failures, i+2, errs.NotEnrolled())
			} else {
				failures = fail(failures, i+2, errs.Internal(err))
			}
			continue
		}
		if seen[student.ID] {
			failures = fail(failures, i+2, errs.Validation("Duplicate student in this file."))
			continue
		}
		seen[student.ID] = true
		if _, _, err := imp.ledger.awardCampaign(ctx, campaignID, student.ID, actor, nil, op); err != nil {
			failures = fail(failures, i+2, err)
			continue
		}
		succeeded++
	}
	return imp.finishBatch(ctx, batchID, "campaign_awards", len(sh.rows), succeeded, failures, interrupted, actor)
}

// parseBoolStrict rejects a nonblank value that is not a recognised
// boolean instead of silently disabling the rule (S06). Blank keeps the
// documented fallback.
func parseBoolStrict(raw string, fallback bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return fallback, nil
	case "true", "1", "yes", "y":
		return true, nil
	case "false", "0", "no", "n":
		return false, nil
	default:
		return false, errs.Validation("not a boolean")
	}
}

// parseClassCount parses a bounded non-negative class count (S06). Blank
// keeps the documented 0.
func parseClassCount(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || n < 0 {
		return 0, errs.Validation("not a non-negative whole number in range")
	}
	return int(n), nil
}
