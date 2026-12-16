package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// --- Points ---------------------------------------------------------------

type awardResponse struct {
	StudentID uuid.UUID `json:"student_id"`
	Points    int32     `json:"points"`
	Balance   int32     `json:"balance"`
}

type balanceResponse struct {
	Balance int32 `json:"balance"`
}

type ledgerRow struct {
	BalanceAfter    *int64              `json:"balance_after,omitempty"`
	EntryID         int64               `json:"entry_id"`
	StudentID       uuid.UUID           `json:"student_id"`
	Points          int32               `json:"points"`
	Origin          domain.LedgerOrigin `json:"origin"`
	CampaignID      *int64              `json:"campaign_id,omitempty"`
	CampaignName    string              `json:"campaign_name,omitempty"`
	CourseID        *int64              `json:"course_id,omitempty"`
	CourseName      string              `json:"course_name,omitempty"`
	SessionID       *int64              `json:"session_id,omitempty"`
	RewardID        *int64              `json:"reward_id,omitempty"`
	RedemptionID    *int64              `json:"redemption_id,omitempty"`
	RewardName      string              `json:"reward_name,omitempty"`
	Description     string              `json:"description"`
	CorrectsMonth   string              `json:"corrects_month,omitempty"`
	CorrectsEntryID *int64              `json:"corrects_entry_id,omitempty"`
	ActorID         *uuid.UUID          `json:"actor_id,omitempty"`
	ActorName       string              `json:"actor_name,omitempty"`
	At              time.Time           `json:"at"`
}

// toLedgerRows is the ledger's wire shape: the domain carries the movement
// and this names it, so a rename on the wire cannot change the domain.
func toLedgerRows(entries []domain.LedgerEntry) []ledgerRow {
	out := make([]ledgerRow, 0, len(entries))
	for _, e := range entries {
		out = append(out, ledgerRow{
			EntryID:         e.ID,
			StudentID:       e.StudentID,
			Points:          e.Points,
			Origin:          e.Origin,
			CampaignID:      e.CampaignID,
			CampaignName:    e.CampaignName,
			CourseID:        e.CourseID,
			CourseName:      e.CourseName,
			SessionID:       e.SessionID,
			RewardID:        e.RewardID,
			RedemptionID:    e.RedemptionID,
			RewardName:      e.RewardName,
			Description:     e.Description,
			CorrectsEntryID: e.CorrectsEntryID, CorrectsMonth: e.CorrectsMonth,
			ActorID:   e.ActorID,
			ActorName: e.ActorName,
			At:        e.CreatedAt,
		})
	}
	return out
}

type ledgerResponse struct {
	StudentID uuid.UUID   `json:"student_id"`
	WCode     string      `json:"wcode"`
	FullName  string      `json:"full_name"`
	Balance   int32       `json:"balance"`
	Month     string      `json:"month"`
	Months    []string    `json:"months"`
	Entries   []ledgerRow `json:"entries"`
	Total     int32       `json:"total"`
}

func toLedger(l service.LedgerView) ledgerResponse {
	rows := toLedgerRows(l.Entries)
	for i := range rows {
		rows[i].BalanceAfter = l.Entries[i].BalanceAfter
	}
	return ledgerResponse{
		StudentID: l.Student.ID,
		WCode:     l.Student.WCode,
		FullName:  l.Student.DisplayName(),
		Balance:   l.Student.Balance,
		Month:     l.Month,
		Months:    l.Months,
		Entries:   rows,
		Total:     l.Total,
	}
}

// --- Global movement, balances, presets -------------------------------------

type movementRow struct {
	EntryID      int64     `json:"entry_id"`
	StudentID    uuid.UUID `json:"student_id"`
	WCode        string    `json:"wcode"`
	FullName     string    `json:"full_name"`
	Points       int32     `json:"points"`
	Origin       string    `json:"origin"`
	CampaignID   *int64    `json:"campaign_id"`
	CampaignName string    `json:"campaign_name"`
	CourseID     *int64    `json:"course_id"`
	CourseName   string    `json:"course_name"`
	Description  string    `json:"description"`
	Adjusted     bool      `json:"adjusted"`
	ActorName    string    `json:"actor_name"`
	CreatedAt    time.Time `json:"created_at"`
}

type movementListResponse struct {
	Total      *int          `json:"total,omitempty"`
	Entries    []movementRow `json:"entries"`
	NextCursor *int64        `json:"next_cursor"`
}

func toMovement(rows []service.MovementView) movementListResponse {
	out := make([]movementRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, movementRow{
			EntryID:      r.ID,
			StudentID:    r.StudentID,
			WCode:        r.WCode,
			FullName:     r.FullName,
			Points:       r.Points,
			Origin:       string(r.Origin),
			CampaignID:   r.CampaignID,
			CampaignName: r.CampaignName,
			CourseID:     r.CourseID,
			CourseName:   r.CourseName,
			Description:  r.Description,
			Adjusted:     r.Adjusted,
			ActorName:    r.ActorName,
			CreatedAt:    r.CreatedAt,
		})
	}
	var next *int64
	if len(rows) > 0 {
		last := rows[len(rows)-1].ID
		next = &last
	}
	return movementListResponse{Entries: out, NextCursor: next}
}

type presetRow struct {
	PresetID  int64  `json:"preset_id"`
	Reason    string `json:"reason"`
	Points    int32  `json:"points"`
	IsActive  bool   `json:"is_active"`
	CreatedAt string `json:"created_at"`
}

type presetListResponse struct {
	Presets []presetRow `json:"presets"`
}

func toPresets(rows []service.PresetView) presetListResponse {
	out := make([]presetRow, 0, len(rows))
	for _, p := range rows {
		out = append(out, presetRow{
			PresetID:  p.ID,
			Reason:    p.Reason,
			Points:    p.Points,
			IsActive:  p.IsActive,
			CreatedAt: p.CreatedAt.Format("2006-01-02"),
		})
	}
	return presetListResponse{Presets: out}
}
