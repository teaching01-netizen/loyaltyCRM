package legacy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

const fullAction = "migration.full_apply"

// Only import business data. Never copy login sessions, credentials, audit
// records, schedules or the target's bootstrap configuration.
var fullTables = []struct{ name, columns, keys string }{
	{"roles", "id,name,permissions,created_at,updated_at", "name"},
	{"users", "id,email,full_name,role_id,created_at,created_by,updated_at,updated_by", "id"},
	{"media_assets", "id,data,content_type,filename,byte_size,uploaded_by,created_at", "id"},
	{"students", "id,wcode,first_name_en,last_name_en,nickname,school,avatar_url,is_active,terminated_at,expires_at,created_at,updated_at,phone_hash,parent_phone_hash,phone_enc,parent_phone_enc", "id"},
	{"campaigns", "id,code,name,kind,points,limit_per_student,is_active,created_at,updated_at", "id"},
	{"courses", "id,name,detail,image_url,teacher_id,starts_on,ends_on,is_active,limit_participation_points,created_at,created_by,updated_at,updated_by", "id"},
	{"course_campaigns", "course_id,campaign_id,purpose", "course_id,campaign_id,purpose"},
	{"enrollments", "course_id,student_id,enrolled_at,enrolled_by", "course_id,student_id"},
	{"rewards", "id,name,description,image_url,points,starts_on,ends_on,is_active,ordering,created_at,updated_at", "id"},
	{"attendance_sessions", "id,course_id,campaign_id,seq,name,starts_at,ends_at,status,closed_at,closed_by,created_at", "id"},
	{"checkins", "session_id,student_id,checked_in_at,source,qr_rotation,actor_id,note", "session_id,student_id"},
	{"redemptions", "id,student_id,reward_id,points,status,reason,created_at,resolved_at,resolved_by", "id"},
	{"points_ledger", "student_id,points,origin,campaign_id,course_id,session_id,reward_id,description,corrects_entry_id,actor_id,created_at,campaign_limit,redemption_id", ""},
	{"point_balances", "student_id,balance", "student_id"},
}

// Stream a repeatable snapshot into connection-private tables before taking
// live write locks. All identifiers come from the static list above.
func copySnapshot(ctx context.Context, src, dst pgx.Tx) error {
	for _, t := range fullTables {
		cols := t.columns
		if t.name == "users" {
			cols = strings.Replace(cols, "email", "email::text as email", 1)
		}
		if _, err := dst.Exec(ctx, "create temp table incoming_"+t.name+" on commit drop as select "+cols+" from public."+t.name+" with no data"); err != nil {
			return err
		}
		rows, err := src.Query(ctx, "select "+cols+" from public."+t.name)
		if err != nil {
			return err
		}
		_, err = dst.CopyFrom(ctx, pgx.Identifier{"incoming_" + t.name}, strings.Split(t.columns, ","), rows)
		rows.Close()
		if err != nil {
			return fmt.Errorf("stage %s: %w", t.name, err)
		}
		if rows.Err() != nil {
			return rows.Err()
		}
	}
	return nil
}

