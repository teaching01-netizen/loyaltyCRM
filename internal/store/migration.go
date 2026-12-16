package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
)

// Migration & Sync storage (doc 09): bundle export queries, mig2 staging,
// sync jobs and the watermark. Diff and apply live in migrationdiff.go; the
// fresh-loader core lives in migrationload.go. Bundle CSVs are the loader's
// derived shapes plus the ids a live-database apply needs (ledger id), so an
// export here can always be read back by stage+apply below.

// BundleSpec is one bundle file and its mig2 staging table.
type BundleSpec struct {
	Entity  string // report/diff name
	File    string
	Table   string // mig2 table (unqualified; schema mig2)
	Columns []string
}

// BundleSpecs is the bundle contract in FK/apply order. File names match the
// loader's derived CSVs where the shapes match, so a derived folder and a
// bundle differ only by the sync adapter in the service.
var BundleSpecs = []BundleSpec{
	{"roles", "roles.csv", "stg_roles", []string{"id", "name", "permissions", "created_at", "updated_at"}},
	{"users", "users.csv", "stg_users", []string{"id", "email", "full_name", "password_hash", "role_id", "is_active", "created_at", "created_by", "updated_at", "updated_by"}},
	{"campaigns", "campaigns.csv", "stg_campaigns", []string{"id", "code", "name", "kind", "points", "limit_per_student", "is_active", "created_at", "updated_at"}},
	{"students", "students.csv", "stg_students", []string{"id", "wcode", "first_name_en", "last_name_en", "nickname", "school", "phone", "parent_phone", "avatar_url", "is_active", "terminated_at", "expires_at", "created_at", "updated_at"}},
	{"courses", "courses.csv", "stg_courses", []string{"id", "name", "detail", "image_url", "teacher_id", "starts_on", "ends_on", "is_active", "limit_participation_points", "created_at", "created_by", "updated_at", "updated_by"}},
	{"course_campaigns", "course_campaigns.csv", "stg_course_campaigns", []string{"course_id", "campaign_id", "purpose"}},
	{"enrollments", "enrollments.csv", "stg_enrollments", []string{"course_id", "student_id", "enrolled_at", "enrolled_by"}},
	{"rewards", "rewards.csv", "stg_rewards", []string{"id", "name", "description", "image_url", "points", "starts_on", "ends_on", "is_active", "ordering", "created_at", "updated_at"}},
	{"sessions", "attendance_sessions.csv", "stg_sessions", []string{"id", "course_id", "campaign_id", "seq", "name", "starts_at", "ends_at", "status", "closed_at", "closed_by", "created_at"}},
	{"checkins", "checkins.csv", "stg_checkins", []string{"id", "session_id", "student_id", "checked_in_at", "source", "qr_rotation", "actor_id", "note"}},
	{"ledger", "points_ledger.csv", "stg_ledger", []string{"id", "student_id", "points", "origin", "campaign_id", "course_id", "session_id", "reward_id", "redemption_id", "description", "campaign_limit", "corrects_entry_id", "actor_id", "created_at"}},
	{"redemptions", "redemptions.csv", "stg_redemptions", []string{"id", "student_id", "reward_id", "points", "status", "reason", "created_at", "resolved_at", "resolved_by"}},
}

// ledgerSourceSpace is the mig_ledger_map.source_space value for ledger
// rows landed by a bundle apply (0018, S12): their source identity is the
// bundle row id, which apply preserves as the live ledger id.
const ledgerSourceSpace = "bundle"

// BundleFileSpec returns the spec for one bundle file name.
func BundleFileSpec(file string) (BundleSpec, bool) {
	for _, sp := range BundleSpecs {
		if sp.File == file {
			return sp, true
		}
	}
	return BundleSpec{}, false
}

// tsText formats a timestamptz column for a bundle CSV: microseconds kept
// (the precision Postgres stores), empty for null, always UTC.
func tsText(col string) string {
	return "coalesce(to_char(" + col + ",'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"'),'')"
}

func rangePred(cols ...string) string {
	s := ""
	for i, c := range cols {
		if i > 0 {
			s += " or "
		}
		s += "(" + c + " >= $1 and " + c + " < $2)"
	}
	return "(" + s + ")"
}

