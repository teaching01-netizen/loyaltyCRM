package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/xlsx"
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
	page, ok := requestedPage(w, r)
	if !ok {
		return
	}

	f, err := s.parseMovementFilter(r)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	f.Page = page
	rows, err := s.Points.Movement(r.Context(), f)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	response := toMovement(rows)
	response.Total = pageTotal(page)
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleMovementCSV(w http.ResponseWriter, r *http.Request) {
	f, err := s.parseMovementFilter(r)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	// S17: fetch one past the 500-row export ceiling BEFORE writing any
	// CSV, so an oversized export fails whole with guidance instead of
	// silently shipping a truncated file that looks complete.
	f.Limit = 501
	rows, err := s.Points.Movement(r.Context(), f)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if len(rows) > 500 {
		writeProblem(w, r, errs.FieldValidation("export", "Too many rows to export at once (over 500). Narrow the filters or the date range and export again."))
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
	page, ok := requestedPage(w, r)
	if !ok {
		return
	}

	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = n
	}
	rows, err := s.Points.Balances(r.Context(), r.URL.Query().Get("q"), limit, page)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	// SEC-001: balances is PermPoint, but the phones are PermStudent data.
	user, _ := UserFrom(r.Context())
	includePhones := user.Can(domain.PermStudent)
	out := make([]studentResponse, 0, len(rows))
	for _, st := range rows {
		if includePhones {
			out = append(out, toStudent(st, s.PhoneCrypto))
		} else {
			out = append(out, toStudentRedacted(st))
		}
	}
	writeJSON(w, http.StatusOK, studentListResponse{Students: out, Total: pageTotal(page)})
}

func (s *Server) handleBalancesCSV(w http.ResponseWriter, r *http.Request) {
	// 500 rows is the export ceiling (the same as movement). Fetch one
	// past it BEFORE writing CSV so overflow fails whole with guidance
	// instead of silently truncating (S17). The search rides the same q
	// param as the on-screen balances list, so the file always matches
	// what is shown.
	rows, err := s.Points.Balances(r.Context(), r.URL.Query().Get("q"), 501, nil)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if len(rows) > 500 {
		writeProblem(w, r, errs.FieldValidation("export", "Too many rows to export at once (over 500). Narrow the search and export again."))
		return
	}
	out := make([][]string, 0, len(rows))
	for _, st := range rows {
		out = append(out, []string{st.WCode, st.DisplayName(), st.Nickname, strconv.Itoa(int(st.Balance))})
	}
	writeCSV(w, "balances.csv",
		[]string{"W-code", "Full Name", "Nickname", "Current Points"}, out)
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

// bulkAdjustSkipRow and bulkAdjustResponse are this handler's wire shape,
// kept local to points.go (not wire_points.go) because only the bulk
// import produces them; the shared shapes there are golden-tested.
type bulkAdjustSkipRow struct {
	WCode  string `json:"wcode"`
	Reason string `json:"reason"`
}

type bulkAdjustResponse struct {
	Applied int                 `json:"applied"`
	Skipped []bulkAdjustSkipRow `json:"skipped"`
}

func (s *Server) handleBulkAdjustImport(w http.ResponseWriter, r *http.Request) {
	presetID, err := pathInt(r, "presetID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	data, _, err := readUpload(w, r, 10<<20)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	rows, err := xlsx.Read(data)
	if err != nil {
		// Same sentence the spreadsheet importer gives an unreadable file.
		writeProblem(w, r, errs.FieldValidation("file", "That file is not a readable spreadsheet. Use the template."))
		return
	}
	// Column A is the W-code. The first row rides along as a header only
	// when it names the column; a file without one starts adjusting at
	// row 1. Blank rows (and blank column A cells) carry no code.
	wcodes := make([]string, 0, len(rows))
	for i, row := range rows {
		if len(row) == 0 {
			continue
		}
		if i == 0 {
			switch strings.ToUpper(strings.TrimSpace(row[0])) {
			case "W-CODE", "STUDENT ID":
				continue
			}
		}
		if code := strings.TrimSpace(row[0]); code != "" {
			wcodes = append(wcodes, code)
		}
	}
	if len(wcodes) > 5000 {
		writeProblem(w, r, errs.FieldValidation("file",
			"That file has more than 5000 student codes. Split it into smaller imports."))
		return
	}
	if len(wcodes) == 0 {
		writeProblem(w, r, errs.FieldValidation("file",
			"No student codes were found in that file. Put one W-code per row in column A."))
		return
	}
	if r.URL.Query().Get("preview") == "1" {
		writePreview(w, data, rows)
		return
	}
	// S04: a bulk preset import is one deliberate action with a durable
	// operation id. A retry after a lost response reuses it and resumes;
	// a missing/invalid id is refused, never treated as retry-safe.
	operationID, oerr := uuid.Parse(r.URL.Query().Get("operation_id"))
	if oerr != nil || operationID == uuid.Nil {
		writeProblem(w, r, errs.FieldValidation("operation_id", "This import needs an operation id so a retry cannot deduct twice. Refresh the page and try again."))
		return
	}
	user, _ := UserFrom(r.Context())
	result, err := s.Points.BulkAdjustByPreset(r.Context(), presetID, wcodes, user, operationID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	skipped := make([]bulkAdjustSkipRow, 0, len(result.Skipped))
	for _, sk := range result.Skipped {
		skipped = append(skipped, bulkAdjustSkipRow{WCode: sk.WCode, Reason: sk.Reason})
	}
	writeJSON(w, http.StatusOK, bulkAdjustResponse{Applied: result.Applied, Skipped: skipped})
}

func (s *Server) handleAdjustmentImportTemplate(w http.ResponseWriter, r *http.Request) {
	data, err := xlsx.Write("Import", [][]string{{"W-code"}})
	if err != nil {
		writeProblem(w, r, errs.Internal(err))
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", "attachment; filename=adjustment-students.xlsx")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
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
