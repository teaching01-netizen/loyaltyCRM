package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// Audit reads and writes the intent log. It is not CDC: a row says a person did
// something, which is what a coordinator can be asked about months later.
type Audit struct{ db Querier }

func NewAudit(db Querier) *Audit { return &Audit{db: db} }

// Entry is one recorded act.
type Entry struct {
	ID        int64           `json:"entry_id"`
	ActorID   *uuid.UUID      `json:"actor_id,omitempty"`
	ActorName string          `json:"actor_name,omitempty"`
	Action    string          `json:"action"`
	Entity    string          `json:"entity"`
	WCode     string          `json:"wcode,omitempty"`
	EntityID  string          `json:"entity_id"`
	Before    json.RawMessage `json:"before,omitempty"`
	After     json.RawMessage `json:"after,omitempty"`
	At        time.Time       `json:"at"`
}

// Write appends one row. A nil actor is written as null, because an import is
// not a person.
func (r *Audit) Write(ctx context.Context, q Querier, actor *uuid.UUID, action, entity, entityID string, before, after any) error {
	// A student's own act has no staff actor, and a caller may hand us the
	// zero uuid for one: null it here, or the foreign key refuses the row
	// and rolls the act back with it.
	if actor != nil && *actor == uuid.Nil {
		actor = nil
	}
	var beforeJSON, afterJSON []byte
	var err error

	if before != nil {
		if beforeJSON, err = json.Marshal(before); err != nil {
			return err
		}
	}
	if after != nil {
		if afterJSON, err = json.Marshal(after); err != nil {
			return err
		}
	}

	_, err = q.Exec(ctx, `
		insert into audit_log (actor_id, action, entity, entity_id, before, after)
		values ($1, $2, $3, $4, $5, $6)`,
		actor, action, entity, entityID, beforeJSON, afterJSON)
	return err
}

// AuditSpec is one audit row to append. Actor may be nil (or the zero
// uuid, which WriteAudit normalises to nil) for acts no staff member did.
type AuditSpec struct {
	Actor    *uuid.UUID
	Action   string
	Entity   string
	EntityID string
	Before   any
	After    any
}

// WriteAudit appends one audit row through q. It is Write without a
// repository instance, for callers that run inside a transaction and own
// no repository of its own: Write touches only q, never the receiver's
// database.
func WriteAudit(ctx context.Context, q Querier, a AuditSpec) error {
	return (&Audit{}).Write(ctx, q, a.Actor, a.Action, a.Entity, a.EntityID, a.Before, a.After)
}

// Audited runs fn in one transaction and, when fn returns a non-nil
// AuditSpec, appends that audit row in the same transaction before
// commit: the act and its record commit together or not at all. A nil
// spec commits fn's work unaudited, preserving the paths that never
// audited. Any error from fn or from the audit write rolls back.
func (s *Store) Audited(ctx context.Context, fn func(q Querier) (*AuditSpec, error)) error {
	return s.InTx(ctx, func(q Querier) error {
		spec, err := fn(q)
		if err != nil {
			return err
		}
		if spec == nil {
			return nil
		}
		return WriteAudit(ctx, q, *spec)
	})
}

// ListFilter narrows the log. Every field is optional, so one screen can answer
// "what happened to this student" and "what did this person do".
type ListFilter struct {
	Page     *domain.Page
	Entity   string
	EntityID string
	ActorID  *uuid.UUID
	Action   string
	AfterID  *int64
	Limit    int
}

// List returns the log newest first.
func (r *Audit) List(ctx context.Context, f ListFilter) ([]Entry, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}

	rows, err := queryPage(ctx, r.db, f.Page, f.Limit, `
		select a.id, a.actor_id, coalesce(u.full_name, ''), a.action,
		       a.entity, a.entity_id, coalesce(st.wcode,''), a.before, a.after, a.at
		`, `from audit_log a
		left join users u on u.id = a.actor_id
  left join students st on st.id = case when a.entity_id ~* '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' then a.entity_id::uuid end
		where ($1 = '' or a.entity = $1)
		  and ($2 = '' or a.id::text = $2 or a.entity_id ilike '%' || $2 || '%' or st.wcode ilike '%' || $2 || '%' or u.full_name ilike '%' || $2 || '%')
		  and ($3::uuid is null or a.actor_id = $3)
		  and ($4 = '' or a.action = $4)
		  and ($5::bigint is null or a.id < $5)`, `order by a.id desc`,
		f.Entity, f.EntityID, f.ActorID, f.Action, f.AfterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Entry, 0, f.Limit)
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.ActorID, &e.ActorName, &e.Action,
			&e.Entity, &e.EntityID, &e.WCode, &e.Before, &e.After, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Actions is the filter's vocabulary: every action the services write.
func (r *Audit) Actions(ctx context.Context) ([]string, error) {
	rows, err := r.db.Query(ctx, `select distinct action from audit_log order by action`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
