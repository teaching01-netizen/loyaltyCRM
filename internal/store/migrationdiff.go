package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// Diff and apply for mig2-staged bundles (doc 09 phases 3 and 6).
//
// Classification precedence per staged row: quarantined (a key or reference
// check fails) > conflict (live row changed after the sync watermark and
// differs) > changed > new. Unchanged rows are total minus the four counts.
// Apply re-checks the same guards inside each statement, so a row counted
// quarantined or conflict in the dry run is also skipped by Apply — the
// report and the write cannot disagree about which rows move (INV-1/INV-3:
// hash verification happens before staging, in the service).
//
// Entities without updated_at (sessions, enrollments, course_campaigns,
// checkins, ledger) cannot be watermark-classified: sessions report
// changed and apply as upserts (the dry run is the review), the rest are
// insert-only by their nature. Ledger rows are never updated (append-only).

// EntityDiff is one entity's dry-run classification.
type EntityDiff struct {
	Entity      string
	Total       int64
	New         int64
	Changed     int64
	Conflict    int64
	Quarantined int64
}

// QuarantineRef is one quarantined staged row for the report.
type QuarantineRef struct {
	Entity string
	Key    string
	Reason string
}

// ApplyEntityResult is one entity's apply outcome.
type ApplyEntityResult struct {
	Entity  string
	Applied int64
	// Conflicts holds staged keys (capped) whose live row is terminal and
	// differs from the staged row (S11): the apply left them unchanged
	// instead of silently skipping. ConflictCount is the full total.
	Conflicts     []string
	ConflictCount int64
	Err           string
}

type diffQueries struct {
	entity    string
	quar      string // boolean predicate over staged alias s (upload $1)
	newQ      string
	changedQ  string
	conflictQ string
}

