package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// Staff, role and session handlers. Split from admin.go (catalogue
// handlers) to mirror the service split in admin_staff.go: one aggregate
// per file, same package, same Server.

// --- Staff ----------------------------------------------------------------

func (s *Server) handleStaff(w http.ResponseWriter, r *http.Request) {
	staff, err := s.AdminStaff.Staff(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	roles, err := s.AdminStaff.Roles(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, staffListResponse{Staff: staff, Roles: roles})
}

type createStaffRequest struct {
	Email    string `json:"email"`
	FullName string `json:"full_name"`
	Password string `json:"password"`
	RoleID   int64  `json:"role_id"`
}

func (s *Server) handleCreateStaff(w http.ResponseWriter, r *http.Request) {
	var in createStaffRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	id, err := s.AdminStaff.CreateStaff(r.Context(), in.Email, in.FullName, in.Password, in.RoleID, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, createdStaff{UserID: id})
}

type staffPatchRequest struct {
	IsActive *bool  `json:"is_active"`
	RoleID   *int64 `json:"role_id"`
	// Password, when present, is an administrator-assisted reset: set it,
	// and every live session of that account ends in the same transaction.
	Password *string `json:"password"`
}

func (s *Server) handlePatchStaff(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(paramOrNotFound(r, "userID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("userID", "That account id is not valid."))
		return
	}

	var in staffPatchRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	if in.IsActive == nil && in.RoleID == nil && in.Password == nil {
		writeProblem(w, r, errs.Validation("Nothing to change."))
		return
	}

	user, _ := UserFrom(r.Context())
	if in.IsActive != nil {
		if err := s.AdminStaff.SetStaffActive(r.Context(), id, *in.IsActive, user); err != nil {
			writeProblem(w, r, err)
			return
		}
	}
	if in.RoleID != nil {
		if err := s.AdminStaff.SetStaffRole(r.Context(), id, *in.RoleID, user); err != nil {
			writeProblem(w, r, err)
			return
		}
	}
	if in.Password != nil {
		if err := s.AdminStaff.ResetStaffPassword(r.Context(), id, *in.Password, user); err != nil {
			writeProblem(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Audit log
// ---------------------------------------------------------------------------

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	page, ok := requestedPage(w, r)
	if !ok {
		return
	}

	actorID, err := queryUUID(r, "actor_id")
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

	entries, err := s.Audit.List(r.Context(), service.ListFilter{
		Page:     page,
		Entity:   r.URL.Query().Get("entity"),
		EntityID: r.URL.Query().Get("entity_id"),
		ActorID:  actorID,
		Action:   r.URL.Query().Get("action"),
		AfterID:  afterID,
		Limit:    limit,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	response := toAudit(entries)
	response.Total = pageTotal(page)
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleAuditActions(w http.ResponseWriter, r *http.Request) {
	actions, err := s.Audit.Actions(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, auditActionsResponse{Actions: actions})
}

// ---------------------------------------------------------------------------
// Campaign awards (Give Points)
// ---------------------------------------------------------------------------

type campaignAwardRequest struct {
	OperationID uuid.UUID `json:"operation_id,omitempty"`
	StudentIDs  []string  `json:"student_ids"`
}

// handleCampaignAwards gives one campaign's points to a list of students. Each
// student is one row in the ledger, checked and locked on its own, so a partial
// failure is reported per student rather than rolled back as a whole.
//
// The amount is the campaign's, never the request's: a body that names 5000
// points on a 10 point campaign is a request to break the rule.
func (s *Server) handleCampaignAwards(w http.ResponseWriter, r *http.Request) {
	campaignID, err := pathInt(r, "campaignID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in campaignAwardRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	if len(in.StudentIDs) == 0 {
		writeProblem(w, r, errs.Validation("Choose at least one student."))
		return
	}
	if len(in.StudentIDs) > 500 {
		writeProblem(w, r, errs.Validation("Award at most 500 students at a time."))
		return
	}

	user, _ := UserFrom(r.Context())

	out := service.NewBulkResult(len(in.StudentIDs))
	for _, raw := range in.StudentIDs {
		id, parseErr := uuid.Parse(raw)
		if parseErr != nil {
			out.Add(raw, errs.FieldValidation("student_ids", "That student id is not valid."))
			continue
		}
		_, err := s.Ledger.AwardCampaign(r.Context(), campaignID, id, user, in.OperationID)
		out.Add(raw, err)
	}

	writeJSON(w, http.StatusOK, campaignAwardResponse{Awarded: out.Done, Failed: out.Failed})
}

// ---------------------------------------------------------------------------
// Roles
// ---------------------------------------------------------------------------

func (s *Server) handleRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := s.AdminStaff.Roles(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, roleListResponse{
		Roles:          roles,
		AllPermissions: domain.AllPermissions,
	})
}

type roleRequest struct {
	Permissions []domain.Permission `json:"permissions"`
}

func (s *Server) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "roleID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in roleRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	role, err := s.AdminStaff.SetRolePermissions(r.Context(), id, in.Permissions, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, role)
}

type createRoleRequest struct {
	Name        string              `json:"name"`
	Permissions []domain.Permission `json:"permissions"`
}

func (s *Server) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	var in createRoleRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	role, err := s.AdminStaff.CreateRole(r.Context(), in.Name, in.Permissions, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, role)
}

func (s *Server) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "roleID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())
	if err := s.AdminStaff.DeleteRole(r.Context(), id, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Administrator session control ---------------------------------------

func (s *Server) handleStaffSessions(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(paramOrNotFound(r, "userID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("userID", "That account id is not valid."))
		return
	}
	sessions, err := s.AdminStaff.MySessions(r.Context(), userID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSessions(sessions, SessionIDFrom(r.Context())))
}

func (s *Server) handleAdminRevokeSession(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(paramOrNotFound(r, "userID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("userID", "That account id is not valid."))
		return
	}
	sessionID := paramOrNotFound(r, "sessionID")
	actor, _ := UserFrom(r.Context())
	revoked, err := s.AdminStaff.AdminRevokeSession(r.Context(), userID, sessionID, actor)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if !revoked {
		writeProblem(w, r, errs.NotFound("session"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRevokeAllSessions(w http.ResponseWriter, r *http.Request) {
	userID, err := uuid.Parse(paramOrNotFound(r, "userID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("userID", "That account id is not valid."))
		return
	}
	actor, _ := UserFrom(r.Context())
	if err := s.AdminStaff.AdminRevokeAllSessions(r.Context(), userID, SessionIDFrom(r.Context()), actor); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// The caller's own sessions
// ---------------------------------------------------------------------------

func (s *Server) handleMySessions(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	current := SessionIDFrom(r.Context())

	sessions, err := s.AdminStaff.MySessions(r.Context(), user.ID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toSessions(sessions, current))
}

func (s *Server) handleRevokeMySession(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	id := paramOrNotFound(r, "sessionID")

	if id == SessionIDFrom(r.Context()) {
		writeProblem(w, r, errs.Validation("That is this session. Sign out instead."))
		return
	}

	revoked, err := s.AdminStaff.RevokeSession(r.Context(), user.ID, id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if !revoked {
		writeProblem(w, r, errs.NotFound("session"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Ledger CSV
// ---------------------------------------------------------------------------

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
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

	rows := make([][]string, 0, len(ledger.Entries))
	for _, e := range ledger.Entries {
		rows = append(rows, []string{
			strconv.FormatInt(e.ID, 10),
			e.CreatedAt.Format(time.RFC3339),
			strconv.FormatInt(int64(e.Points), 10),
			string(e.Origin),
			e.CampaignName,
			e.CourseName,
			dash(e.SessionID),
			e.RewardName,
			e.Description,
			dash(e.CorrectsEntryID),
		})
	}
	writeCSV(w, "ledger-"+ledger.Student.WCode+".csv",
		[]string{"entry_id", "at", "points", "origin", "campaign", "course", "session", "reward", "description", "corrects_entry_id"},
		rows)
}

func dash(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}
