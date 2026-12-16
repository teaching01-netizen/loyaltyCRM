package httpapi

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// --- Audit ----------------------------------------------------------------

type auditRow struct {
	WCode     string     `json:"wcode,omitempty"`
	EntryID   int64      `json:"entry_id"`
	ActorID   *uuid.UUID `json:"actor_id"`
	ActorName string     `json:"actor_name"`
	Action    string     `json:"action"`
	Entity    string     `json:"entity"`
	EntityID  string     `json:"entity_id"`
	Before    any        `json:"before"`
	After     any        `json:"after"`
	At        time.Time  `json:"at"`
}

type auditListResponse struct {
	Total      *int       `json:"total,omitempty"`
	Entries    []auditRow `json:"entries"`
	NextCursor *int64     `json:"next_cursor"`
}

func toAudit(entries []service.AuditEntryView) auditListResponse {
	out := make([]auditRow, 0, len(entries))
	for _, e := range entries {
		out = append(out, auditRow{
			EntryID:   e.ID,
			ActorID:   e.ActorID,
			ActorName: e.ActorName,
			Action:    e.Action,
			Entity:    e.Entity,
			EntityID:  e.EntityID, WCode: e.WCode,
			Before: jsonOrNil(e.Before),
			After:  jsonOrNil(e.After),
			At:     e.At,
		})
	}
	if len(out) == 0 {
		return auditListResponse{Entries: out}
	}
	last := out[len(out)-1].EntryID
	return auditListResponse{Entries: out, NextCursor: &last}
}

type auditActionsResponse struct {
	Actions []string `json:"actions"`
}

// jsonOrNil keeps a stored payload as JSON rather than as a base64 string,
// which is what encoding/json does with a []byte that is not wrapped.
func jsonOrNil(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

// --- Roles and staff ------------------------------------------------------

type roleListResponse struct {
	Roles          []domain.Role       `json:"roles"`
	AllPermissions []domain.Permission `json:"all_permissions"`
}

type staffListResponse struct {
	Staff []service.StaffView `json:"staff"`
	Roles []domain.Role       `json:"roles"`
}

// --- Sessions -------------------------------------------------------------

type sessionRow struct {
	SessionID   string    `json:"session_id"`
	IP          string    `json:"ip"`
	UserAgent   string    `json:"user_agent"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	ThisSession bool      `json:"this_session"`
}

type mySessionsResponse struct {
	Sessions []sessionRow `json:"sessions"`
}

func toSessions(rows []service.SessionView, current string) mySessionsResponse {
	out := make([]sessionRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, sessionRow{
			SessionID:   row.ID,
			IP:          row.IP,
			UserAgent:   row.UserAgent,
			CreatedAt:   row.CreatedAt,
			LastSeenAt:  row.LastSeenAt,
			ExpiresAt:   row.ExpiresAt,
			ThisSession: row.ID == current,
		})
	}
	return mySessionsResponse{Sessions: out}
}