// liveOrStaged fragment helpers (staged = same upload).
func diffQueriesFor() []diffQueries {
	return []diffQueries{
		{entity: "roles",
			quar:      `exists (select 1 from roles l where l.id = s.id::bigint and l.name <> s.name)`,
			newQ:      `not exists (select 1 from roles l where l.name = s.name)`,
			changedQ:  `exists (select 1 from roles l where l.name = s.name and l.permissions is distinct from s.permissions::text[])`,
			conflictQ: `exists (select 1 from roles l where l.name = s.name and l.permissions is distinct from s.permissions::text[] and $2::timestamptz is not null and l.updated_at > $2::timestamptz)`},
		{entity: "users",
			quar: `exists (select 1 from users l where l.email = s.email::citext and l.id <> s.id::uuid)
			   or (not exists (select 1 from roles l where l.id = s.role_id::bigint)
			       and not exists (select 1 from mig2.stg_roles r where r.upload_id = $1 and r.id = s.role_id))`,
			newQ:      `not exists (select 1 from users l where l.id = s.id::uuid)`,
			changedQ:  `exists (select 1 from users l where l.id = s.id::uuid and (l.email is distinct from s.email::citext or l.full_name <> s.full_name or l.password_hash <> s.password_hash or l.role_id <> s.role_id::bigint or l.is_active <> s.is_active::boolean))`,
			conflictQ: `exists (select 1 from users l where l.id = s.id::uuid and (l.email is distinct from s.email::citext or l.full_name <> s.full_name or l.password_hash <> s.password_hash or l.role_id <> s.role_id::bigint or l.is_active <> s.is_active::boolean) and $2::timestamptz is not null and l.updated_at > $2::timestamptz)`},
		{entity: "campaigns",
			quar:      `s.code <> '' and exists (select 1 from campaigns l where l.code = s.code and l.id <> s.id::bigint)`,
			newQ:      `not exists (select 1 from campaigns l where l.id = s.id::bigint)`,
			changedQ:  `exists (select 1 from campaigns l where l.id = s.id::bigint and (coalesce(l.code,'') <> s.code or l.name <> s.name or l.kind <> s.kind or l.points <> s.points::int or l.limit_per_student is distinct from nullif(s.limit_per_student,'')::int or l.is_active <> s.is_active::boolean))`,
			conflictQ: `exists (select 1 from campaigns l where l.id = s.id::bigint and (coalesce(l.code,'') <> s.code or l.name <> s.name or l.kind <> s.kind or l.points <> s.points::int or l.limit_per_student is distinct from nullif(s.limit_per_student,'')::int or l.is_active <> s.is_active::boolean) and $2::timestamptz is not null and l.updated_at > $2::timestamptz)`},
		// keep in sync with domain.ValidWCode
		{entity: "students",
			quar: `s.wcode !~ '^W[0-9]{6}$'
			   or s.phone_bad
			   or exists (select 1 from students l where l.wcode = s.wcode and l.id <> s.id::uuid)`,
			newQ:      `not exists (select 1 from students l where l.id = s.id::uuid)`,
			changedQ:  `exists (select 1 from students l where l.id = s.id::uuid and (l.wcode <> s.wcode or l.first_name_en <> s.first_name_en or l.last_name_en <> s.last_name_en or l.nickname is distinct from nullif(s.nickname,'') or l.school is distinct from nullif(s.school,'') or l.phone_hash is distinct from nullif(s.phone_hash,'') or l.parent_phone_hash is distinct from nullif(s.parent_phone_hash,'') or l.avatar_url is distinct from nullif(s.avatar_url,'') or l.is_active <> s.is_active::boolean or l.terminated_at is distinct from nullif(s.terminated_at,'')::timestamptz or l.expires_at is distinct from nullif(s.expires_at,'')::timestamptz))`,
			conflictQ: `exists (select 1 from students l where l.id = s.id::uuid and (l.wcode <> s.wcode or l.first_name_en <> s.first_name_en or l.last_name_en <> s.last_name_en or l.nickname is distinct from nullif(s.nickname,'') or l.school is distinct from nullif(s.school,'') or l.phone_hash is distinct from nullif(s.phone_hash,'') or l.parent_phone_hash is distinct from nullif(s.parent_phone_hash,'') or l.avatar_url is distinct from nullif(s.avatar_url,'') or l.is_active <> s.is_active::boolean or l.terminated_at is distinct from nullif(s.terminated_at,'')::timestamptz or l.expires_at is distinct from nullif(s.expires_at,'')::timestamptz) and $2::timestamptz is not null and l.updated_at > $2::timestamptz)`},
		{entity: "courses",
			quar: `s.teacher_id <> '' and not exists (select 1 from users l where l.id = s.teacher_id::uuid)
			   and not exists (select 1 from mig2.stg_users u where u.upload_id = $1 and u.id = s.teacher_id)`,
			newQ:      `not exists (select 1 from courses l where l.id = s.id::bigint)`,
			changedQ:  `exists (select 1 from courses l where l.id = s.id::bigint and (l.name <> s.name or l.detail is distinct from nullif(s.detail,'') or l.image_url is distinct from nullif(s.image_url,'') or l.teacher_id is distinct from nullif(s.teacher_id,'')::uuid or l.starts_on::text <> s.starts_on or l.ends_on::text <> s.ends_on or l.is_active <> s.is_active::boolean or l.limit_participation_points is distinct from nullif(s.limit_participation_points,'')::int))`,
			conflictQ: `exists (select 1 from courses l where l.id = s.id::bigint and (l.name <> s.name or l.detail is distinct from nullif(s.detail,'') or l.image_url is distinct from nullif(s.image_url,'') or l.teacher_id is distinct from nullif(s.teacher_id,'')::uuid or l.starts_on::text <> s.starts_on or l.ends_on::text <> s.ends_on or l.is_active <> s.is_active::boolean or l.limit_participation_points is distinct from nullif(s.limit_participation_points,'')::int) and $2::timestamptz is not null and l.updated_at > $2::timestamptz)`},
		{entity: "course_campaigns",
			quar: `(not exists (select 1 from courses l where l.id = s.course_id::bigint) and not exists (select 1 from mig2.stg_courses c where c.upload_id = $1 and c.id = s.course_id))
			   or (not exists (select 1 from campaigns l where l.id = s.campaign_id::bigint) and not exists (select 1 from mig2.stg_campaigns c where c.upload_id = $1 and c.id = s.campaign_id))`,
			newQ: `not exists (select 1 from course_campaigns l where l.course_id = s.course_id::bigint and l.campaign_id = s.campaign_id::bigint and l.purpose = s.purpose)`},
		{entity: "enrollments",
			quar: `(not exists (select 1 from courses l where l.id = s.course_id::bigint) and not exists (select 1 from mig2.stg_courses c where c.upload_id = $1 and c.id = s.course_id))
			   or (not exists (select 1 from students l where l.id = s.student_id::uuid) and not exists (select 1 from mig2.stg_students st where st.upload_id = $1 and st.id = s.student_id))`,
			newQ: `not exists (select 1 from enrollments l where l.course_id = s.course_id::bigint and l.student_id = s.student_id::uuid)`},
		{entity: "rewards",
			quar:      `false`,
			newQ:      `not exists (select 1 from rewards l where l.id = s.id::bigint)`,
			changedQ:  `exists (select 1 from rewards l where l.id = s.id::bigint and (l.name <> s.name or l.description is distinct from nullif(s.description,'') or l.image_url is distinct from nullif(s.image_url,'') or l.points <> s.points::int or l.starts_on::text <> s.starts_on or l.ends_on::text <> s.ends_on or l.is_active <> s.is_active::boolean or l.ordering <> s.ordering::int))`,
			conflictQ: `exists (select 1 from rewards l where l.id = s.id::bigint and (l.name <> s.name or l.description is distinct from nullif(s.description,'') or l.image_url is distinct from nullif(s.image_url,'') or l.points <> s.points::int or l.starts_on::text <> s.starts_on or l.ends_on::text <> s.ends_on or l.is_active <> s.is_active::boolean or l.ordering <> s.ordering::int) and $2::timestamptz is not null and l.updated_at > $2::timestamptz)`},
		{entity: "sessions",
			quar: `exists (select 1 from attendance_sessions l where l.course_id = s.course_id::bigint and l.seq = s.seq::smallint and l.id <> s.id::bigint)
			   or (not exists (select 1 from courses l where l.id = s.course_id::bigint) and not exists (select 1 from mig2.stg_courses c where c.upload_id = $1 and c.id = s.course_id))
			   or (not exists (select 1 from campaigns l where l.id = s.campaign_id::bigint) and not exists (select 1 from mig2.stg_campaigns c where c.upload_id = $1 and c.id = s.campaign_id))`,
			newQ:     `not exists (select 1 from attendance_sessions l where l.id = s.id::bigint)`,
			changedQ: `exists (select 1 from attendance_sessions l where l.id = s.id::bigint and (l.course_id <> s.course_id::bigint or l.campaign_id <> s.campaign_id::bigint or l.seq <> s.seq::smallint or l.name <> s.name or l.starts_at is distinct from nullif(s.starts_at,'')::timestamptz or l.ends_at is distinct from nullif(s.ends_at,'')::timestamptz or l.status <> s.status))`},
		{entity: "checkins",
			quar: `(not exists (select 1 from attendance_sessions l where l.id = s.session_id::bigint) and not exists (select 1 from mig2.stg_sessions se where se.upload_id = $1 and se.id = s.session_id))
			   or (not exists (select 1 from students l where l.id = s.student_id::uuid) and not exists (select 1 from mig2.stg_students st where st.upload_id = $1 and st.id = s.student_id))`,
			newQ: `not exists (select 1 from checkins l where l.session_id = s.session_id::bigint and l.student_id = s.student_id::uuid)`},
		ledgerDiff(),
		{entity: "redemptions",
			quar: `(not exists (select 1 from students l where l.id = s.student_id::uuid) and not exists (select 1 from mig2.stg_students st where st.upload_id = $1 and st.id = s.student_id))
			   or (not exists (select 1 from rewards l where l.id = s.reward_id::bigint) and not exists (select 1 from mig2.stg_rewards r where r.upload_id = $1 and r.id = s.reward_id))`,
			newQ:      `not exists (select 1 from redemptions l where l.id = s.id::bigint)`,
			changedQ:  `exists (select 1 from redemptions l where l.id = s.id::bigint and l.status = 'awaiting' and (l.student_id <> s.student_id::uuid or l.reward_id <> s.reward_id::bigint or l.points <> s.points::int or l.status <> s.status or l.reason is distinct from nullif(s.reason,'') or l.resolved_at is distinct from nullif(s.resolved_at,'')::timestamptz or l.resolved_by is distinct from nullif(s.resolved_by,'')::uuid))`,
			conflictQ: `exists (select 1 from redemptions l where l.id = s.id::bigint and l.status <> 'awaiting' and (l.student_id <> s.student_id::uuid or l.reward_id <> s.reward_id::bigint or l.points <> s.points::int or l.status <> s.status or l.reason is distinct from nullif(s.reason,'') or l.resolved_at is distinct from nullif(s.resolved_at,'')::timestamptz or l.resolved_by is distinct from nullif(s.resolved_by,'')::uuid))`},
	}
}

// ledgerTuple is the business-identity comparison between a staged ledger
// row (s) and a live row (l): everything but the source id. Shared by diff
// and apply so preview and commit cannot disagree (S12).
const ledgerTuple = `l.student_id = s.student_id::uuid and l.points = s.points::int and l.origin = s.origin
		and l.campaign_id is not distinct from nullif(s.campaign_id,'')::bigint
		and l.course_id is not distinct from nullif(s.course_id,'')::bigint
		and l.session_id is not distinct from nullif(s.session_id,'')::bigint
		and l.reward_id is not distinct from nullif(s.reward_id,'')::bigint
		and l.redemption_id is not distinct from nullif(s.redemption_id,'')::bigint
		and l.description = s.description
		and l.campaign_limit is not distinct from nullif(s.campaign_limit,'')::int
		and l.corrects_entry_id is not distinct from nullif(s.corrects_entry_id,'')::bigint
		and l.actor_id is not distinct from nullif(s.actor_id,'')::uuid
		and l.created_at = s.created_at::timestamptz`

