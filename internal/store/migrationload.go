package store

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
)

// This file is the loader core extracted from cmd/load (doc 09 phase 0): the
// staging DDL, the derived-CSV specs and the fresh-database INSERT..SELECT
// statements live here once, so the CLI and the rehearsal gates cannot drift
// from the SQL that actually ran. cmd/load stays a thin flag-and-file shell
// (password file, manifests, operator output) over these functions.
//
// The mig2 bundle path (migration.go) reuses the same staging shape with
// upsert semantics instead of fresh-only inserts; the two schemas never mix.

// DerivedSpec is one derived CSV and the staging table it COPYs into.
type DerivedSpec struct {
	File    string
	Schema  string
	Table   string
	Columns []string
}

// DerivedSpecs is the loader's input contract, in FK order.
var DerivedSpecs = []DerivedSpec{
	{"roles.csv", "mig", "stg_roles", []string{"id", "name", "permissions", "created_at", "updated_at", "created_by_email", "updated_by_email"}},
	{"users.csv", "mig", "stg_users", []string{"id", "email", "full_name", "password_hash", "role_id", "is_active", "created_at", "created_by", "updated_at", "updated_by"}},
	{"campaigns.csv", "mig", "stg_campaigns", []string{"id", "code", "name", "kind", "points", "limit_per_student", "is_active", "created_at", "created_by", "updated_at", "updated_by"}},
	{"students.csv", "mig", "stg_students", []string{"id", "wcode", "first_name_en", "last_name_en", "nickname", "school", "phone", "parent_phone", "avatar_url", "image_file_id", "is_active", "terminated_at", "expires_at", "created_at"}},
	{"courses.csv", "mig", "stg_courses", []string{"id", "name", "detail", "image_url", "image_file_id", "teacher_id", "starts_on", "ends_on", "is_active", "limit_participation_points", "created_at", "created_by", "updated_at", "updated_by"}},
	{"course_campaigns.csv", "mig", "stg_course_campaigns", []string{"course_id", "campaign_id", "purpose"}},
	{"enrollments.csv", "mig", "stg_enrollments", []string{"course_id", "student_id", "enrolled_at", "enrolled_by"}},
	{"rewards.csv", "mig", "stg_rewards", []string{"id", "name", "description", "image_url", "image_file_id", "points", "starts_on", "ends_on", "is_active", "ordering", "created_at"}},
	{"redemptions.csv", "mig", "stg_redemptions", []string{"id", "student_id", "reward_id", "points", "status", "reason", "created_at", "resolved_at", "resolved_by"}},
	{"attendance_sessions.csv", "mig", "stg_sessions", []string{"id", "course_id", "campaign_id", "seq", "name", "starts_at", "ends_at", "status"}},
	{"checkins.csv", "mig", "stg_checkins", []string{"session_id", "student_id", "checked_in_at", "source", "qr_rotation", "actor_id", "note"}},
	{"points_ledger.csv", "mig", "stg_ledger", []string{"student_id", "points", "origin", "campaign_id", "course_id", "session_id", "reward_id", "redemption_id", "description", "campaign_limit", "actor_id", "created_at"}},
	{"expected_balances.csv", "mig", "stg_expected_balances", []string{"student_id", "wcode", "old_current_point", "sum_movements"}},
}

// StagingDDL creates the loader's all-text staging schema. Every cast happens
// once, explicitly, in InsertFreshStaged.
const StagingDDL = `
create schema if not exists mig;

create table mig.stg_roles (
  id text, name text, permissions text, created_at text, updated_at text,
  created_by_email text, updated_by_email text
);
create table mig.stg_users (
  id text, email text, full_name text, password_hash text, role_id text,
  is_active text, created_at text, created_by text, updated_at text, updated_by text
);
create table mig.stg_campaigns (
  id text, code text, name text, kind text, points text, limit_per_student text,
  is_active text, created_at text, created_by text, updated_at text, updated_by text
);
create table mig.stg_students (
  id text, wcode text, first_name_en text, last_name_en text, nickname text,
  school text, phone text, parent_phone text, avatar_url text, image_file_id text,
  is_active text, terminated_at text, expires_at text, created_at text
);
create table mig.stg_courses (
  id text, name text, detail text, image_url text, image_file_id text, teacher_id text,
  starts_on text, ends_on text, is_active text, limit_participation_points text,
  created_at text, created_by text, updated_at text, updated_by text
);
create table mig.stg_course_campaigns (course_id text, campaign_id text, purpose text);
create table mig.stg_enrollments (course_id text, student_id text, enrolled_at text, enrolled_by text);
create table mig.stg_rewards (
  id text, name text, description text, image_url text, image_file_id text, points text,
  starts_on text, ends_on text, is_active text, ordering text, created_at text
);
create table mig.stg_redemptions (
  id text, student_id text, reward_id text, points text, status text, reason text,
  created_at text, resolved_at text, resolved_by text
);
create table mig.stg_sessions (
  id text, course_id text, campaign_id text, seq text, name text,
  starts_at text, ends_at text, status text
);
create table mig.stg_checkins (
  session_id text, student_id text, checked_in_at text, source text,
  qr_rotation text, actor_id text, note text
);
create table mig.stg_ledger (
  student_id text, points text, origin text, campaign_id text, course_id text,
  session_id text, reward_id text, redemption_id text, description text,
  campaign_limit text, actor_id text, created_at text
);
create table mig.stg_expected_balances (
  student_id text, wcode text, old_current_point text, sum_movements text
);
`

