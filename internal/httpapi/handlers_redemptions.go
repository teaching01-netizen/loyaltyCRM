package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// ---------------------------------------------------------------------------
// Rewards
// ---------------------------------------------------------------------------

func (s *Server) handleRewards(w http.ResponseWriter, r *http.Request) {
	page, ok := requestedPage(w, r)
	if !ok {
		return
	}

	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = parsed
	}

	rewards, err := s.Rewards.List(r.Context(), r.URL.Query().Get("q"), limit, page)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	response := toRewards(rewards)
	response.Total = pageTotal(page)
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleRedemptions(w http.ResponseWriter, r *http.Request) {
	page, ok := requestedPage(w, r)
	if !ok {
		return
	}

	rewardID, err := queryInt(r, "reward_id")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	afterID, err := queryInt(r, "after")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = parsed
	}

	var from, to *time.Time
	if raw := r.URL.Query().Get("from"); raw != "" {
		t, perr := time.ParseInLocation("2006-01-02", raw, s.Config.BangkokLocation)
		if perr != nil {
			writeProblem(w, r, errs.FieldValidation("from", "That date is not valid."))
			return
		}
		from = &t
	}
	if raw := r.URL.Query().Get("to"); raw != "" {
		t, perr := time.ParseInLocation("2006-01-02", raw, s.Config.BangkokLocation)
		if perr != nil {
			writeProblem(w, r, errs.FieldValidation("to", "That date is not valid."))
			return
		}
		end := t.AddDate(0, 0, 1) // the named day is included
		to = &end
	}

	rows, err := s.Rewards.Queue(r.Context(), service.QueueFilter{
		Page:     page,
		Status:   r.URL.Query().Get("status"),
		RewardID: rewardID,
		Query:    r.URL.Query().Get("q"),
		From:     from,
		To:       to,
		AfterID:  afterID,
		Limit:    limit,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	response := toRedemptions(rows)
	response.Total = pageTotal(page)
	writeJSON(w, http.StatusOK, response)
}

type deliverRequest struct {
	RedemptionIDs []int64 `json:"redemption_ids"`
	// OperationID is required (S13): one deliberate batch, retry-safe.
	OperationID string `json:"operation_id"`
}

func (s *Server) handleDeliver(w http.ResponseWriter, r *http.Request) {
	var in deliverRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	operationID, oerr := uuid.Parse(in.OperationID)
	if oerr != nil || operationID == uuid.Nil {
		writeProblem(w, r, errs.FieldValidation("operation_id", "This delivery needs an operation id so a retry cannot hand over twice. Refresh the page and try again."))
		return
	}
	user, _ := UserFrom(r.Context())
	outcome, err := s.Rewards.Deliver(r.Context(), in.RedemptionIDs, user, operationID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, deliverResponse{Delivered: outcome.Done, Failed: outcome.Failed})
}

type rejectRequest struct {
	Reason string `json:"reason"`
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "redemptionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in rejectRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.Rewards.Reject(r.Context(), id, in.Reason, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