// ledgerTupleBlocker is true when a live tuple twin (different id) was
// itself landed by a bundle from a different source id (S12): a suspected
// rekey. An unmapped (app-created) twin does not block; its bundle twin
// applies and is mapped. Mirrored by diff (preview) and apply alike.
const ledgerTupleBlocker = "exists (select 1 from points_ledger l join mig_ledger_map m on m.ledger_id = l.id and m.source_space = '" + ledgerSourceSpace + "' where " + ledgerTuple + " and l.id::text <> s.id and m.source_id <> s.id::bigint)"

// redemptionLiveDiffers compares a staged redemption (alias s) with its
// live row (alias l) on the identity fields; shared by the S11 conflict
// probe and the S09 orphan guard exemption.
const redemptionLiveDiffers = "l.student_id <> s.student_id::uuid or l.reward_id <> s.reward_id::bigint or l.points <> s.points::int or l.status <> s.status or l.reason is distinct from nullif(s.reason,'') or l.resolved_at is distinct from nullif(s.resolved_at,'')::timestamptz or l.resolved_by is distinct from nullif(s.resolved_by,'')::uuid"

// redemptionConflictProbeSQL returns staged redemption keys whose live
// row is terminal and differs (S11), with the full count as a window
// column so callers can cap the key list without losing the total.
const redemptionConflictProbeSQL = "select s.id::text, count(*) over () from mig2.stg_redemptions s join redemptions l on l.id = s.id::bigint where s.upload_id = $1 and l.status <> 'awaiting' and (" + redemptionLiveDiffers + ") order by s.id::bigint limit 21"

func ledgerDiff() diffQueries {
	tuple := ledgerTuple
	quar := `(not exists (select 1 from students l where l.id = s.student_id::uuid) and not exists (select 1 from mig2.stg_students st where st.upload_id = $1 and st.id = s.student_id))
		or (s.campaign_id <> '' and not exists (select 1 from campaigns l where l.id = s.campaign_id::bigint) and not exists (select 1 from mig2.stg_campaigns c where c.upload_id = $1 and c.id = s.campaign_id))
		or (s.course_id <> '' and not exists (select 1 from courses l where l.id = s.course_id::bigint) and not exists (select 1 from mig2.stg_courses c where c.upload_id = $1 and c.id = s.course_id))
		or (s.session_id <> '' and not exists (select 1 from attendance_sessions l where l.id = s.session_id::bigint) and not exists (select 1 from mig2.stg_sessions se where se.upload_id = $1 and se.id = s.session_id))
		or (s.reward_id <> '' and not exists (select 1 from rewards l where l.id = s.reward_id::bigint) and not exists (select 1 from mig2.stg_rewards r where r.upload_id = $1 and r.id = s.reward_id))
		or (s.campaign_limit = '1' and s.origin = 'campaign' and s.corrects_entry_id = '' and exists (select 1 from points_ledger l where l.origin = 'campaign' and l.campaign_limit = 1 and l.corrects_entry_id is null and l.student_id = s.student_id::uuid and l.campaign_id = nullif(s.campaign_id,'')::bigint and l.id::text <> s.id))
		or (s.campaign_limit = '1' and s.origin = 'campaign' and s.corrects_entry_id = '' and exists (select 1 from mig2.stg_ledger o where o.upload_id = $1 and o.campaign_limit = '1' and o.origin = 'campaign' and o.corrects_entry_id = '' and o.student_id = s.student_id and o.campaign_id = s.campaign_id and o.id::bigint < s.id::bigint))
		or ` + ledgerTupleBlocker + `
		or (s.corrects_entry_id <> '' and not exists (select 1 from points_ledger x where x.id = s.corrects_entry_id::bigint) and not exists (select 1 from mig2.stg_ledger o where o.upload_id = $1 and o.id = s.corrects_entry_id))`
	return diffQueries{
		entity: "ledger",
		quar:   quar,
		newQ: `not exists (select 1 from points_ledger l where l.id::text = s.id)
		   and not (` + ledgerTupleBlocker + `)`,
		changedQ: `exists (select 1 from points_ledger l where l.id::text = s.id and not (` + tuple + `))`,
	}
}

func (s *Store) countWhere(ctx context.Context, table, pred string, uploadID uuid.UUID, watermark *time.Time) (int64, error) {
	var n int64
	q := "select count(*) from mig2." + table + " s where s.upload_id = $1 and (" + pred + ")"
	args := []any{uploadID}
	if strings.Contains(pred, "$2") {
		args = append(args, watermark)
	}
	err := s.pool.QueryRow(ctx, q, args...).Scan(&n)
	return n, err
}

// DiffBundle classifies one staged upload against the live database.
func (s *Store) DiffBundle(ctx context.Context, uploadID uuid.UUID, watermark *time.Time) ([]EntityDiff, error) {
	out := make([]EntityDiff, 0, len(BundleSpecs))
	for _, sp := range BundleSpecs {
		var dq *diffQueries
		for i := range allDiffQueries {
			if allDiffQueries[i].entity == sp.Entity {
				dq = &allDiffQueries[i]
				break
			}
		}
		if dq == nil {
			return nil, fmt.Errorf("diff: no queries for entity %s", sp.Entity)
		}
		d := EntityDiff{Entity: sp.Entity}
		var err error
		if d.Total, err = s.countWhere(ctx, sp.Table, "true", uploadID, watermark); err != nil {
			return nil, fmt.Errorf("diff %s total: %w", sp.Entity, err)
		}
		notQuar := "not (" + dq.quar + ")"
		if d.Quarantined, err = s.countWhere(ctx, sp.Table, dq.quar, uploadID, watermark); err != nil {
			return nil, fmt.Errorf("diff %s quarantined: %w", sp.Entity, err)
		}
		if dq.newQ != "" {
			if d.New, err = s.countWhere(ctx, sp.Table, notQuar+" and ("+dq.newQ+")", uploadID, watermark); err != nil {
				return nil, fmt.Errorf("diff %s new: %w", sp.Entity, err)
			}
		}
		if dq.changedQ != "" {
			if d.Changed, err = s.countWhere(ctx, sp.Table, notQuar+" and ("+dq.changedQ+")", uploadID, watermark); err != nil {
				return nil, fmt.Errorf("diff %s changed: %w", sp.Entity, err)
			}
		}
		if dq.conflictQ != "" {
			if d.Conflict, err = s.countWhere(ctx, sp.Table, notQuar+" and ("+dq.conflictQ+")", uploadID, watermark); err != nil {
				return nil, fmt.Errorf("diff %s conflict: %w", sp.Entity, err)
			}
		}
		out = append(out, d)
	}
	return out, nil
}