// Stream one CSV at a time. CopyFrom consumes the source before the file closes.
func copyDerivedCSV(ctx context.Context, tx pgx.Tx, path string, sp DerivedSpec) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.ReuseRecord = true
	r.FieldsPerRecord = -1
	if _, err := r.Read(); err == io.EOF {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	r.FieldsPerRecord = len(sp.Columns)
	values := make([]any, len(sp.Columns))
	return tx.CopyFrom(ctx, pgx.Identifier{sp.Schema, sp.Table}, sp.Columns, pgx.CopyFromFunc(func() ([]any, error) {
		row, err := r.Read()
		if err == io.EOF {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		for i, v := range row {
			values[i] = v
		}
		return values, nil
	}))
}

// StageDerivedCSV COPYs every derived CSV in dir into mig staging. The caller
// owns the transaction (and the fresh-database precondition checks).
func StageDerivedCSV(ctx context.Context, tx pgx.Tx, dir string) (map[string]int64, error) {
	staged := map[string]int64{}
	for _, sp := range DerivedSpecs {
		n, err := copyDerivedCSV(ctx, tx, filepath.Join(dir, sp.File), sp)
		if err != nil {
			return nil, fmt.Errorf("COPY %s: %w", sp.File, err)
		}
		staged[sp.File] = n
	}
	return staged, nil
}

// TempCredential is one generated staff password, returned once to the caller
// (the CLI writes the operator file; nothing here persists plaintext).
type TempCredential struct {
	ID       string
	Email    string
	Password string
}

// AssignTempPasswords hashes a fresh password into every staged user and
// returns the plaintexts. Generation and hashing stay injected: the CLI owns
// both today (service.HashPassword), and the store must not import service.
func AssignTempPasswords(ctx context.Context, tx pgx.Tx, generate func() (string, error), hash func(string) (string, error)) ([]TempCredential, error) {
	userRows, err := tx.Query(ctx, "SELECT id, email FROM mig.stg_users ORDER BY email")
	if err != nil {
		return nil, err
	}
	type idEmail struct{ id, email string }
	var people []idEmail
	for userRows.Next() {
		var ie idEmail
		if err := userRows.Scan(&ie.id, &ie.email); err != nil {
			userRows.Close()
			return nil, err
		}
		people = append(people, ie)
	}
	userRows.Close()
	if err := userRows.Err(); err != nil {
		return nil, err
	}
	creds := make([]TempCredential, 0, len(people))
	for _, ie := range people {
		pw, err := generate()
		if err != nil {
			return nil, err
		}
		h, err := hash(pw)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, "UPDATE mig.stg_users SET password_hash=$2 WHERE id=$1", ie.id, h); err != nil {
			return nil, err
		}
		creds = append(creds, TempCredential{ie.id, ie.email, pw})
	}
	return creds, nil
}

// FreshInsert is one named INSERT..SELECT of the fresh load, in FK order.
type FreshInsert struct {
	Name string
	SQL  string
}