func (m *Legacy) FullMerge(ctx context.Context, id int64, actor uuid.UUID, confirmation string, matches []string) (service.FullMerge, error) {
	out := service.FullMerge{Job: id, Counts: map[string]int64{}}
	key := fmt.Sprint(id)
	var manifest string
	var receipt []byte
	err := m.db.QueryRow(ctx, `select coalesce(j.manifest_hash,a.after->>'manifest_hash',''),
 (select after from audit_log where action=$3 and entity='migration' and entity_id=$2 limit 1)
 from sync_jobs j left join audit_log a on a.action=$4 and a.entity='migration' and a.entity_id=$2
 where j.id=$1 and j.kind='fullsync' and j.status='completed'`, id, key, fullAction, service.ActMigrationFullSync).Scan(&manifest, &receipt)
	if err == pgx.ErrNoRows {
		return out, errs.Conflict("Select a completed full rebuild.")
	}
	if err != nil {
		return out, err
	}
	if len(receipt) > 0 {
		err = json.Unmarshal(receipt, &out)
		return out, err
	}
	if !m.FullSyncConfigured() || len(manifest) != 64 {
		return out, errs.Conflict("The original rebuild cannot be verified. Create a fresh rebuild.")
	}
	pool, name, err := openTargetPool(ctx, m.cfg.FullSyncTargetDatabaseURL)
	if err != nil {
		return out, errs.ServiceUnavailable("Cannot reach the rebuild database.")
	}
	defer pool.Close()
	src, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer src.Rollback(ctx)
	var actual string
	if err = src.QueryRow(ctx, "select last_manifest_hash from sync_state where id=1").Scan(&actual); err != nil || actual != manifest {
		return out, errs.Conflict("The configured rebuild does not match this job.")
	}
	err = m.db.InTx(ctx, func(q store.Querier) error {
		tx := q.(pgx.Tx)
		var live string
		if err := q.QueryRow(ctx, "select current_database()").Scan(&live); err != nil {
			return err
		}
		if live == name {
			return errs.Conflict("The rebuild must be separate from production.")
		}
		if err := copySnapshot(ctx, src, tx); err != nil {
			return err
		}
		snapshot := sha256.New()
		fmt.Fprintln(snapshot, manifest)
		for _, t := range fullTables {
			digest, err := tableFingerprint(ctx, q, t.name)
			if err != nil {
				return err
			}
			fmt.Fprintln(snapshot, t.name, digest)
		}
		if confirmation != "" {
			if _, err := q.Exec(ctx, "lock table sync_schedule,sync_jobs in share row exclusive mode"); err != nil {
				return err
			}
			if _, err := q.Exec(ctx, "lock table roles,users,media_assets,students,campaigns,courses,course_campaigns,enrollments,rewards,attendance_sessions,checkins,redemptions,points_ledger,point_balances in share row exclusive mode"); err != nil {
				return err
			}
		}
		if !authorized(ctx, q, actor) {
			return errs.Conflict("An active administrator is required.")
		}
		var blocked bool
		if err := q.QueryRow(ctx, `select exists(select 1 from sync_jobs where status='running' or (kind='fullsync' and status='completed' and id>$1))
 or exists(select 1 from audit_log where action=$2 and entity='migration' and entity_id=$3)`, id, fullAction, key).Scan(&blocked); err != nil {
			return err
		}
		if blocked {
			return errs.Conflict("Wait for active jobs to finish and review the latest rebuild.")
		}
		if err := planFull(ctx, q, &out, fmt.Sprintf("%x", snapshot.Sum(nil))); err != nil {
			return err
		}
		if confirmation == "" {
			return nil
		}
		if confirmation != out.Digest {
			return errs.Conflict("The data changed. Review the rebuild again.")
		}
		if len(matches) != len(out.Courses) {
			return errs.Conflict("Confirm every course match before importing.")
		}
		for i, c := range out.Courses {
			if matches[i] != c.ID {
				return errs.Conflict("The confirmed courses differ from the review. Review again.")
			}
		}
		if err := writeFull(ctx, q, out); err != nil {
			return err
		}
		out.Applied = true
		if _, err := q.Exec(ctx, `update sync_jobs set applied_at=now(),applied_by=$2,apply_result=coalesce(apply_result,'{"entities":[],"failures":[]}'::jsonb) where id=$1`, id, actor); err != nil {
			return err
		}
		return noteAudit(ctx, q, &actor, fullAction, "migration", key, nil, out)
	})
	return out, err
}

