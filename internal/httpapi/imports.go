package httpapi

import (
	"net/http"
	"strconv"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/xlsx"
)

// Spreadsheet imports and templates. Uploads arrive as multipart "file";
// templates are generated from the importer's own column definitions, so
// the sheet a person downloads can never drift from the sheet the importer
// expects.

// templatePermission is the staff permission a template kind needs, the
// same one its import route carries.
func templatePermission(kind string) (domain.Permission, bool) {
	switch kind {
	case "students":
		return domain.PermStudent, true
	case "enrollments", "courses":
		return domain.PermCourse, true
	case "campaigns", "campaign-awards":
		return domain.PermCampaign, true
	}
	return "", false
}

func (s *Server) handleTemplate(w http.ResponseWriter, r *http.Request) {
	kind := paramOrNotFound(r, "kind")
	perm, ok := templatePermission(kind)
	if !ok {
		writeProblem(w, r, errs.NotFound("template"))
		return
	}
	user, _ := UserFrom(r.Context())
	if !user.Can(perm) {
		writeProblem(w, r, errs.Forbidden("That template needs a permission you do not have."))
		return
	}
	filename, rows, _ := service.Templates(kind)
	data, err := xlsx.Write("Import", rows)
	if err != nil {
		writeProblem(w, r, errs.Internal(err))
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleImportStudents(w http.ResponseWriter, r *http.Request) {
	data, filename, err := readUpload(w, r, 10<<20)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	result, err := s.Importer.ImportStudents(r.Context(), data, filename, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleImportCampaigns(w http.ResponseWriter, r *http.Request) {
	data, filename, err := readUpload(w, r, 10<<20)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	result, err := s.Importer.ImportCampaigns(r.Context(), data, filename, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleImportCourses(w http.ResponseWriter, r *http.Request) {
	data, filename, err := readUpload(w, r, 10<<20)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	result, err := s.Importer.ImportCourses(r.Context(), data, filename, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleImportEnrollments(w http.ResponseWriter, r *http.Request) {
	courseID, err := queryInt(r, "course_id")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if courseID == nil {
		writeProblem(w, r, errs.FieldValidation("course_id", "Choose a course first."))
		return
	}
	data, filename, err := readUpload(w, r, 10<<20)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	result, err := s.Importer.ImportEnrollments(r.Context(), *courseID, data, filename, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleImportCampaignAwards(w http.ResponseWriter, r *http.Request) {
	campaignID, err := queryInt(r, "campaign_id")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if campaignID == nil {
		writeProblem(w, r, errs.FieldValidation("campaign_id", "Choose a campaign first."))
		return
	}
	data, filename, err := readUpload(w, r, 10<<20)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	result, err := s.Importer.ImportCampaignAwards(r.Context(), *campaignID, data, filename, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
