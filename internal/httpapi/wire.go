// The wire: every response body this API sends, one mapper per payload.
// Files are split by area (wire_courses.go, wire_points.go, ...) but the
// rule is unchanged: shapes live here, nowhere else.
//
// The shape a client reads used to be derived in four places: an inline map in
// each handler, response structs in two files, and a hand-written TypeScript
// type in web/. Nothing crossed those seams, so a field could be renamed on one
// side and only a browser would notice, and two of them had already drifted:
// the role list sent role_id while the client read id, and the absence row sent
// no checked_in while the client's type required it.
//
// One type per payload, one constructor where a service value has to be mapped,
// and one test that checks every key the TypeScript declares exists here.
package httpapi

import (
	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// --- Health ---------------------------------------------------------------

type healthResponse struct {
	Status  string `json:"status"`
	UptimeS int64  `json:"uptime_s"`
}

type readyResponse struct {
	Status   string `json:"status"`
	Database string `json:"database"`
}

// --- Auth -----------------------------------------------------------------

type meResponse struct {
	UserID      uuid.UUID           `json:"user_id"`
	Email       string              `json:"email"`
	FullName    string              `json:"full_name"`
	Role        string              `json:"role"`
	CSRFToken   string              `json:"csrf_token"`
	Permissions []domain.Permission `json:"permissions"`
	// MustChangePassword is set while an initial credential is still in
	// place (SEC-004); omitted when false so existing clients see no change.
	MustChangePassword bool `json:"must_change_password,omitempty"`
}

// toMe reads the account out of the session. Login and the me route both send
// this body, so they are one constructor rather than two copies of six lines.
func toMe(user domain.User, csrfToken string) meResponse {
	return meResponse{
		UserID:             user.ID,
		Email:              user.Email,
		FullName:           user.FullName,
		Role:               user.Role.Name,
		CSRFToken:          csrfToken,
		Permissions:        user.Role.Permissions,
		MustChangePassword: user.MustChangePassword,
	}
}