// FreshInserts is the loader's insert program verbatim from the old cmd/load,
// so a rehearsal load after the extraction must reproduce identical counts.
func FreshInserts() []FreshInsert {
	return []FreshInsert{
		{"roles", `INSERT INTO roles (id, name, permissions, created_at, updated_at)
			SELECT id::bigint, name, permissions::text[],
			       COALESCE(NULLIF(created_at,'')::timestamptz, now()),
			       COALESCE(NULLIF(updated_at,'')::timestamptz, now())
			FROM mig.stg_roles
			ON CONFLICT (name) DO UPDATE SET permissions=EXCLUDED.permissions, updated_at=EXCLUDED.updated_at`},
		{"users", `INSERT INTO users (id, email, full_name, password_hash, role_id, is_active, must_change_password, created_at, updated_at)
			SELECT id::uuid, email, full_name, password_hash, role_id::bigint, is_active::boolean, true,
			       COALESCE(NULLIF(created_at,'')::timestamptz, now()),
			       COALESCE(NULLIF(updated_at,'')::timestamptz, now())
			FROM mig.stg_users`},
		{"users.auditcols", `UPDATE users u SET created_by = NULLIF(s.created_by,'')::uuid,
				updated_by = NULLIF(s.updated_by,'')::uuid
			FROM mig.stg_users s WHERE u.id = s.id::uuid`},
		{"campaigns", `INSERT INTO campaigns (id, code, name, kind, points, limit_per_student, is_active, created_at, updated_at)
			SELECT id::bigint, NULLIF(code,''), name, kind, points::integer, NULLIF(limit_per_student,'')::integer,
			       is_active::boolean,
			       COALESCE(NULLIF(created_at,'')::timestamptz, now()),
			       COALESCE(NULLIF(updated_at,'')::timestamptz, now())
			FROM mig.stg_campaigns`},
		{"students", `INSERT INTO students (id, wcode, first_name_en, last_name_en, nickname, school, avatar_url, is_active, expires_at, created_at)
			SELECT id::uuid, wcode, first_name_en, last_name_en, NULLIF(nickname,''), NULLIF(school,''),
			       CASE WHEN NULLIF(image_file_id,'') IS NOT NULL THEN '/media/'||image_file_id ELSE NULLIF(avatar_url,'') END, is_active::boolean,
			       NULLIF(expires_at,'')::timestamptz,
			       COALESCE(NULLIF(created_at,'')::timestamptz, now())
			FROM mig.stg_students`},
		{"courses", `INSERT INTO courses (id, name, detail, image_url, teacher_id, starts_on, ends_on, is_active, limit_participation_points, created_at, created_by, updated_at, updated_by)
			SELECT id::bigint, name, NULLIF(detail,''), CASE WHEN NULLIF(image_file_id,'') IS NOT NULL THEN '/media/'||image_file_id ELSE NULLIF(image_url,'') END, NULLIF(teacher_id,'')::uuid,
			       starts_on::date, ends_on::date, is_active::boolean,
			       NULLIF(limit_participation_points,'')::integer,
			       COALESCE(NULLIF(created_at,'')::timestamptz, now()), NULLIF(created_by,'')::uuid,
			       COALESCE(NULLIF(updated_at,'')::timestamptz, now()), NULLIF(updated_by,'')::uuid
			FROM mig.stg_courses`},
		{"course_campaigns", `INSERT INTO course_campaigns (course_id, campaign_id, purpose)
			SELECT course_id::bigint, campaign_id::bigint, purpose FROM mig.stg_course_campaigns`},
		{"enrollments", `INSERT INTO enrollments (course_id, student_id, enrolled_at, enrolled_by)
			SELECT course_id::bigint, student_id::uuid,
			       COALESCE(NULLIF(enrolled_at,'')::timestamptz, now()), NULLIF(enrolled_by,'')::uuid
			FROM mig.stg_enrollments`},
		{"rewards", `INSERT INTO rewards (id, name, description, image_url, points, starts_on, ends_on, is_active, ordering, created_at)
			SELECT id::bigint, name, NULLIF(description,''), CASE WHEN NULLIF(image_file_id,'') IS NOT NULL THEN '/media/'||image_file_id ELSE NULLIF(image_url,'') END, points::integer,
			       starts_on::date, ends_on::date, is_active::boolean, ordering::integer,
			       COALESCE(NULLIF(created_at,'')::timestamptz, now())
			FROM mig.stg_rewards`},
		{"attendance_sessions", `INSERT INTO attendance_sessions (id, course_id, campaign_id, seq, name, starts_at, ends_at, status, created_at)
			SELECT id::bigint, course_id::bigint, campaign_id::bigint, seq::smallint, name,
			       NULLIF(starts_at,'')::timestamptz, NULLIF(ends_at,'')::timestamptz, status, now()
			FROM mig.stg_sessions`},
		{"checkins", `INSERT INTO checkins (session_id, student_id, checked_in_at, source)
			SELECT session_id::bigint, student_id::uuid,
			       COALESCE(NULLIF(checked_in_at,'')::timestamptz, now()), source
			FROM mig.stg_checkins`},
		{"points_ledger", `INSERT INTO points_ledger (student_id, points, origin, campaign_id, course_id, session_id, reward_id, redemption_id, description, campaign_limit, actor_id, created_at)
			SELECT student_id::uuid, points::integer, origin, NULLIF(campaign_id,'')::bigint,
			       NULLIF(course_id,'')::bigint, NULLIF(session_id,'')::bigint,
			       NULLIF(reward_id,'')::bigint, NULLIF(redemption_id,'')::bigint,
			       description, NULLIF(campaign_limit,'')::integer, NULLIF(actor_id,'')::uuid,
			       created_at::timestamptz
			FROM mig.stg_ledger ORDER BY created_at::timestamptz`},
		{"redemptions", `INSERT INTO redemptions (id, student_id, reward_id, points, status, reason, created_at, resolved_at, resolved_by)
			SELECT id::bigint, student_id::uuid, reward_id::bigint, points::integer, status,
			       NULLIF(reason,''), created_at::timestamptz, NULLIF(resolved_at,'')::timestamptz, NULLIF(resolved_by,'')::uuid
			FROM mig.stg_redemptions`},
		{"balances", `UPDATE point_balances b SET balance = COALESCE(s.sum, 0), updated_at = now()
			FROM (SELECT student_id::uuid AS sid, sum(points::integer) AS sum FROM mig.stg_ledger GROUP BY student_id::uuid) s
			WHERE b.student_id = s.sid`},
	}
}

