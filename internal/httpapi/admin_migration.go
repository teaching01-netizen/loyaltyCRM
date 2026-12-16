package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// Staff Migration & Sync page handlers (doc 09): export today's bundle,
// upload+apply a bundle, run/poll/apply legacy syncs, job history. Every
// route is PermAdministrator in routes.go; handlers decode, call one service
// method, encode. No business rule lives here.

type migrationExportRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (s *Server) handleMigrationExport(w http.ResponseWriter, r *http.Request) {
	var in migrationExportRequest
	if err := decodeOptional(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	loc := s.Config.BangkokLocation
	if loc == nil {
		loc = time.UTC
	}
	today := time.Now().In(loc)
	fromDay := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	toDay := fromDay
	parseDay := func(raw, field string) (time.Time, error) {
		d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(raw), loc)
		if err != nil {
			return time.Time{}, errs.FieldValidation(field, "That date is not valid.")
		}
		return d, nil
	}
	if in.From != "" {
		d, err := parseDay(in.From, "from")
		if err != nil {
			writeProblem(w, r, err)
			return
		}
		fromDay = d
	}
	if in.To != "" {
		d, err := parseDay(in.To, "to")
		if err != nil {
			writeProblem(w, r, err)
			return
		}
		toDay = d
	}
	if toDay.Before(fromDay) {
		writeProblem(w, r, errs.FieldValidation("to", "The end date is before the start date."))
		return
	}
	if toDay.Sub(fromDay) > 366*24*time.Hour {
		writeProblem(w, r, errs.FieldValidation("to", "That range is longer than a year. Export a shorter range."))
		return
	}
	toExclusive := toDay.AddDate(0, 0, 1)
	user, _ := UserFrom(r.Context())
	data, _, err := s.Migration.ExportBundle(r.Context(), fromDay.UTC(), toExclusive.UTC(),
		fromDay.Format("2006-01-02"), toDay.Format("2006-01-02"), user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	filename := "warwick-data-" + strings.ReplaceAll(fromDay.Format("2006-01-02"), "-", "") + ".zip"
	if !toDay.Equal(fromDay) {
		filename = "warwick-data-" + strings.ReplaceAll(fromDay.Format("2006-01-02"), "-", "") + "-" + strings.ReplaceAll(toDay.Format("2006-01-02"), "-", "") + ".zip"
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleMigrationUpload(w http.ResponseWriter, r *http.Request) {
	data, _, err := readUpload(w, r, 64<<20)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	report, err := s.Migration.StageBundle(r.Context(), data, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, report)
}

func (s *Server) handleMigrationApply(w http.ResponseWriter, r *http.Request) {
	uploadID, err := uuid.Parse(paramOrNotFound(r, "uploadID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("upload_id", "That upload is not valid."))
		return
	}
	user, _ := UserFrom(r.Context())
	res, err := s.Migration.ApplyBundle(r.Context(), uploadID, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMigrationSyncStart(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	jobID, err := s.Migration.StartSync(r.Context(), user.ID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, syncStartResponse{JobID: jobID, Status: "running"})
}

func (s *Server) handleMigrationFullSyncStart(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	jobID, err := s.Migration.StartFullSync(r.Context(), user.ID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, syncStartResponse{JobID: jobID, Status: "running"})
}

func (s *Server) handleMigrationSyncJob(w http.ResponseWriter, r *http.Request) {
	jobID, err := pathInt(r, "jobID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	job, err := s.Migration.GetSyncJob(r.Context(), jobID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSyncJob(job))
}

func (s *Server) handleMigrationSyncApply(w http.ResponseWriter, r *http.Request) {
	jobID, err := pathInt(r, "jobID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	res, err := s.Migration.ApplySync(r.Context(), jobID, user.ID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMigrationJobs(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = n
	}
	page, ok := requestedPage(w, r)
	if !ok {
		return
	}
	rows, configured, err := s.Migration.Jobs(r.Context(), limit, r.URL.Query().Get("q"), page)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	response := toMigrationJobs(rows, configured, s.Migration.FullSyncConfigured())
	response.Total = pageTotal(page)
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleMigrationSchedule(w http.ResponseWriter, r *http.Request) {
	v, err := s.Migration.Schedule(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
func (s *Server) handleMigrationSaveSchedule(w http.ResponseWriter, r *http.Request) {
	var in service.ScheduleInput
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	if err := s.Migration.SaveSchedule(r.Context(), in, user.ID); err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}
func (s *Server) handleMigrationTestConnection(w http.ResponseWriter, r *http.Request) {
	if err := s.Migration.TestConnection(r.Context()); err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}
func (s *Server) handleMigrationCancelSync(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "jobID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	if err := s.Migration.CancelSync(r.Context(), id, user.ID); err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

func (s *Server) handleFullReview(w http.ResponseWriter, r *http.Request) {
	s.fullMerge(w, r, "", nil)
}
func (s *Server) handleFullApply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Digest  string   `json:"digest"`
		Matches []string `json:"matched_courses"`
	}
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	if len(in.Digest) != 64 {
		writeProblem(w, r, errs.FieldValidation("digest", "Review the full import first."))
		return
	}
	s.fullMerge(w, r, in.Digest, in.Matches)
}
func (s *Server) fullMerge(w http.ResponseWriter, r *http.Request, digest string, matches []string) {
	id, err := pathInt(r, "jobID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	result, err := s.Migration.FullMerge(r.Context(), id, user.ID, digest, matches)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
