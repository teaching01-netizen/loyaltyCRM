package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// Global points surfaces: the movement screen, its CSV, the balances list,
// the adjustment preset catalogue, and the redemption queue export. The
// per-student ledger stays where it was; these answer the cross-student
// questions ("who received campaign X last month?").

func (s *Server) parseMovementFilter(r *http.Request) (service.MovementFilter, error) {
	q := r.URL.Query()
	f := service.MovementFilter{StudentQuery: q.Get("q")}
	var err error
	if f.CampaignID, err = queryInt(r, "campaign_id"); err != nil {
		return f, err
	}
	if f.CourseID, err = queryInt(r, "course_id"); err != nil {
		return f, err
	}
	if f.AfterID, err = queryInt(r, "after"); err != nil {
		return f, err
	}
	if raw := q.Get("from"); raw != "" {
		t, perr := time.ParseInLocation("2006-01-02", raw, s.Config.BangkokLocation)
		if perr != nil {
			return f, errs.FieldValidation("from", "That date is not valid.")
		}
		f.From = &t
	}
	if raw := q.Get("to"); raw != "" {
		t, perr := time.ParseInLocation("2006-01-02", raw, s.Config.BangkokLocation)
		if perr != nil {
			return f, errs.FieldValidation("to", "That date is not valid.")
		}
		end := t.AddDate(0, 0, 1) // the named day is included
		f.To = &end
	}
	if raw := q.Get("adjusted"); raw != "" {
		v, perr := strconv.ParseBool(raw)
		if perr != nil {
			return f, errs.FieldValidation("adjusted", "Adjusted must be true or false.")
		}
		f.Adjusted = &v
	}
	if raw := q.Get("limit"); raw != "" {
		n, perr := strconv.Atoi(raw)
		if perr != nil {
			return f, errs.FieldValidation("limit", "That limit is not a number.")
		}
		f.Limit = n
	}
	return f, nil
}

func (s *Server) handleMovement(w http.ResponseWriter, r *http.Request) {
	f, err := s.parseMovementFilter(r)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	rows, err := s.Points.Movement(r.Context(), f)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toMovement(rows))
}

func (s *Server) handleMovementCSV(w http.ResponseWriter, r *http.Request) {
	f, err := s.parseMovementFilter(r)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	f.Limit = 500
	rows, err := s.Points.Movement(r.Context(), f)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	out := make([][]string, 0, len(rows))
	for _, row := range rows {
		adjusted := "No"
		if row.Adjusted {
			adjusted = "Yes"
		}
		out = append(out, []string{
			row.CreatedAt.In(s.Config.BangkokLocation).Format("2006-01-02 15:04"),
			row.WCode, row.FullName, row.CampaignName, row.CourseName,
			row.Description, strconv.Itoa(int(row.Points)), string(row.Origin), adjusted,
		})
	}
	writeCSV(w, "points-movement.csv",
		[]string{"Date", "Student ID", "Fullname", "Campaign", "Course", "Description", "Points", "Origin", "Adjusted"}, out)
}

func (s *Server) handleBalances(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = n
	}
	rows, err := s.Points.Balances(r.Context(), r.URL.Query().Get("q"), limit)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	out := make([]studentResponse, 0, len(rows))
	for _, st := range rows {
		out = append(out, toStudent(st))
	}
	writeJSON(w, http.StatusOK, studentListResponse{Students: out})
}

type presetRequest struct {
	Reason string `json:"reason"`
	Points int32  `json:"points"`
}

func (s *Server) handlePresets(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Points.Presets(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPresets(rows))
}

func (s *Server) handleCreatePreset(w http.ResponseWriter, r *http.Request) {
	var in presetRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	row, err := s.Points.CreatePreset(r.Context(), in.Reason, in.Points, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toPresets([]service.PresetView{row}).Presets[0])
}

func (s *Server) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "presetID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	if err := s.Points.DeletePreset(r.Context(), id, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRedemptionsCSV(w http.ResponseWriter, r *http.Request) {
	rewardID, err := queryInt(r, "reward_id")
	if err != nil {
		writeProblem(w, r, err)
		return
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
	rows, err := s.Rewards.ExportQueue(r.Context(), service.QueueFilter{
		Status:   r.URL.Query().Get("status"),
		RewardID: rewardID,
		Query:    r.URL.Query().Get("q"),
		From:     from,
		To:       to,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	out := make([][]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, []string{
			strconv.FormatInt(row.ID, 10),
			row.CreatedAt.In(s.Config.BangkokLocation).Format("2006-01-02 15:04:05"),
			row.WCode, row.FullName, row.RewardName,
			strconv.Itoa(int(row.Points)), string(row.Status), row.Reason,
		})
	}
	writeCSV(w, "redemptions.csv",
		[]string{"Redemption ID", "Redeemed Date/Time", "Student ID", "Full Name", "Reward Name", "Points", "Status", "Reason"}, out)
}