// InsertFreshStaged runs the fresh-load insert program inside tx.
func InsertFreshStaged(ctx context.Context, tx pgx.Tx, hasher PhoneHasher, sanitizeDesc func(string) string) (map[string]int64, error) {
	if hasher == nil {
		return nil, fmt.Errorf("insert fresh: phone hasher required")
	}
	out := map[string]int64{}
	for _, st := range FreshInserts() {
		tag, err := tx.Exec(ctx, st.SQL)
		if err != nil {
			return nil, fmt.Errorf("insert %s: %w", st.Name, err)
		}
		out[st.Name] = tag.RowsAffected()
		if st.Name == "rewards" && sanitizeDesc != nil {
			// SEC-006: descriptions loaded from staging are sanitized before
			// they rest in the live table, same boundary as API writes.
			rewardRows, err := tx.Query(ctx, `select id, coalesce(description,'') from rewards where description is not null and description <> ''`)
			if err != nil {
				return nil, fmt.Errorf("insert rewards sanitize read: %w", err)
			}
			type stagedReward struct {
				id          int64
				description string
			}
			var pendingRewards []stagedReward
			for rewardRows.Next() {
				var sr stagedReward
				if err := rewardRows.Scan(&sr.id, &sr.description); err != nil {
					rewardRows.Close()
					return nil, fmt.Errorf("insert rewards sanitize scan: %w", err)
				}
				pendingRewards = append(pendingRewards, sr)
			}
			rewardRows.Close()
			if err := rewardRows.Err(); err != nil {
				return nil, fmt.Errorf("insert rewards sanitize read: %w", err)
			}
			for _, sr := range pendingRewards {
				if cleaned := sanitizeDesc(sr.description); cleaned != sr.description {
					if _, err := tx.Exec(ctx, `update rewards set description = $2 where id = $1`, sr.id, cleaned); err != nil {
						return nil, fmt.Errorf("insert rewards sanitize %d: %w", sr.id, err)
					}
				}
			}
		}
		if st.Name == "students" {
			// SEC-002: staged plaintext becomes hash+enc on the live rows;
			// the insert above deliberately carried no phone columns.
			rows, err := tx.Query(ctx, `select id, coalesce(phone,''), coalesce(parent_phone,'') from mig.stg_students`)
			if err != nil {
				return nil, fmt.Errorf("insert students phones read: %w", err)
			}
			type stagedPhone struct{ id, phone, parent string }
			var pending []stagedPhone
			for rows.Next() {
				var sp stagedPhone
				if err := rows.Scan(&sp.id, &sp.phone, &sp.parent); err != nil {
					rows.Close()
					return nil, fmt.Errorf("insert students phones scan: %w", err)
				}
				pending = append(pending, sp)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return nil, fmt.Errorf("insert students phones read: %w", err)
			}
			for _, sp := range pending {
				phoneHash, phoneEnc, parentHash, parentEnc := "", "", "", ""
				if sp.phone != "" {
					phoneHash = hasher.Hash(sp.phone)
					if phoneEnc, err = hasher.Encrypt(sp.phone); err != nil {
						return nil, fmt.Errorf("insert students encrypt: %w", err)
					}
				}
				if sp.parent != "" {
					parentHash = hasher.Hash(sp.parent)
					if parentEnc, err = hasher.Encrypt(sp.parent); err != nil {
						return nil, fmt.Errorf("insert students encrypt parent: %w", err)
					}
				}
				if _, err := tx.Exec(ctx, `update students set phone_hash = nullif($2,''), parent_phone_hash = nullif($3,''), phone_enc = nullif($4,''), parent_phone_enc = nullif($5,'') where id = $1`, sp.id, phoneHash, parentHash, phoneEnc, parentEnc); err != nil {
					return nil, fmt.Errorf("insert students phones %s: %w", sp.id, err)
				}
			}
		}
	}
	return out, nil
}

