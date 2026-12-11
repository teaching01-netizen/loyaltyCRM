package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// ---------------------------------------------------------------------------
// Room
// ---------------------------------------------------------------------------

func (s *Server) handleRoom(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	room, err := s.attend.Room.State(r.Context(), id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toRoom(room))
}

func (s *Server) handleOpenRoom(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	room, err := s.attend.Room.Open(r.Context(), id, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toRoom(room))
}

func (s *Server) handleCloseRoom(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	if err := s.attend.Room.Close(r.Context(), id, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRotateQR(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	payload, err := s.attend.Room.Rotate(r.Context(), id, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toQR(payload))
}

func (s *Server) handleRestartQR(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	payload, err := s.attend.Room.Restart(r.Context(), id, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toQR(payload))
}

// handleStream is the SSE endpoint. It never returns a problem body: once the
// headers are written the only way to report a failure is to close the stream and
// let EventSource reconnect.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeProblem(w, r, errs.Internal(fmt.Errorf("streaming unsupported")))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	var lastID int64
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		lastID, _ = strconv.ParseInt(raw, 10, 64)
	}

	events, cancel := s.hub.Subscribe(id, lastID)
	defer cancel()

	fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return

		case ev, ok := <-events:
			if !ok {
				return
			}
			if _, err := fmt.Fprint(w, formatEvent(ev.Type, ev.ID, ev.Data)); err != nil {
				return
			}
			flusher.Flush()

		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// ---------------------------------------------------------------------------
// Points and awards
// ---------------------------------------------------------------------------

type awardRequest struct {
	StudentID uuid.UUID `json:"student_id"`
	Points    int32     `json:"points"`
}

func (s *Server) handleAward(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in awardRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	res, err := s.ledger.AwardClass(r.Context(), sessionID, in.StudentID, in.Points, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, awardResponse{
		StudentID: in.StudentID,
		Points:    in.Points,
		Balance:   res.Balance,
	})
}

type correctRequest struct {
	Points int32  `json:"points"`
	Reason string `json:"reason"`
}

func (s *Server) handleCorrect(w http.ResponseWriter, r *http.Request) {
	entryID, err := pathInt(r, "entryID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in correctRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if in.Reason == "" {
		in.Reason = "staff correction"
	}

	res, err := s.ledger.Correct(r.Context(), entryID, in.Reason, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, balanceResponse{Balance: res.Balance})
}

func (s *Server) handleLedger(w http.ResponseWriter, r *http.Request) {
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	ledger, err := s.points.StudentLedger(r.Context(), studentID, r.URL.Query().Get("month"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toLedger(ledger))
}

type adjustRequest struct {
	Points   int32  `json:"points"`
	Reason   string `json:"reason"`
	PresetID *int64 `json:"preset_id"`
}

func (s *Server) handleAdjustment(w http.ResponseWriter, r *http.Request) {
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	var in adjustRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	var balance int32
	if in.PresetID != nil {
		balance, err = s.points.AdjustByPreset(r.Context(), studentID, *in.PresetID, user)
	} else {
		var res service.Result
		res, err = s.ledger.Adjust(r.Context(), studentID, in.Points, in.Reason, user)
		balance = res.Balance
	}
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, balanceResponse{Balance: balance})
}