// Existing accounts and local edits win. Ambiguous identifiers must be
// resolved explicitly before any dependent rows can be imported.
var fullChecks = []struct{ sql, message string }{
	{"select 1 from incoming_users s join users l on s.id=l.id or lower(s.email)=lower(l.email) where s.id<>l.id or lower(s.email)<>lower(l.email)", "A staff email and account ID disagree."},
	{"select 1 from incoming_students s join students l on s.id=l.id or s.wcode=l.wcode where s.id<>l.id or s.wcode<>l.wcode", "A student code and ID disagree."},
	{"select 1 from incoming_campaigns s join campaigns l on s.id=l.id or s.code=l.code where s.id<>l.id or s.code is distinct from l.code or s.name<>l.name", "Conflicting campaign IDs or codes."},
	{"select 1 from incoming_rewards s join rewards l using(id) where s.name<>l.name or s.points<>l.points", "Conflicting reward IDs or costs."},
	{"select 1 from incoming_media_assets s join media_assets l using(id) where s.data<>l.data", "Conflicting media IDs."},
	{"select 1 from incoming_attendance_sessions s join attendance_sessions l on s.id=l.id or (s.course_id=l.course_id and s.seq=l.seq) where (s.id,s.course_id,s.seq,s.campaign_id) is distinct from (l.id,l.course_id,l.seq,l.campaign_id)", "Conflicting class sessions."},
	{"select 1 from incoming_redemptions s join redemptions l using(id) where (s.student_id,s.reward_id,s.points,s.status,s.created_at) is distinct from (l.student_id,l.reward_id,l.points,l.status,l.created_at)", "Conflicting redemption records."},
	{"select 1 from incoming_points_ledger where corrects_entry_id is not null", "Ledger corrections require manual reconciliation."},
	{"select 1 from incoming_points_ledger l join incoming_redemptions r on r.id=l.redemption_id where l.student_id<>r.student_id or l.reward_id is distinct from r.reward_id", "A redemption and its ledger entry disagree."},
	{"select 1 from incoming_students s left join incoming_point_balances b on b.student_id=s.id left join (select student_id,sum(points) total from incoming_points_ledger group by student_id) p on p.student_id=s.id where b.balance is null or b.balance<0 or b.balance<>coalesce(p.total,0)", "Rebuilt balances do not match the per-student ledger."},
	{"select 1 from incoming_students s join point_balances b on b.student_id=s.id left join (select student_id,sum(points) total from points_ledger group by student_id) p on p.student_id=s.id where b.balance<>coalesce(p.total,0)", "Live balances require reconciliation."},
}

// Hash binary media directly. JSON-encoding entire images would double
// their size and hold production locks during unnecessary conversions.
func tableFingerprint(ctx context.Context, q store.Querier, name string) (string, error) {
	expr := "to_jsonb(s)::text"
	if name == "media_assets" {
		expr = "row(s.id,s.content_type,s.filename,s.byte_size,s.uploaded_by,s.created_at,encode(digest(s.data,'sha256'),'hex'))::text"
	}
	var digest string
	err := q.QueryRow(ctx, `select coalesce(string_agg(d,'' order by d),'') from
 (select encode(digest(`+expr+`,'sha256'),'hex') d from incoming_`+name+` s) hashes`).Scan(&digest)
	return digest, err
}

