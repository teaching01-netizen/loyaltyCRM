package httpapi

import (
	"context"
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

// Use the configured student site behind split hosts. Never use forwarded host headers.
func (s *Server) roomContext(r *http.Request) context.Context {
	origin := s.Config.CheckInOrigin
	if origin == "" {
		scheme := "https"
		if s.Config.Env == "dev" && r.TLS == nil {
			scheme = "http"
		}
		origin = scheme + "://" + r.Host
	}
	return service.WithCheckInOrigin(r.Context(), origin)
}

func (s *Server) handleRoom(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	room, err := s.Room.State(s.roomContext(r), id)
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

	room, err := s.Room.Open(s.roomContext(r), id, user)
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

	if err := s.Room.Close(r.Context(), id, user); err != nil {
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

	ctx := s.roomContext(r)
	if raw := r.Header.Get("X-Rotation-Expiry"); raw != "" {
		expiry, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeProblem(w, r, errs.Validation("Invalid rotation expiry."))
			return
		}
		ctx = service.WithRotationExpiry(ctx, expiry)
	}
	payload, err := s.Room.Rotate(ctx, id, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handlePauseQR(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	if err = s.Room.Pause(r.Context(), id, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRestartQR(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	payload, err := s.Room.Restart(s.roomContext(r), id, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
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

	events, cancel := s.Hub.Subscribe(id, lastID)
	defer cancel()

	// A blocked socket cannot observe context cancellation or a closed
	// subscriber channel. Bound each flush without limiting stream lifetime.
	controller := http.NewResponseController(w)
	send := func(frame string) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := fmt.Fprint(w, frame); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !send("retry: 3000\n\n") {
		return
	}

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
			if !send(formatEvent(ev.Type, ev.ID, ev.Data)) {
				return
			}

		case <-ticker.C:
			if !send(": keepalive\n\n") {
				return
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Points and awards
// ---------------------------------------------------------------------------

type awardRequest struct {
	OperationID uuid.UUID `json:"operation_id"`
	StudentID   uuid.UUID `json:"student_id"`
	Points      int32     `json:"points"`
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
	res, err := s.Ledger.AwardClassWithOperation(r.Context(), sessionID, in.StudentID, in.Points, user, in.OperationID)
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

// correctRequest is the correction body. A correction always reverses the
// whole original entry (the server reads the amount from the ledger row and
// writes its negation); there is no caller-named amount, so a stale client
// cannot ask for a partial reversal that the ledger model does not support.
type correctRequest struct {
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

	res, err := s.Ledger.Correct(r.Context(), entryID, in.Reason, user)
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

	ledger, err := s.Points.StudentLedger(r.Context(), studentID, r.URL.Query().Get("month"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toLedger(ledger))
}

type adjustRequest struct {
	OperationID uuid.UUID `json:"operation_id"`
	Points      int32     `json:"points"`
	Reason      string    `json:"reason"`
	PresetID    *int64    `json:"preset_id"`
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
		balance, err = s.Points.AdjustByPreset(r.Context(), studentID, *in.PresetID, user, in.OperationID)
	} else {
		var res service.Result
		res, err = s.Ledger.AdjustWithOperation(r.Context(), studentID, in.Points, in.Reason, user, in.OperationID)
		balance = res.Balance
	}
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, balanceResponse{Balance: balance})
}