// ExportRange reads every entity's rows created or changed in [from,to)
// (UTC instants; the caller converts Bangkok boundaries) as bundle CSV rows,
// plus the newest timestamp touched, which becomes the bundle's deterministic
// generatedAt. Ordered by id/key everywhere: same DB state, same bytes.
func (s *Store) ExportRange(ctx context.Context, from, to time.Time) (map[string][][]string, *time.Time, error) {
	queries := map[string]string{
		"roles.csv": `select id::text, name, permissions::text, ` + tsText("created_at") + `, ` + tsText("updated_at") +
			` from roles where ` + rangePred("created_at", "updated_at") + ` order by id`,
		"users.csv": `select id::text, email::text, full_name, password_hash, role_id::text, is_active::text, ` +
			tsText("created_at") + `, coalesce(created_by::text,''), ` + tsText("updated_at") + `, coalesce(updated_by::text,'')` +
			` from users where ` + rangePred("created_at", "updated_at") + ` order by id`,
		"campaigns.csv": `select id::text, coalesce(code,''), name, kind, points::text, coalesce(limit_per_student::text,''), is_active::text, ` +
			tsText("created_at") + `, ` + tsText("updated_at") + ` from campaigns where ` + rangePred("created_at", "updated_at") + ` order by id`,
		"students.csv": `select id::text, wcode, first_name_en, last_name_en, coalesce(nickname,''), coalesce(school,''), ` +
			`coalesce(phone_enc,''), coalesce(parent_phone_enc,''), coalesce(avatar_url,''), is_active::text, ` + tsText("terminated_at") + `, ` +
			tsText("expires_at") + `, ` + tsText("created_at") + `, ` + tsText("updated_at") +
			` from students where ` + rangePred("created_at", "updated_at") + ` order by id`,
		"courses.csv": `select id::text, name, coalesce(detail,''), coalesce(image_url,''), coalesce(teacher_id::text,''), ` +
			`starts_on::text, ends_on::text, is_active::text, coalesce(limit_participation_points::text,''), ` + tsText("created_at") +
			`, coalesce(created_by::text,''), ` + tsText("updated_at") + `, coalesce(updated_by::text,'')` +
			` from courses where ` + rangePred("created_at", "updated_at") + ` order by id`,
		"course_campaigns.csv": `select course_id::text, campaign_id::text, purpose from course_campaigns where ` +
			`course_id in (select id from courses where ` + rangePred("created_at", "updated_at") + `) order by course_id, campaign_id, purpose`,
		"enrollments.csv": `select course_id::text, student_id::text, ` + tsText("enrolled_at") + `, coalesce(enrolled_by::text,'')` +
			` from enrollments where ` + rangePred("enrolled_at") + ` order by course_id, student_id`,
		"rewards.csv": `select id::text, name, coalesce(description,''), coalesce(image_url,''), points::text, starts_on::text, ends_on::text, ` +
			`is_active::text, ordering::text, ` + tsText("created_at") + `, ` + tsText("updated_at") +
			` from rewards where ` + rangePred("created_at", "updated_at") + ` order by id`,
		"attendance_sessions.csv": `select id::text, course_id::text, campaign_id::text, seq::text, name, ` +
			tsText("starts_at") + `, ` + tsText("ends_at") + `, status, ` + tsText("closed_at") + `, coalesce(closed_by::text,''), ` + tsText("created_at") +
			` from attendance_sessions where ` + rangePred("created_at", "starts_at") + ` order by id`,
		"checkins.csv": `select id::text, session_id::text, student_id::text, ` + tsText("checked_in_at") +
			`, source, coalesce(qr_rotation::text,''), coalesce(actor_id::text,''), coalesce(note,'')` +
			` from checkins where ` + rangePred("checked_in_at") + ` order by session_id, student_id`,
		"points_ledger.csv": `select id::text, student_id::text, points::text, origin, coalesce(campaign_id::text,''), ` +
			`coalesce(course_id::text,''), coalesce(session_id::text,''), coalesce(reward_id::text,''), coalesce(redemption_id::text,''), ` +
			`description, coalesce(campaign_limit::text,''), coalesce(corrects_entry_id::text,''), coalesce(actor_id::text,''), ` + tsText("created_at") +
			` from points_ledger where ` + rangePred("created_at") + ` order by created_at, id`,
		"redemptions.csv": `select id::text, student_id::text, reward_id::text, points::text, status, coalesce(reason,''), ` +
			tsText("created_at") + `, ` + tsText("resolved_at") + `, coalesce(resolved_by::text,'')` +
			` from redemptions where ` + rangePred("created_at", "resolved_at") + ` order by id`,
		"media-index.csv": `select id::text, filename, content_type, byte_size::text, encode(digest(data,'sha256'),'hex'), ` + tsText("created_at") +
			` from media_assets where ` + rangePred("created_at") + ` order by id`,
	}
	out := make(map[string][][]string, len(queries))
	for _, sp := range BundleSpecs {
		rows, err := queryTextRows(ctx, s.pool, queries[sp.File], from, to)
		if err != nil {
			return nil, nil, fmt.Errorf("export %s: %w", sp.File, err)
		}
		out[sp.File] = rows
	}
	media, err := queryTextRows(ctx, s.pool, queries["media-index.csv"], from, to)
	if err != nil {
		return nil, nil, fmt.Errorf("export media-index.csv: %w", err)
	}
	out["media-index.csv"] = media

	var maxTS *time.Time
	err = s.pool.QueryRow(ctx, `
		select greatest(
		  (select max(g) from (select created_at g from roles union all select updated_at from roles) t where t.g >= $1 and t.g < $2),
		  (select max(g) from (select created_at g from users union all select updated_at from users) t where t.g >= $1 and t.g < $2),
		  (select max(g) from (select created_at g from campaigns union all select updated_at from campaigns) t where t.g >= $1 and t.g < $2),
		  (select max(g) from (select created_at g from students union all select updated_at from students) t where t.g >= $1 and t.g < $2),
		  (select max(g) from (select created_at g from courses union all select updated_at from courses) t where t.g >= $1 and t.g < $2),
		  (select max(enrolled_at) from enrollments where enrolled_at >= $1 and enrolled_at < $2),
		  (select max(g) from (select created_at g from rewards union all select updated_at from rewards) t where t.g >= $1 and t.g < $2),
		  (select max(g) from (select created_at g from attendance_sessions union all select starts_at from attendance_sessions) t where t.g >= $1 and t.g < $2),
		  (select max(checked_in_at) from checkins where checked_in_at >= $1 and checked_in_at < $2),
		  (select max(created_at) from points_ledger where created_at >= $1 and created_at < $2),
		  (select max(g) from (select created_at g from redemptions union all select resolved_at from redemptions) t where t.g >= $1 and t.g < $2),
		  (select max(created_at) from media_assets where created_at >= $1 and created_at < $2)
		)`, from, to).Scan(&maxTS)
	if err != nil {
		return nil, nil, fmt.Errorf("export range max: %w", err)
	}
	return out, maxTS, nil
}