func planFull(ctx context.Context, q store.Querier, out *service.FullMerge, manifest string) error {
	h := sha256.New()
	fmt.Fprintln(h, out.Job, manifest)
	// Never infer a rename from a shared ID. Bind the exact course pairs
	// displayed to the operator to this approval, including the live side.
	rows, err := q.Query(ctx, `select s.id::text,l.name,s.name,
 l.starts_on::text||' – '||l.ends_on::text,s.starts_on::text||' – '||s.ends_on::text
 from incoming_courses s join courses l using(id) where s.name<>l.name order by s.id`)
	if err != nil {
		return err
	}
	out.Courses, err = pgx.CollectRows(rows, pgx.RowToStructByPos[service.CourseMatch])
	if err != nil {
		return err
	}
	if err = json.NewEncoder(h).Encode(out.Courses); err != nil {
		return err
	}
	for _, check := range fullChecks {
		var bad bool
		if err := q.QueryRow(ctx, "select exists("+check.sql+")").Scan(&bad); err != nil {
			return err
		}
		if bad {
			return errs.Conflict(check.message + " No changes applied.")
		}
	}
	// Ledger IDs are generated independently. Only skip an existing history
	// if the complete multiset of movements matches, including multiplicity.
	if _, err := q.Exec(ctx, `create temp table overlapping on commit drop as
 select distinct s.student_id from incoming_points_ledger s where exists(select 1 from points_ledger l where l.student_id=s.student_id)`); err != nil {
		return err
	}
	var mismatch bool
	if err := q.QueryRow(ctx, `with old as (select to_jsonb(l)-'id' v from points_ledger l join overlapping using(student_id)),
 incoming as (select to_jsonb(s) v from incoming_points_ledger s join overlapping using(student_id))
 select exists((select v from old except all select v from incoming) union all (select v from incoming except all select v from old))`).Scan(&mismatch); err != nil {
		return err
	}
	if mismatch {
		return errs.Conflict("A student has overlapping points histories that differ. Reconcile them before applying to avoid double credit.")
	}
	// Match staff roles by name, retaining the live permission set.
	if _, err := q.Exec(ctx, `create temp table staff_roles on commit drop as select u.id,r.name from incoming_users u join incoming_roles r on r.id=u.role_id`); err != nil {
		return err
	}
	for _, t := range fullTables {
		name := t.name
		sql := "delete from incoming_" + name + " s using " + name + " l where "
		var parts []string
		for _, k := range strings.Split(t.keys, ",") {
			parts = append(parts, "s."+k+"=l."+k)
		}
		sql += strings.Join(parts, " and ")
		switch name {
		case "points_ledger":
			sql = "delete from incoming_points_ledger where student_id in (select student_id from overlapping)"
		case "point_balances":
			sql = "delete from incoming_point_balances where student_id not in (select student_id from incoming_points_ledger)"
		}
		if _, err := q.Exec(ctx, sql); err != nil {
			return err
		}
		var n int64
		if err := q.QueryRow(ctx, "select count(*) from incoming_"+name).Scan(&n); err != nil {
			return err
		}
		// Bind the review to which records will be inserted as well as their count.
		pending, err := tableFingerprint(ctx, q, name)
		if err != nil {
			return err
		}
		fmt.Fprintln(h, pending)
		out.Counts[name] = n
		fmt.Fprintln(h, name, n)
	}
	out.Digest = fmt.Sprintf("%x", h.Sum(nil))
	return nil
}

func writeFull(ctx context.Context, q store.Querier, out service.FullMerge) error {
	for _, t := range fullTables {
		if out.Counts[t.name] == 0 {
			continue
		}
		sql := "insert into " + t.name + " (" + t.columns + ") select " + t.columns + " from incoming_" + t.name
		switch t.name {
		case "roles":
			sql = "insert into roles(name,permissions,created_at,updated_at) select name,permissions,created_at,updated_at from incoming_roles"
		case "users":
			sql = `insert into users(id,email,full_name,role_id,password_hash,is_active,must_change_password,created_at,created_by,updated_at,updated_by)
 select u.id,u.email,u.full_name,r.id,'!',false,true,u.created_at,u.created_by,u.updated_at,u.updated_by from incoming_users u join staff_roles sr on sr.id=u.id join roles r on r.name=sr.name`
		case "point_balances":
			sql = `update point_balances b set balance=s.balance,updated_at=now() from incoming_point_balances s where s.student_id=b.student_id and b.balance=0`
		}
		tag, err := q.Exec(ctx, sql)
		if err != nil {
			return errs.Conflict("Could not import " + t.name + ". Check identifiers and dependencies. The transaction was rolled back.").Wrap(err)
		}
		if tag.RowsAffected() != out.Counts[t.name] {
			return errs.Conflict("Record counts changed. Review again.")
		}
		switch t.name {
		case "courses", "campaigns", "rewards", "attendance_sessions", "redemptions":
			if _, err = q.Exec(ctx, `select setval(pg_get_serial_sequence('`+t.name+`','id'),max(id)) from `+t.name+` having max(id)>coalesce(pg_sequence_last_value(pg_get_serial_sequence('`+t.name+`','id')::regclass),0)`); err != nil {
				return err
			}
		}
	}
	return nil
}