var allDiffQueries = diffQueriesFor()

// QuarantineSamples lists some quarantined staged rows per entity for the
// report. Reasons are coarse per entity (key collision vs unresolved
// reference); the counts are exact.
func (s *Store) QuarantineSamples(ctx context.Context, uploadID uuid.UUID, watermark *time.Time, limit int) ([]QuarantineRef, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	keys := map[string]string{
		"roles":            "s.name",
		"users":            "s.email",
		"campaigns":        "coalesce(nullif(s.code,''), s.id)",
		"students":         "s.wcode",
		"courses":          "s.id",
		"course_campaigns": "s.course_id || ':' || s.campaign_id || ':' || s.purpose",
		"enrollments":      "s.course_id || ':' || s.student_id",
		"rewards":          "s.id",
		"sessions":         "s.id",
		"checkins":         "s.session_id || ':' || s.student_id",
		"ledger":           "s.id",
		"redemptions":      "s.id",
	}
	reasons := map[string]string{
		"roles":            "id/name collision with a different live row",
		"users":            "email collision or unresolved role",
		"campaigns":        "code collision with a different live row",
		"students":         "bad W-code, bad phone, or W-code collision",
		"courses":          "unresolved teacher",
		"course_campaigns": "unresolved course or campaign",
		"enrollments":      "unresolved course or student",
		"rewards":          "quarantined row",
		"sessions":         "sequence collision or unresolved course/campaign",
		"checkins":         "unresolved session or student",
		"ledger":           "unresolved reference, limit-1 duplicate, or rekeyed bundle row",
		"redemptions":      "unresolved student or reward",
	}
	out := []QuarantineRef{}
	for _, sp := range BundleSpecs {
		var dq *diffQueries
		for i := range allDiffQueries {
			if allDiffQueries[i].entity == sp.Entity {
				dq = &allDiffQueries[i]
				break
			}
		}
		if dq == nil || dq.quar == "false" {
			continue
		}
		qargs := []any{uploadID}
		if strings.Contains(dq.quar, "$2") {
			qargs = append(qargs, watermark)
		}
		qargs = append(qargs, limit)
		q := "select " + keys[sp.Entity] + " from mig2." + sp.Table + " s where s.upload_id = $1 and (" + dq.quar + ") limit $" + strconv.Itoa(len(qargs))
		rows, err := s.pool.Query(ctx, q, qargs...)
		if err != nil {
			return nil, fmt.Errorf("quarantine %s: %w", sp.Entity, err)
		}
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, QuarantineRef{Entity: sp.Entity, Key: key, Reason: reasons[sp.Entity]})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// --- apply -------------------------------------------------------------------

type applyStmt struct {
	entity        string
	sql           string
	extra         []string // same-tx follow-ups (audit cols, corrections, balances)
	safe          bool     // included in sync-apply (doc 09 phase 6)
	orEmpty       bool     // entity may have zero staged rows; still fine to run
	group         string   // non-empty: consecutive stmts sharing a group run in ONE transaction (S09 linked ledger+redemptions)
	conflictProbe string   // optional probe run after the main statement in the same tx; returns (key,total) rows (S11)
}

// correctionInsertSQL is one correction phase (S10): staged corrections
// whose original is now live. ledgerExtras repeats it so chains resolve.
const correctionInsertSQL = `
				insert into points_ledger (id, student_id, points, origin, campaign_id, course_id, session_id,
				       reward_id, redemption_id, description, campaign_limit, corrects_entry_id, actor_id, created_at)
				select s.id::bigint, s.student_id::uuid, s.points::int, s.origin,
				       nullif(s.campaign_id,'')::bigint, nullif(s.course_id,'')::bigint, nullif(s.session_id,'')::bigint,
				       nullif(s.reward_id,'')::bigint, nullif(s.redemption_id,'')::bigint, s.description,
				       nullif(s.campaign_limit,'')::int, nullif(s.corrects_entry_id,'')::bigint, nullif(s.actor_id,'')::uuid, s.created_at::timestamptz
				from mig2.stg_ledger s
				where s.upload_id = $1
				  and s.points::int <> 0
				  and s.corrects_entry_id <> ''
				  and exists (select 1 from students l where l.id = s.student_id::uuid)
				  and (s.campaign_id = '' or exists (select 1 from campaigns l where l.id = s.campaign_id::bigint))
				  and (s.course_id = '' or exists (select 1 from courses l where l.id = s.course_id::bigint))
				  and (s.session_id = '' or exists (select 1 from attendance_sessions l where l.id = s.session_id::bigint))
				  and (s.reward_id = '' or exists (select 1 from rewards l where l.id = s.reward_id::bigint))
				  and (s.redemption_id = '' or exists (select 1 from redemptions l where l.id = s.redemption_id::bigint))
				  and (s.actor_id = '' or exists (select 1 from users l where l.id = s.actor_id::uuid))
				  and exists (select 1 from points_ledger x where x.id = s.corrects_entry_id::bigint)
				  and not (` + ledgerTupleBlocker + `)
				on conflict (id) do nothing`

// mappingInsertSQL records source identity for staged ledger rows that
// landed live with their staged tuple (S12). Runs after all insert phases
// so correction rows that landed in a phase are mapped too.
const mappingInsertSQL = `
				insert into mig_ledger_map (source_space, source_id, ledger_id)
				select '` + ledgerSourceSpace + `', s.id::bigint, l.id
				from mig2.stg_ledger s
				join points_ledger l on l.id = s.id::bigint
				where s.upload_id = $1
				  and (` + ledgerTuple + `)
				on conflict (source_space, source_id) do nothing`

// ledgerGuardSQL is the linked-group integrity guard (S09/S10), run last
// in the group transaction so any failure rolls back redemptions+ledger
// together (never an orphan redemption or spend).
const ledgerGuardSQL = `do $guard$ declare up uuid := current_setting('staff.upload_id')::uuid; begin
  if exists (
    select 1 from mig2.stg_ledger s
    join redemptions r on r.id=nullif(s.redemption_id,'')::bigint
    where s.upload_id=up and s.origin='redemption'
      and (r.student_id<>s.student_id::uuid or r.reward_id is distinct from nullif(s.reward_id,'')::bigint
        or (select count(*) from points_ledger d where d.redemption_id=r.id and d.corrects_entry_id is null and d.origin='redemption')<>1
        or (s.corrects_entry_id='' and s.points::int<>-r.points)
        or (s.corrects_entry_id<>'' and (s.points::int<>r.points or r.status not in ('cancelled','rejected')
          or not exists(select 1 from points_ledger x where x.id=s.corrects_entry_id::bigint and x.redemption_id=r.id
            and x.origin='redemption' and x.corrects_entry_id is null and x.points=-r.points))))
  ) then
    raise exception 'inconsistent redemption history' using errcode='check_violation';
  end if;
  if exists (
    select 1 from mig2.stg_ledger s
    where s.upload_id = up and s.origin = 'redemption' and s.redemption_id <> '' and s.corrects_entry_id = ''
    group by s.redemption_id having count(*) <> 1
  ) then
    raise exception 'linked bundle import rejected: a redemption has more than one staged spend' using errcode = 'check_violation';
  end if;
  if exists (
    select 1 from mig2.stg_ledger s
    where s.upload_id = up and s.origin = 'redemption' and s.redemption_id <> ''
      and not exists (select 1 from points_ledger l where l.id = s.id::bigint and (` + ledgerTuple + `))
  ) then
    raise exception 'linked bundle import rejected: a staged spend did not land with its redemption; fix the bundle and re-apply' using errcode = 'check_violation';
  end if;
  if exists (
    select 1
    from mig2.stg_redemptions r
    join redemptions l on l.id = r.id::bigint
    join mig2.stg_ledger s on s.upload_id = up and s.origin = 'redemption' and s.redemption_id = r.id and s.corrects_entry_id = ''
    where r.upload_id = up
      and (s.student_id::uuid is distinct from l.student_id
           or nullif(s.points,'')::int is distinct from -l.points
           or nullif(s.reward_id,'')::bigint is distinct from l.reward_id)
  ) then
    raise exception 'linked bundle import rejected: a staged spend does not match its redemption (student, points or reward)' using errcode = 'check_violation';
  end if;
  if exists (
    select 1
    from mig2.stg_redemptions s
    join redemptions l on l.id = s.id::bigint
    where s.upload_id = up
      and not exists (select 1 from points_ledger debit where debit.redemption_id=l.id and debit.origin='redemption'
        and debit.corrects_entry_id is null and debit.student_id=l.student_id and debit.reward_id=l.reward_id and debit.points=-l.points)
      and not (l.status <> 'awaiting' and (` + redemptionLiveDiffers + `))
  ) then
    raise exception 'missing matching debit' using errcode='check_violation';
  end if;
  if exists (
    select 1 from mig2.stg_redemptions s join redemptions l on l.id=s.id::bigint
    where s.upload_id = up
      and not exists (select 1 from mig2.stg_ledger st where st.upload_id = up and st.origin = 'redemption' and st.redemption_id = s.id)
      and not exists (select 1 from points_ledger x where x.redemption_id = l.id)
      and not (l.status <> 'awaiting' and (` + redemptionLiveDiffers + `))
  ) then
    raise exception 'linked bundle import rejected: a staged redemption has no spend (orphan redemption); fix the bundle and re-apply' using errcode = 'check_violation';
  end if;
  if exists (
    select 1 from mig2.stg_ledger s
    where s.upload_id = up and s.corrects_entry_id <> ''
    group by s.corrects_entry_id having count(*) > 1
  ) then
    raise exception 'linked bundle import rejected: an original has more than one staged correction' using errcode = 'check_violation';
  end if;
  if exists (
    select 1 from mig2.stg_ledger s
    join points_ledger x on x.id = nullif(s.corrects_entry_id,'')::bigint
    where s.upload_id = up and s.corrects_entry_id <> ''
      and x.student_id <> s.student_id::uuid
  ) then
    raise exception 'linked bundle import rejected: a correction student differs from the original student' using errcode = 'check_violation';
  end if;
  if exists (
    select 1 from mig2.stg_ledger s
    where s.upload_id = up and s.corrects_entry_id <> ''
      and not exists (select 1 from points_ledger x where x.id = s.corrects_entry_id::bigint)
  ) then
    raise exception 'linked bundle import rejected: a correction references a missing original' using errcode = 'check_violation';
  end if;
end $guard$`

// ledgerExtras is the linked-group follow-up program for the ledger
// statement: correction phases (S10: generated, 8 passes so correction
// chains up to length 8 resolve; cycles still fail the missing-original
// guard), the S12 source mapping, the balance recompute, and the guard.
func ledgerExtras() []string {
	extras := make([]string, 0, 12)
	for i := 0; i < 8; i++ {
		extras = append(extras, correctionInsertSQL)
	}
	extras = append(extras, mappingInsertSQL, `select student_id from point_balances where student_id in (select student_id::uuid from mig2.stg_ledger where upload_id=$1) order by student_id for update`, `
				update point_balances b set balance = coalesce((select sum(points) from points_ledger where student_id = b.student_id), 0),
				       updated_at = now()
				where b.student_id in (select distinct student_id::uuid from mig2.stg_ledger where upload_id = $1)`, `
				select set_config('staff.upload_id', $1::text, true)`, ledgerGuardSQL)
	return extras
}

// applyStmts is the upsert program in FK order. $1 = upload_id, $2 = watermark
// (nullable). Guards mirror the diff quarantine predicates with live-only FK
// checks (earlier entities have committed by the time later ones run), and
// the DO UPDATE WHERE clauses enforce the watermark (INV-1) inside the
// statement, so a conflict row cannot move even if counted wrong upstream.
func applyStmts(syncMode bool) []applyStmt {
	wm := `($2::timestamptz is null or %s.updated_at <= $2::timestamptz)`
	sessionConflict := `on conflict (id) do update set course_id = excluded.course_id, campaign_id = excluded.campaign_id,
			       seq = excluded.seq, name = excluded.name, starts_at = excluded.starts_at, ends_at = excluded.ends_at,
			       status = excluded.status, closed_at = excluded.closed_at, closed_by = excluded.closed_by where attendance_sessions.status <> 'live'`
	scope := func(table string) string {
		if !syncMode {
			return ""
		}
		return ` and not exists(select 1 from sync_origin o where o.entity='` + table + `' and o.source_id=s.id
 and (o.source_hash=` + sourceFingerprint + ` or not exists(select 1 from ` + table + ` t where t.id::text=s.id)))`
	}
	updateGuard := func(table string) string {
		if !syncMode {
			return fmt.Sprintf(wm, table)
		}
		return `exists(select 1 from sync_origin o where o.entity='` + table + `'
 and o.source_id=` + table + `.id::text and o.local_hash=md5(to_jsonb(` + table + `)::text))`
	}
	if syncMode {
		sessionConflict = "on conflict do nothing"
	}
	// A matching numeric ID alone cannot identify a legacy parent. Only link
	// records to a parent whose staged and live fields agree after the upsert.
	parents := func(pairs ...string) string {
		if !syncMode {
			return ""
		}
		var guard strings.Builder
		for i := 0; i < len(pairs); i += 2 {
			entity, key := pairs[i], pairs[i+1]
			for _, d := range allDiffQueries {
				if d.entity == entity {
					guard.WriteString(" and exists(select 1 from mig2.stg_" + entity + " p where p.upload_id=$1 and p.id=s." + key + " and not (" + strings.ReplaceAll(d.changedQ, "s.", "p.") + "))")
				}
			}
		}
		return guard.String()
	}
	return []applyStmt{
		{entity: "roles", safe: false, sql: `
			insert into roles (id, name, permissions, created_at, updated_at)
			select s.id::bigint, s.name, s.permissions::text[],
			       coalesce(nullif(s.created_at,'')::timestamptz, now()),
			       coalesce(nullif(s.updated_at,'')::timestamptz, now())
			from mig2.stg_roles s
			where s.upload_id = $1
			  and not exists (select 1 from roles l where l.id = s.id::bigint and l.name <> s.name)
			on conflict (name) do update set permissions = excluded.permissions, updated_at = excluded.updated_at
			where ` + fmt.Sprintf(wm, "roles")},
		{entity: "users", safe: false, sql: `
			insert into users (id, email, full_name, password_hash, role_id, is_active, created_at, updated_at)
			select s.id::uuid, s.email::citext, s.full_name, s.password_hash, s.role_id::bigint, s.is_active::boolean,
			       coalesce(nullif(s.created_at,'')::timestamptz, now()),
			       coalesce(nullif(s.updated_at,'')::timestamptz, now())
			from mig2.stg_users s
			where s.upload_id = $1
			  and not exists (select 1 from users l where l.email = s.email::citext and l.id <> s.id::uuid)
			  and exists (select 1 from roles l where l.id = s.role_id::bigint)
			on conflict (id) do update set email = excluded.email, full_name = excluded.full_name,
			       password_hash = excluded.password_hash, role_id = excluded.role_id,
			       is_active = excluded.is_active, updated_at = excluded.updated_at
			where ` + fmt.Sprintf(wm, "users"),
			extra: []string{`
			update users u set created_by = nullif(s.created_by,'')::uuid, updated_by = nullif(s.updated_by,'')::uuid
			from mig2.stg_users s
			where s.upload_id = $1 and u.id = s.id::uuid
			  and (s.created_by = '' or exists (select 1 from users x where x.id = s.created_by::uuid))
			  and (s.updated_by = '' or exists (select 1 from users x where x.id = s.updated_by::uuid))`}},
		{entity: "campaigns", safe: true, sql: `
			insert into campaigns (id, code, name, kind, points, limit_per_student, is_active, created_at, updated_at)
			select s.id::bigint, nullif(s.code,''), s.name, s.kind, s.points::int, nullif(s.limit_per_student,'')::int,
			       s.is_active::boolean,
			       coalesce(nullif(s.created_at,'')::timestamptz, now()),
			       coalesce(nullif(s.updated_at,'')::timestamptz, now())
			from mig2.stg_campaigns s
			where s.upload_id = $1` + scope("campaigns") + `
			  and not (s.code <> '' and exists (select 1 from campaigns l where l.code = s.code and l.id <> s.id::bigint))
			on conflict (id) do update set code = excluded.code, name = excluded.name, kind = excluded.kind,
			       points = excluded.points, limit_per_student = excluded.limit_per_student,
			       is_active = excluded.is_active, updated_at = excluded.updated_at
			where ` + updateGuard("campaigns")},
		// keep in sync with domain.ValidWCode
		{entity: "students", safe: true, sql: `
			insert into students (id, wcode, first_name_en, last_name_en, nickname, school, phone_hash, parent_phone_hash, phone_enc, parent_phone_enc,
			       avatar_url, is_active, terminated_at, expires_at, created_at, updated_at)
			select s.id::uuid, s.wcode, s.first_name_en, s.last_name_en, nullif(s.nickname,''), nullif(s.school,''),
			       nullif(s.phone_hash,''), nullif(s.parent_phone_hash,''), nullif(s.phone_enc,''), nullif(s.parent_phone_enc,''), nullif(s.avatar_url,''), s.is_active::boolean,
			       nullif(s.terminated_at,'')::timestamptz, nullif(s.expires_at,'')::timestamptz,
			       coalesce(nullif(s.created_at,'')::timestamptz, now()),
			       coalesce(nullif(s.updated_at,'')::timestamptz, now())
			from mig2.stg_students s
			where s.upload_id = $1` + scope("students") + `
			  and s.wcode ~ '^W[0-9]{6}$'
			  and not s.phone_bad
			  and not exists (select 1 from students l where l.wcode = s.wcode and l.id <> s.id::uuid)
			on conflict (id) do update set wcode = excluded.wcode, first_name_en = excluded.first_name_en,
			       last_name_en = excluded.last_name_en, nickname = excluded.nickname, school = excluded.school,
			       phone_hash = excluded.phone_hash, parent_phone_hash = excluded.parent_phone_hash, phone_enc = excluded.phone_enc, parent_phone_enc = excluded.parent_phone_enc, avatar_url = excluded.avatar_url,
			       is_active = excluded.is_active, terminated_at = excluded.terminated_at,
			       expires_at = excluded.expires_at, updated_at = excluded.updated_at
			where ` + updateGuard("students")},
		{entity: "courses", safe: true, sql: `
			insert into courses (id, name, detail, image_url, teacher_id, starts_on, ends_on, is_active,
			       limit_participation_points, created_at, created_by, updated_at, updated_by)
			select s.id::bigint, s.name, nullif(s.detail,''), nullif(s.image_url,''), nullif(s.teacher_id,'')::uuid,
			       s.starts_on::date, s.ends_on::date, s.is_active::boolean,
			       nullif(s.limit_participation_points,'')::int,
			       coalesce(nullif(s.created_at,'')::timestamptz, now()), nullif(s.created_by,'')::uuid,
			       coalesce(nullif(s.updated_at,'')::timestamptz, now()), nullif(s.updated_by,'')::uuid
			from mig2.stg_courses s
			where s.upload_id = $1` + scope("courses") + `
			  and (s.teacher_id = '' or exists (select 1 from users l where l.id = s.teacher_id::uuid))
			  and (s.created_by = '' or exists (select 1 from users l where l.id = s.created_by::uuid))
			  and (s.updated_by = '' or exists (select 1 from users l where l.id = s.updated_by::uuid))
			on conflict (id) do update set name = excluded.name, detail = excluded.detail, image_url = excluded.image_url,
			       teacher_id = excluded.teacher_id, starts_on = excluded.starts_on, ends_on = excluded.ends_on,
			       is_active = excluded.is_active, limit_participation_points = excluded.limit_participation_points,
			       updated_at = excluded.updated_at, created_by = excluded.created_by, updated_by = excluded.updated_by
			where ` + updateGuard("courses")},
		{entity: "course_campaigns", safe: true, sql: `
			insert into course_campaigns (course_id, campaign_id, purpose)
			select s.course_id::bigint, s.campaign_id::bigint, s.purpose
			from mig2.stg_course_campaigns s
			where s.upload_id = $1` + parents("courses", "course_id", "campaigns", "campaign_id") + `
			  and exists (select 1 from courses l where l.id = s.course_id::bigint)
			  and exists (select 1 from campaigns l where l.id = s.campaign_id::bigint)
			on conflict do nothing`},
		{entity: "enrollments", safe: true, sql: `
			insert into enrollments (course_id, student_id, enrolled_at, enrolled_by)
			select s.course_id::bigint, s.student_id::uuid,
			       coalesce(nullif(s.enrolled_at,'')::timestamptz, now()), nullif(s.enrolled_by,'')::uuid
			from mig2.stg_enrollments s
			where s.upload_id = $1` + parents("courses", "course_id", "students", "student_id") + `
			  and exists (select 1 from courses l where l.id = s.course_id::bigint)
			  and exists (select 1 from students l where l.id = s.student_id::uuid)
			  and (s.enrolled_by = '' or exists (select 1 from users l where l.id = s.enrolled_by::uuid))
			on conflict do nothing`},
		{entity: "rewards", safe: false, sql: `
			insert into rewards (id, name, description, image_url, points, starts_on, ends_on, is_active, ordering, created_at, updated_at)
			select s.id::bigint, s.name, nullif(s.description,''), nullif(s.image_url,''), s.points::int,
			       s.starts_on::date, s.ends_on::date, s.is_active::boolean, s.ordering::int,
			       coalesce(nullif(s.created_at,'')::timestamptz, now()),
			       coalesce(nullif(s.updated_at,'')::timestamptz, now())
			from mig2.stg_rewards s
			where s.upload_id = $1
			on conflict (id) do update set name = excluded.name, description = excluded.description,
			       image_url = excluded.image_url, points = excluded.points, starts_on = excluded.starts_on,
			       ends_on = excluded.ends_on, is_active = excluded.is_active, ordering = excluded.ordering,
			       updated_at = excluded.updated_at
			where ` + fmt.Sprintf(wm, "rewards")},
		{entity: "sessions", safe: true, sql: `
			insert into attendance_sessions (id, course_id, campaign_id, seq, name, starts_at, ends_at, status, closed_at, closed_by, created_at)
			select s.id::bigint, s.course_id::bigint, s.campaign_id::bigint, s.seq::smallint, s.name,
			       nullif(s.starts_at,'')::timestamptz, nullif(s.ends_at,'')::timestamptz, s.status,
			       nullif(s.closed_at,'')::timestamptz, nullif(s.closed_by,'')::uuid,
			       coalesce(nullif(s.created_at,'')::timestamptz, now())
			from mig2.stg_sessions s
			where s.upload_id = $1` + parents("courses", "course_id", "campaigns", "campaign_id") + `
			  and exists (select 1 from courses l where l.id = s.course_id::bigint)
			  and exists (select 1 from campaigns l where l.id = s.campaign_id::bigint)
			  and (s.closed_by = '' or exists (select 1 from users l where l.id = s.closed_by::uuid))
			  and not exists (select 1 from attendance_sessions l where l.course_id = s.course_id::bigint and l.seq = s.seq::smallint and l.id <> s.id::bigint)
			` + sessionConflict},
		{entity: "checkins", safe: true, sql: `
			insert into checkins (session_id, student_id, checked_in_at, source, qr_rotation, actor_id, note)
			select s.session_id::bigint, s.student_id::uuid,
			       coalesce(nullif(s.checked_in_at,'')::timestamptz, now()), s.source,
			       nullif(s.qr_rotation,'')::smallint, nullif(s.actor_id,'')::uuid, nullif(s.note,'')
			from mig2.stg_checkins s
			where s.upload_id = $1` + parents("sessions", "session_id", "students", "student_id") + `
			  and exists (select 1 from attendance_sessions l where l.id = s.session_id::bigint)
			  and exists (select 1 from students l where l.id = s.student_id::uuid)
			  and (s.actor_id = '' or exists (select 1 from users l where l.id = s.actor_id::uuid))
			on conflict (session_id, student_id) do nothing`},
		{entity: "redemptions", safe: false, group: "linked", conflictProbe: redemptionConflictProbeSQL, sql: `
			insert into redemptions (id, student_id, reward_id, points, status, reason, created_at, resolved_at, resolved_by)
			select s.id::bigint, s.student_id::uuid, s.reward_id::bigint, s.points::int, s.status,
			       nullif(s.reason,''), s.created_at::timestamptz, nullif(s.resolved_at,'')::timestamptz,
			       nullif(s.resolved_by,'')::uuid
			from mig2.stg_redemptions s
			where s.upload_id = $1
			  and exists (select 1 from students l where l.id = s.student_id::uuid)
			  and exists (select 1 from rewards l where l.id = s.reward_id::bigint)
			  and (s.resolved_by = '' or exists (select 1 from users l where l.id = s.resolved_by::uuid))
			on conflict (id) do update set student_id = excluded.student_id, reward_id = excluded.reward_id,
			       points = excluded.points, status = excluded.status, reason = excluded.reason,
			       resolved_at = excluded.resolved_at, resolved_by = excluded.resolved_by
			where redemptions.status = 'awaiting'`},
		{entity: "ledger", safe: false, group: "linked", sql: `
			insert into points_ledger (id, student_id, points, origin, campaign_id, course_id, session_id,
			       reward_id, redemption_id, description, campaign_limit, corrects_entry_id, actor_id, created_at)
			select s.id::bigint, s.student_id::uuid, s.points::int, s.origin,
			       nullif(s.campaign_id,'')::bigint, nullif(s.course_id,'')::bigint, nullif(s.session_id,'')::bigint,
			       nullif(s.reward_id,'')::bigint, nullif(s.redemption_id,'')::bigint, s.description,
			       nullif(s.campaign_limit,'')::int, nullif(s.corrects_entry_id,'')::bigint, nullif(s.actor_id,'')::uuid, s.created_at::timestamptz
			from mig2.stg_ledger s
			where s.upload_id = $1
			  and s.points::int <> 0
			  and exists (select 1 from students l where l.id = s.student_id::uuid)
			  and (s.campaign_id = '' or exists (select 1 from campaigns l where l.id = s.campaign_id::bigint))
			  and (s.course_id = '' or exists (select 1 from courses l where l.id = s.course_id::bigint))
			  and (s.session_id = '' or exists (select 1 from attendance_sessions l where l.id = s.session_id::bigint))
			  and (s.reward_id = '' or exists (select 1 from rewards l where l.id = s.reward_id::bigint))
			  and (s.redemption_id = '' or exists (select 1 from redemptions l where l.id = s.redemption_id::bigint))
			  and (s.actor_id = '' or exists (select 1 from users l where l.id = s.actor_id::uuid))
			  and (s.corrects_entry_id = '' or exists (select 1 from points_ledger x where x.id = s.corrects_entry_id::bigint))
			  and not (s.campaign_limit = '1' and s.origin = 'campaign' and s.corrects_entry_id = ''
			       and exists (select 1 from points_ledger l where l.origin = 'campaign' and l.campaign_limit = 1
			           and l.corrects_entry_id is null and l.student_id = s.student_id::uuid
			           and l.campaign_id = nullif(s.campaign_id,'')::bigint))
			  and not (` + ledgerTupleBlocker + `)
			on conflict (id) do nothing`,
			extra: ledgerExtras()},
	}
}

// probeConflicts runs a conflict probe ((key text, total bigint) rows)
// inside tx, capping the returned key list at 20 while reporting the
// full total from the window column.
func probeConflicts(ctx context.Context, tx Querier, sql string, uploadID uuid.UUID) ([]string, int64, error) {
	rows, err := tx.Query(ctx, sql, uploadID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	keys := []string{}
	var total int64
	for rows.Next() {
		var key string
		var n int64
		if err := rows.Scan(&key, &n); err != nil {
			return nil, 0, err
		}
		total = n
		if len(keys) < 20 {
			keys = append(keys, key)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return nil, 0, nil
	}
	return keys, total, nil
}

// ApplyBundle runs the apply program for one staged upload, one transaction
// per entity — except a linked group (S09: redemptions + ledger), whose
// statements share one transaction: a spend whose redemption cannot land
// (or whose pair fails reconciliation) rolls the whole group back, never
// leaving a redemption without its debit. A failure in one entity is
// reported and does not roll back earlier entities — the same
// partial-success contract as imports, but never inside a linked group.
// safeOnly restricts to the sync-apply entity set (doc 09 phase 6).
func (s *Store) ApplyBundle(ctx context.Context, uploadID uuid.UUID, watermark *time.Time, safeOnly bool) ([]ApplyEntityResult, error) {
	out := []ApplyEntityResult{}
	stmts := applyStmts(false)
	for i := 0; i < len(stmts); {
		st := stmts[i]
		if safeOnly && !st.safe {
			i++
			continue
		}
		// Collect this transaction's statements: a lone entity, or a
		// consecutive linked group sharing its group name.
		j := i + 1
		if st.group != "" {
			for j < len(stmts) && stmts[j].group == st.group && (!safeOnly || stmts[j].safe) {
				j++
			}
		}
		group := stmts[i:j]
		results := make([]ApplyEntityResult, len(group))
		for k, gst := range group {
			results[k] = ApplyEntityResult{Entity: gst.entity}
		}
		err := s.InTx(ctx, func(tx Querier) error {
			exec := func(sql string, args ...any) (pgconn.CommandTag, error) {
				// Statements without placeholders (the validation DO
				// block) must receive no arguments at all.
				if len(args) == 0 {
					if strings.Contains(sql, "$1") {
						args = append(args, uploadID)
					}
					if strings.Contains(sql, "$2") {
						args = append(args, watermark)
					}
				}
				return tx.Exec(ctx, sql, args...)
			}
			for k, gst := range group {
				tag, err := exec(gst.sql)
				if err != nil {
					return err
				}
				results[k].Applied = tag.RowsAffected()
				if gst.conflictProbe != "" {
					keys, total, probeErr := probeConflicts(ctx, tx, gst.conflictProbe, uploadID)
					if probeErr != nil {
						return probeErr
					}
					results[k].Conflicts = keys
					results[k].ConflictCount = total
				}
				for _, ex := range gst.extra {
					if _, err := exec(ex); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			for k := range results {
				results[k].Err = err.Error()
				results[k].Applied = 0
			}
		}
		out = append(out, results...)
		i = j
	} // Advance serials past any preserved ids the successful entities landed.
	// A failure here leaves serials behind preserved ids, so the next plain
	// insert can collide: fail the apply rather than succeed silently.
	if err := s.InTx(ctx, func(tx Querier) error {
		for _, t := range []string{"roles", "campaigns", "courses", "rewards", "attendance_sessions", "redemptions", "points_ledger"} {
			// COALESCE: max(id) is NULL on an empty table and setval would error.
			q := fmt.Sprintf("SELECT setval(pg_get_serial_sequence('%s','id'), COALESCE((SELECT max(id) FROM %s), 1))", t, t)
			if _, err := tx.Exec(ctx, q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return out, fmt.Errorf("reset sequences after apply: %w", err)
	}
	return out, nil
}

// Phone ciphertext is randomized on each import. The keyed hashes are stable.
const sourceFingerprint = "md5((to_jsonb(s)-array['upload_id','staged_at','phone_enc','parent_phone_enc'])::text)"

// ApplySyncTx uses the existing validated projections, with stricter ownership
// rules than an uploaded bundle. A local edit or deletion breaks ownership.
func ApplySyncTx(ctx context.Context, q Querier, upload uuid.UUID) ([]ApplyEntityResult, error) {
	var results []ApplyEntityResult
	for _, st := range applyStmts(true) {
		if !st.safe {
			continue
		}
		sql := st.sql
		table := st.entity
		switch table {
		case "sessions":
			table = "attendance_sessions"
		case "students", "courses", "campaigns":
			// An existing installation can adopt matching records without replacing any differing values.
			for _, d := range allDiffQueries {
				if d.entity != table {
					continue
				}
				_, err := q.Exec(ctx, `insert into sync_origin(entity,source_id,source_hash,local_hash)
 select '`+table+`',s.id,`+sourceFingerprint+`,md5(to_jsonb(t)::text)
 from mig2.stg_`+table+` s join `+table+` t on t.id::text=s.id where s.upload_id=$1
 and not (`+d.quar+`) and not (`+d.changedQ+`) on conflict do nothing`, upload)
				if err != nil {
					return nil, err
				}
			}
			sql = `with written as (` + sql + ` returning id,md5(to_jsonb(` + table + `)::text) as fingerprint)
 insert into sync_origin(entity,source_id,source_hash,local_hash)
 select '` + table + `',s.id,` + sourceFingerprint + `,w.fingerprint from written w join mig2.stg_` + table + ` s on s.id=w.id::text where s.upload_id=$1
 on conflict(entity,source_id) do update set source_hash=excluded.source_hash,local_hash=excluded.local_hash`
		}
		tag, err := q.Exec(ctx, sql, upload)
		if err != nil {
			return nil, fmt.Errorf("sync %s: %w", st.entity, err)
		}
		results = append(results, ApplyEntityResult{Entity: st.entity, Applied: tag.RowsAffected()})
		if tag.RowsAffected() > 0 && (table == "courses" || table == "campaigns" || table == "attendance_sessions") {
			if _, err = q.Exec(ctx, `select setval(pg_get_serial_sequence('`+table+`','id'),max(id)) from `+table+` having max(id)>coalesce(pg_sequence_last_value(pg_get_serial_sequence('`+table+`','id')::regclass),0)`); err != nil {
				return nil, err
			}
		}
	}
	return results, nil
}