// mediaCopyRows streams manifest-listed media files into one COPY,
// reading each file lazily as its row is produced (doc 10 phase 5: one
// COPY stream instead of ~2.5k per-row INSERTs).
type mediaCopyRows struct {
	entries []mediaCopyEntry
	idx     int
}

type mediaCopyEntry struct {
	id          string
	contentType string
	path        string
}

func (r *mediaCopyRows) Next() bool { r.idx++; return r.idx >= 0 && r.idx < len(r.entries) }
func (r *mediaCopyRows) Values() ([]any, error) {
	e := r.entries[r.idx]
	data, err := os.ReadFile(e.path)
	if err != nil {
		return nil, err
	}
	return []any{e.id, data, e.contentType, "", len(data), nil}, nil
}
func (r *mediaCopyRows) Err() error { return nil }

// LoadMediaDir inserts manifest-listed media bytes (png/jpeg only) via one
// COPY stream. Loaded/skipped semantics match the old per-row INSERT:
// non-ok/unparseable lines are ignored, wrong content types and missing
// files count as skipped, and a duplicate manifest id is inserted once
// (COPY has no ON CONFLICT, and a fresh target cannot already hold the id).
func LoadMediaDir(ctx context.Context, tx pgx.Tx, mediaDir string) (loaded, skipped int, err error) {
	mb, err := os.ReadFile(filepath.Join(mediaDir, "manifest.jsonl"))
	if err != nil {
		return 0, 0, nil // no manifest: media skipped, as before
	}
	var entries []mediaCopyEntry
	seen := map[string]bool{}
	for _, line := range strings.Split(string(mb), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ent struct {
			ID          string `json:"id"`
			Status      string `json:"status"`
			ContentType string `json:"content_type"`
		}
		if json.Unmarshal([]byte(line), &ent) != nil || ent.Status != "ok" {
			continue
		}
		ct := ent.ContentType
		if ct == "image/jpg" {
			ct = "image/jpeg"
		}
		if ct != "image/png" && ct != "image/jpeg" {
			skipped++
			continue
		}
		path := filepath.Join(mediaDir, strings.ToLower(ent.ID)+".bin")
		if _, serr := os.Stat(path); serr != nil {
			skipped++
			continue
		}
		key := strings.ToLower(ent.ID)
		if seen[key] {
			continue
		}
		seen[key] = true
		entries = append(entries, mediaCopyEntry{id: ent.ID, contentType: ct, path: path})
	}
	if len(entries) == 0 {
		return 0, skipped, nil
	}
	n, err := tx.CopyFrom(ctx, pgx.Identifier{"media_assets"},
		[]string{"id", "data", "content_type", "filename", "byte_size", "uploaded_by"},
		&mediaCopyRows{entries: entries, idx: -1})
	if err != nil {
		return 0, skipped, fmt.Errorf("media COPY: %w", err)
	}
	return int(n), skipped, nil
}

// ResetSequences advances serials past preserved ids after a fresh load.
func ResetSequences(ctx context.Context, tx pgx.Tx) error {
	for _, t := range []string{"roles", "campaigns", "courses", "rewards", "attendance_sessions", "redemptions", "points_ledger"} {
		q := fmt.Sprintf("SELECT setval(pg_get_serial_sequence('%s','id'), (SELECT max(id) FROM %s))", t, t)
		if _, err := tx.Exec(ctx, q); err != nil {
			return fmt.Errorf("setval %s: %w", t, err)
		}
	}
	return nil
}