func queryTextRows(ctx context.Context, q Querier, sql string, args ...any) ([][]string, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := [][]string{}
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make([]string, len(vals))
		for i, v := range vals {
			switch t := v.(type) {
			case nil:
				row[i] = ""
			case string:
				row[i] = t
			case []byte:
				row[i] = string(t)
			default:
				row[i] = fmt.Sprint(t)
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// StageBundleRows inserts one upload's validated bundle rows into mig2.
// An upload is one upload_id across every table, so concurrent uploads never
// collide, and rows older than the staging TTL are swept here first.
// PhoneHasher is the at-rest phone transform applied at staging time
// (SEC-002): staged students carry hashes + encrypted copies, and the
// plaintext staging columns are nulled in the same transaction, so bundle
// plaintext never rests in mig2 either.
type PhoneHasher interface {
	Hash(digits string) string
	Encrypt(digits string) (string, error)
}

func (s *Store) StageBundleRows(ctx context.Context, uploadID uuid.UUID, files map[string][][]string, hasher PhoneHasher, sanitizeDesc func(string) string) error {
	if hasher == nil {
		return fmt.Errorf("stage bundle rows: phone hasher required")
	}
	return s.InTx(ctx, func(tx Querier) error {
		pgTx, ok := tx.(pgx.Tx)
		if !ok {
			return fmt.Errorf("stage bundle rows: transaction is not a pgx.Tx")
		}
		for _, sp := range BundleSpecs {
			if _, err := tx.Exec(ctx, "delete from mig2."+sp.Table+" where staged_at < now() - interval '1 hour' and not exists (select 1 from sync_jobs j where j.staged_id=upload_id and j.applied_at is null and j.started_at > now()-interval '24 hours')"); err != nil {
				return err
			}
		}
		idText := uploadID.String()
		for _, sp := range BundleSpecs {
			recs := files[sp.File]
			if len(recs) == 0 {
				continue
			}
			cols := append([]string{"upload_id"}, sp.Columns...)
			src := &stagedRows{recs: recs, id: idText, idx: -1}
			if _, err := pgTx.CopyFrom(ctx, pgx.Identifier{"mig2", sp.Table}, cols, src); err != nil {
				return fmt.Errorf("stage %s: %w", sp.File, err)
			}
		}
		// SEC-002 transform: hash + encrypt staged phones, flag malformed
		// ones for quarantine, then null the plaintext staging columns.
		staged, err := tx.Query(ctx, `select id, phone, parent_phone from mig2.stg_students where upload_id = $1`, uploadID)
		if err != nil {
			return fmt.Errorf("stage students read: %w", err)
		}
		type stagedPhone struct{ id, phone, parent string }
		var pending []stagedPhone
		for staged.Next() {
			var sp stagedPhone
			if err := staged.Scan(&sp.id, &sp.phone, &sp.parent); err != nil {
				staged.Close()
				return fmt.Errorf("stage students scan: %w", err)
			}
			pending = append(pending, sp)
		}
		staged.Close()
		if err := staged.Err(); err != nil {
			return fmt.Errorf("stage students read: %w", err)
		}
		for _, sp := range pending {
			phoneHash, phoneEnc, parentHash, parentEnc, bad := "", "", "", "", false
			for _, pair := range []struct {
				v         string
				hash, enc *string
			}{
				{sp.phone, &phoneHash, &phoneEnc},
				{sp.parent, &parentHash, &parentEnc},
			} {
				if pair.v == "" {
					continue
				}
				if !isTenDigits(pair.v) {
					bad = true
					continue
				}
				*pair.hash = hasher.Hash(pair.v)
				enc, err := hasher.Encrypt(pair.v)
				if err != nil {
					return fmt.Errorf("stage students encrypt: %w", err)
				}
				*pair.enc = enc
			}
			if _, err := tx.Exec(ctx, `update mig2.stg_students set phone_hash = nullif($2,''), parent_phone_hash = nullif($3,''), phone_enc = nullif($4,''), parent_phone_enc = nullif($5,''), phone_bad = $6, phone = '', parent_phone = '' where upload_id = $7 and id = $1`, sp.id, phoneHash, parentHash, phoneEnc, parentEnc, bad, uploadID); err != nil {
				return fmt.Errorf("stage students transform %s: %w", sp.id, err)
			}
		}
		// SEC-006: reward descriptions are sanitized on the staging rows so
		// apply only ever writes sanitized markup to the live table.
		if sanitizeDesc != nil {
			rewardRows, err := tx.Query(ctx, `select id, coalesce(description,'') from mig2.stg_rewards where upload_id = $1`, uploadID)
			if err != nil {
				return fmt.Errorf("stage rewards read: %w", err)
			}
			type stagedReward struct{ id, description string }
			var pendingRewards []stagedReward
			for rewardRows.Next() {
				var sr stagedReward
				if err := rewardRows.Scan(&sr.id, &sr.description); err != nil {
					rewardRows.Close()
					return fmt.Errorf("stage rewards scan: %w", err)
				}
				pendingRewards = append(pendingRewards, sr)
			}
			rewardRows.Close()
			if err := rewardRows.Err(); err != nil {
				return fmt.Errorf("stage rewards read: %w", err)
			}
			for _, sr := range pendingRewards {
				if _, err := tx.Exec(ctx, `update mig2.stg_rewards set description = $2 where upload_id = $3 and id = $1`, sr.id, sanitizeDesc(sr.description), uploadID); err != nil {
					return fmt.Errorf("stage rewards sanitize %s: %w", sr.id, err)
				}
			}
		}
		return nil
	})
}

func isTenDigits(s string) bool {
	if len(s) != 10 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// stagedRows prepends the upload id CopyFrom needs as its first column.
type stagedRows struct {
	recs [][]string
	id   string
	idx  int // -1 until first Next
}

func (r *stagedRows) Next() bool { r.idx++; return r.idx >= 0 && r.idx < len(r.recs) }
func (r *stagedRows) Values() ([]any, error) {
	row := r.recs[r.idx]
	out := make([]any, len(row)+1)
	out[0] = r.id
	for i, v := range row {
		out[i+1] = v
	}
	return out, nil
}
func (r *stagedRows) Err() error { return nil }

// DeleteStaged removes one upload's staging rows (after a successful apply).
func (s *Store) DeleteStaged(ctx context.Context, uploadID uuid.UUID) error {
	return s.InTx(ctx, func(tx Querier) error {
		for _, sp := range BundleSpecs {
			if _, err := tx.Exec(ctx, "delete from mig2."+sp.Table+" where upload_id = $1", uploadID); err != nil {
				return err
			}
		}
		return nil
	})
}

// --- sync_state watermark ---------------------------------------------------

// Watermark returns the last completed sync's snapshot time (nil before the
// first sync: nothing is a conflict yet).
func (s *Store) Watermark(ctx context.Context) (*time.Time, string, error) {
	var at *time.Time
	var hash string
	err := s.pool.QueryRow(ctx, "select last_sync_at, last_manifest_hash from sync_state where id = 1").Scan(&at, &hash)
	return at, hash, err
}

// SetWatermarkTx records the watermark inside a caller-owned tx (the
// full-sync load commits it atomically with the rebuilt data).
func SetWatermarkTx(ctx context.Context, tx Querier, at time.Time, manifestHash string) error {
	_, err := tx.Exec(ctx, `
		update sync_state set last_sync_at = $2, last_manifest_hash = $3, updated_at = now()
		where id = $1`, 1, at, manifestHash)
	return err
}

// SetWatermark records a completed sync's snapshot time and lake hash.
func (s *Store) SetWatermark(ctx context.Context, at time.Time, manifestHash string) error {
	_, err := s.pool.Exec(ctx, `
		update sync_state set last_sync_at = $2, last_manifest_hash = $3, updated_at = now()
		where id = $1`, 1, at, manifestHash)
	return err
}

// --- sync_jobs ---------------------------------------------------------------

// ErrSyncRunning is returned when a sync is already running (INV-4).
var ErrSyncRunning = errors.New("a sync is already running")

// SyncJob is one row of the page's job history.
type SyncJob struct {
	AppliedAt  *time.Time
	ApplyReady bool
	ID         int64
	Kind       string
	Status     string
	Stage      string
	ActorID    *uuid.UUID
	ActorName  string
	StartedAt  time.Time
	FinishedAt *time.Time
	LakeDir    string
	Report     json.RawMessage
	Error      string
}

// SyncJobLeaseTTL is how long a running sync job's owner token stays
// valid without renewal (S19). The job runner renews at a third of this.
const SyncJobLeaseTTL = 90 * time.Second

// CreateSyncJob opens a job/history row. A second running sync violates the
// partial unique index and reports ErrSyncRunning.
func (s *Store) CreateSyncJob(ctx context.Context, kind string, actorID *uuid.UUID, lakeDir string) (int64, error) {
	id, _, err := s.CreateSyncJobOwned(ctx, kind, actorID, lakeDir)
	return id, err
}

// CreateSyncJobOwned opens a job row owned by a fresh token with a leased
// expiry (S19), returning both. If the running slot is held only by an
// expired lease (dead owner), that job is fenced to failed and creation
// retries once; a live owner's slot still reports ErrSyncRunning.
func (s *Store) CreateSyncJobOwned(ctx context.Context, kind string, actorID *uuid.UUID, lakeDir string) (int64, string, error) {
	owner := uuid.NewString()
	for attempt := 0; attempt < 2; attempt++ {
		var id int64
		err := s.pool.QueryRow(ctx, `
			insert into sync_jobs (kind, status, actor_id, lake_dir, owner_token, lease_expires_at)
			values ($1, 'running', $2, $3, $4, now() + $5::interval) returning id`,
			kind, actorID, lakeDir, owner, SyncJobLeaseTTL.String()).Scan(&id)
		if err == nil {
			return id, owner, nil
		}
		if !IsUniqueViolation(err, "") {
			return 0, "", err
		}
		if attempt == 1 {
			return 0, "", ErrSyncRunning
		}
		tag, terr := s.pool.Exec(ctx, `
			update sync_jobs set status = 'failed', stage = 'interrupted',
			    error = 'sync lease expired; taken over by a new run', finished_at = now()
			where status = 'running' and (lease_expires_at is null or lease_expires_at < now())`)
		if terr != nil {
			return 0, "", terr
		}
		if tag.RowsAffected() == 0 {
			return 0, "", ErrSyncRunning
		}
	}
	return 0, "", ErrSyncRunning
}

// RenewSyncJobLease extends a running job's lease. It reports false when
// the caller no longer owns the job (taken over or finished): the runner
// must stop before any further side effect (S19).
func (s *Store) RenewSyncJobLease(ctx context.Context, id int64, owner string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		update sync_jobs set lease_expires_at = now() + $3::interval
		where id = $1 and owner_token = $2 and status = 'running'
		  and (lease_expires_at is null or lease_expires_at > now())`, id, owner, SyncJobLeaseTTL.String())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// SyncJobLeaseLive reports whether id is still this owner's running job
// with a live lease (S19). A NULL lease counts live only when the owner
// token matches, mirroring UpdateSyncJobOwned's fence: publication
// points (watermark, audit, target commit) re-check this before
// committing to a result the takeover may already have replaced.
func (s *Store) SyncJobLeaseLive(ctx context.Context, id int64, owner string) (bool, error) {
	var live bool
	err := s.pool.QueryRow(ctx, `
		select exists(select 1 from sync_jobs
		where id = $1 and owner_token = $2 and status = 'running'
		  and (lease_expires_at is null or lease_expires_at > now()))`, id, owner).Scan(&live)
	if err != nil {
		return false, err
	}
	return live, nil
}

// CreateExportJob records a completed bundle export directly (exports never
// run long enough to be 'running', and never block a sync).
func (s *Store) CreateExportJob(ctx context.Context, actorID *uuid.UUID, report any) (int64, error) {
	raw, err := json.Marshal(report)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.pool.QueryRow(ctx, `
		insert into sync_jobs (kind, status, actor_id, finished_at, report)
		values ('export', 'completed', $1, now(), $2) returning id`, actorID, raw).Scan(&id)
	return id, err
}

// UpdateSyncJob advances a running job: stage text for progress, report JSON
// when done, error text when failed. finished stamps finished_at.
func (s *Store) UpdateSyncJob(ctx context.Context, id int64, status, stage string, report any, errText string, finished bool) error {
	var raw []byte
	if report != nil {
		var err error
		if raw, err = json.Marshal(report); err != nil {
			return err
		}
	}
	tag, err := s.pool.Exec(ctx, `
		update sync_jobs
		set status = $2, stage = $3, report = coalesce($4::jsonb, report), error = $5,
		    finished_at = case when $6 then now() else finished_at end
		where id = $1 and status = 'running'`, id, status, stage, raw, errText, finished)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("sync job %d is not running", id)
	}
	return nil
}

// ErrSyncJobFenced is returned when a job write loses ownership (S19): the
// row is no longer this owner's to advance.
var ErrSyncJobFenced = errors.New("sync job ownership lost")

// UpdateSyncJobOwned is UpdateSyncJob fenced on the owner token and a live
// lease (S19): a replaced owner cannot publish progress or results late.
func (s *Store) UpdateSyncJobOwned(ctx context.Context, id int64, owner, status, stage string, report any, errText string, finished bool) error {
	var raw []byte
	if report != nil {
		var err error
		if raw, err = json.Marshal(report); err != nil {
			return err
		}
	}
	tag, err := s.pool.Exec(ctx, `
		update sync_jobs
		set status = $2, stage = $3, report = coalesce($4::jsonb, report), error = $5,
		    finished_at = case when $6 then now() else finished_at end
		where id = $1 and status = 'running' and owner_token = $7
		  and (lease_expires_at is null or lease_expires_at > now())`, id, status, stage, raw, errText, finished, owner)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: sync job %d", ErrSyncJobFenced, id)
	}
	return nil
}

// GetSyncJob reads one job.
func (s *Store) GetSyncJob(ctx context.Context, id int64) (SyncJob, error) {
	var j SyncJob
	err := s.pool.QueryRow(ctx, `
		select j.id, j.kind, j.status, j.stage, j.actor_id, coalesce(u.full_name,''), j.started_at,
		       j.finished_at, j.lake_dir, j.report, j.error,j.applied_at,
 j.staged_id is not null and j.applied_at is null and j.started_at>now()-interval '24 hours'
 and not exists(select 1 from sync_jobs x where x.id>j.id and (x.applied_at is not null or (x.kind=j.kind and x.status='completed')))
		from sync_jobs j left join users u on u.id = j.actor_id
		where j.id = $1`, id).Scan(&j.ID, &j.Kind, &j.Status, &j.Stage, &j.ActorID, &j.ActorName,
		&j.StartedAt, &j.FinishedAt, &j.LakeDir, &j.Report, &j.Error, &j.AppliedAt, &j.ApplyReady)
	if err != nil {
		return SyncJob{}, err
	}
	return j, nil
}

// FailStaleRunningSyncJobs reconciles jobs a dead process left 'running'
// (boot-time, the mig 0013 pattern): only jobs whose lease has expired (or
// pre-lease rows with none) become failed — a job still owned by a live
// overlapping process is never stolen at boot (S19).
func (s *Store) FailStaleRunningSyncJobs(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		update sync_jobs set status = 'failed', stage = 'interrupted',
		    error = 'server restarted while the sync was running', finished_at = now()
		where status = 'running' and (lease_expires_at is null or lease_expires_at < now())`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// JobHistoryRow is one entry of the jobs list: syncs and exports from
// sync_jobs, bundle uploads from import_batches, newest first.
type JobHistoryRow struct {
	Kind      string // sync | export | upload
	ID        int64
	Status    string
	ActorName string
	At        time.Time
	Summary   string
	Report    json.RawMessage
}

// JobHistory returns the merged recent history (limit newest rows).
func (s *Store) JobHistory(ctx context.Context, limit int, query string, page *domain.Page) ([]JobHistoryRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := queryPage(ctx, s.pool, page, limit, `select kind, id, status, actor_name, at, summary, report`, `from (
		  select j.kind as kind, j.id as id, j.status as status, coalesce(u.full_name,'') as actor_name,
		         j.started_at as at, coalesce(j.error,'') as summary, j.report as report
		  from sync_jobs j left join users u on u.id = j.actor_id
		  union all
		  select 'upload' as kind, b.id as id, b.status as status, coalesce(u.full_name,'') as actor_name,
		         b.created_at as at,
		         b.kind || ': ' || b.succeeded::text || '/' || b.total_rows::text || ' rows' as summary,
		         b.failures as report
		  from import_batches b left join users u on u.id = b.actor_id
		    where b.kind = 'bundle'
		) h where $1 = '' or concat_ws(' ',kind,id,status,actor_name) ilike '%' || $1 || '%'`, `order by at desc, id desc, kind`, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JobHistoryRow{}
	for rows.Next() {
		var r JobHistoryRow
		if err := rows.Scan(&r.Kind, &r.ID, &r.Status, &r.ActorName, &r.At, &r.Summary, &r.Report); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
