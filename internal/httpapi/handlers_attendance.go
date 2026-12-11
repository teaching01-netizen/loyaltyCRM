package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
)

// ---------------------------------------------------------------------------
// Absences
// ---------------------------------------------------------------------------

func (s *Server) handleAbsences(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	report, err := s.attend.Absences.Report(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toAbsences(report))
}

func (s *Server) handleAbsencesCSV(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	report, err := s.attend.Absences.Report(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	rows := make([][]string, 0, len(report.Absent))
	for _, a := range report.Absent {
		rows = append(rows, []string{
			a.Student.WCode, a.Student.DisplayName(), a.Student.School, a.Note, a.NoteBy,
		})
	}
	writeCSV(w, "absences.csv",
		[]string{"wcode", "full_name", "school", "note", "note_by"}, rows)
}

type manualCheckInRequest struct {
	StudentID uuid.UUID `json:"student_id"`
	Note      string    `json:"note"`
}

func (s *Server) handleManualCheckIn(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in manualCheckInRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.attend.CheckIn.Manual(r.Context(), sessionID, in.StudentID, in.Note, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) handleUndoManualCheckIn(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.attend.CheckIn.Undo(r.Context(), sessionID, studentID, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type noteAbsenceRequest struct {
	Note string `json:"note"`
}

func (s *Server) handleNoteAbsence(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	var in noteAbsenceRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.attend.Absences.Note(r.Context(), sessionID, studentID, in.Note, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// ---------------------------------------------------------------------------
// Student surface
// ---------------------------------------------------------------------------

func (s *Server) handleCheckInInfo(w http.ResponseWriter, r *http.Request) {
	token := paramOrNotFound(r, "token")

	info, err := s.attend.CheckIn.Info(r.Context(), token)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, checkInInfoResponse{
		Valid:       true,
		CourseName:  info.CourseName,
		SessionName: info.SessionName,
		ExpiresAt:   info.ExpiresAt,
	})
}

type publicCheckInRequest struct {
	WCode string `json:"wcode"`
}

func (s *Server) handleCheckIn(w http.ResponseWriter, r *http.Request) {
	token := paramOrNotFound(r, "token")

	var in publicCheckInRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	outcome, err := s.attend.CheckIn.ByToken(r.Context(), token, in.WCode, clientIP(r, s.cfg.TrustProxy))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	status := http.StatusCreated
	if outcome.Already {
		status = http.StatusOK
	}
	writeJSON(w, status, toPublicCheckIn(outcome))
}
