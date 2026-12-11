package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// --- Rewards --------------------------------------------------------------

type rewardRow struct {
	RewardID int64  `json:"reward_id"`
	Name     string `json:"name"`
	// Description and Ordering ride along because the edit form sends
	// both back: a field the form cannot see is a field the update
	// resets to empty/zero.
	Description string             `json:"description"`
	Points      int32              `json:"points"`
	ImageURL    string             `json:"image_url"`
	StartsOn    string             `json:"starts_on"`
	EndsOn      string             `json:"ends_on"`
	IsActive    bool               `json:"is_active"`
	Ordering    int32              `json:"ordering"`
	Redeemed    int32              `json:"redeemed"`
	State       domain.RewardState `json:"state"`
}

type rewardListResponse struct {
	Rewards []rewardRow `json:"rewards"`
}

func toRewards(rows []service.RewardView) rewardListResponse {
	out := make([]rewardRow, 0, len(rows))
	for _, rw := range rows {
		out = append(out, rewardRow{
			RewardID:    rw.ID,
			Name:        rw.Name,
			Description: rw.Description,
			Points:      rw.Points,
			ImageURL:    rw.ImageURL,
			StartsOn:    rw.StartsOn.Format("2006-01-02"),
			EndsOn:      rw.EndsOn.Format("2006-01-02"),
			IsActive:    rw.IsActive,
			Ordering:    rw.Ordering,
			Redeemed:    rw.Redeemed,
			State:       rw.State,
		})
	}
	return rewardListResponse{Rewards: out}
}

type redemptionStudent struct {
	StudentID uuid.UUID `json:"student_id"`
	WCode     string    `json:"wcode"`
	FullName  string    `json:"full_name"`
}

type redemptionReward struct {
	RewardID int64  `json:"reward_id"`
	Name     string `json:"name"`
	ImageURL string `json:"image_url,omitempty"`
}

type redemptionRow struct {
	RedemptionID int64                   `json:"redemption_id"`
	At           time.Time               `json:"at"`
	Student      redemptionStudent       `json:"student"`
	Reward       redemptionReward        `json:"reward"`
	Points       int32                   `json:"points"`
	Status       domain.RedemptionStatus `json:"status"`
	AgeHours     int64                   `json:"age_hours"`
	Reason       string                  `json:"reason"`
}

type redemptionListResponse struct {
	Redemptions []redemptionRow `json:"redemptions"`
	NextCursor  *int64          `json:"next_cursor"`
}

func toRedemptions(rows []service.QueueRow) redemptionListResponse {
	out := make([]redemptionRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, redemptionRow{
			RedemptionID: row.ID,
			At:           row.CreatedAt,
			Student: redemptionStudent{
				StudentID: row.StudentID,
				WCode:     row.WCode,
				FullName:  row.FullName,
			},
			Reward:   redemptionReward{RewardID: row.RewardID, Name: row.RewardName},
			Points:   row.Points,
			Status:   row.Status,
			AgeHours: int64(row.AgeHours),
			Reason:   row.Reason,
		})
	}
	return redemptionListResponse{Redemptions: out, NextCursor: nextCursor(rows)}
}

// nextCursor is the id of the last row, which is what the next page starts
// after. A page that stops halfway is the only case that has one.
func nextCursor(rows []service.QueueRow) *int64 {
	if len(rows) == 0 {
		return nil
	}
	id := rows[len(rows)-1].ID
	return &id
}

// --- Bulk actions ---------------------------------------------------------

// deliverResponse names the field `delivered` rather than `done`, because the
// queue screen says "18 delivered, 2 failed" and the JSON should say the same.
// A bulk failure is one row that did not move, whichever bulk action it came
// from: a redemption, a student, an imported row. One shape, one key, one
// sentence under the row it belongs to.
type bulkFailure struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

func toBulkFailures(failed []service.BulkFailure) []bulkFailure {
	out := make([]bulkFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, bulkFailure{ID: f.ID, Code: f.Code, Detail: f.Detail})
	}
	return out
}

type deliverResponse struct {
	Delivered []string      `json:"delivered"`
	Failed    []bulkFailure `json:"failed"`
}

type campaignAwardResponse struct {
	Awarded []string      `json:"awarded"`
	Failed  []bulkFailure `json:"failed"`
}

// --- Created rows ---------------------------------------------------------

type createdCourse struct {
	CourseID int64 `json:"course_id"`
}

type createdCampaign struct {
	CampaignID int64 `json:"campaign_id"`
}

type createdStudent struct {
	StudentID uuid.UUID `json:"student_id"`
}

type createdReward struct {
	RewardID int64 `json:"reward_id"`
}

type createdStaff struct {
	UserID uuid.UUID `json:"user_id"`
}

type enrolledResponse struct {
	Added         int           `json:"added"`
	Awarded       int           `json:"awarded"`
	AwardFailures []bulkFailure `json:"award_failures"`
}
