package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Staff and role administration: accounts, their roles, password resets
// and the caller's own signed-in browsers. This is the staff aggregate
// behind the Admin facade (admin.go); the facade delegates here.

// adminStaffRepo is exactly the store.Admin methods this aggregate calls.
type adminStaffRepo interface {
	Staff(ctx context.Context) ([]store.StaffRow, error)
	StaffByID(ctx context.Context, id uuid.UUID) (store.StaffRow, error)
	Roles(ctx context.Context) ([]domain.Role, error)
	CreateStaff(ctx context.Context, q store.Querier, email, fullName, hash string, roleID int64, actorID uuid.UUID) (uuid.UUID, error)
	SetStaffActive(ctx context.Context, q store.Querier, id uuid.UUID, active bool) error
	SetStaffRole(ctx context.Context, q store.Querier, id uuid.UUID, roleID int64) error
	RoleByID(ctx context.Context, id int64) (domain.Role, error)
	// Transaction-scoped role reads (S14): before-image, checks and write
	// share the audited transaction and never a second pool connection.
	RoleByIDQ(ctx context.Context, q store.Querier, id int64, forUpdate bool) (domain.Role, error)
	RoleUserCountQ(ctx context.Context, q store.Querier, id int64) (int, error)
	AdministratorRoleCountQ(ctx context.Context, q store.Querier) (int, error)
	LockRolesAdmin(ctx context.Context, q store.Querier) error
	SetRolePermissions(ctx context.Context, q store.Querier, id int64, permissions []string) error
	CreateRole(ctx context.Context, q store.Querier, name string, permissions []string) (int64, error)
	DeleteRole(ctx context.Context, q store.Querier, id int64) error
	SetStaffPassword(ctx context.Context, q store.Querier, id uuid.UUID, hash string) error
	StaffSessions(ctx context.Context, userID uuid.UUID) ([]store.Session, error)
	RevokeSession(ctx context.Context, userID uuid.UUID, sessionID string) (bool, error)
	RevokeSessionQ(ctx context.Context, q store.Querier, userID uuid.UUID, sessionID string) (bool, error)
}

type adminUsers interface {
	DeleteUserSessionsQ(ctx context.Context, q store.Querier, userID uuid.UUID) error
	DeleteUserSessionsExceptQ(ctx context.Context, q store.Querier, userID uuid.UUID, keepStoredID string) error
}

type AdminStaff struct {
	tx    adminAuditer
	repo  adminStaffRepo
	users adminUsers
}

// Staff input and output. Passwords are hashed here, never stored or echoed.

// StaffView is a staff row as the admin table shows it.
type StaffView struct {
	ID          uuid.UUID           `json:"user_id"`
	Email       string              `json:"email"`
	FullName    string              `json:"full_name"`
	RoleID      int64               `json:"role_id"`
	RoleName    string              `json:"role"`
	Permissions []domain.Permission `json:"permissions"`
	IsActive    bool                `json:"is_active"`
	CreatedAt   time.Time           `json:"created_at"`
}

// Staff lists accounts.
func (a *AdminStaff) Staff(ctx context.Context) ([]StaffView, error) {
	rows, err := a.repo.Staff(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}

	out := make([]StaffView, 0, len(rows))
	for _, row := range rows {
		perms := make([]domain.Permission, len(row.Permissions))
		for i, p := range row.Permissions {
			perms[i] = domain.Permission(p)
		}
		out = append(out, StaffView{
			ID:          row.ID,
			Email:       row.Email,
			FullName:    row.FullName,
			RoleID:      row.RoleID,
			RoleName:    row.RoleName,
			Permissions: perms,
			IsActive:    row.IsActive,
			CreatedAt:   row.CreatedAt,
		})
	}
	return out, nil
}

// Roles lists assignable roles.
func (a *AdminStaff) Roles(ctx context.Context) ([]domain.Role, error) {
	roles, err := a.repo.Roles(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return roles, nil
}

// CreateStaff makes an account. The password is the only secret, and it never
// leaves this call.
func (a *AdminStaff) CreateStaff(ctx context.Context, email, fullName, password string, roleID int64, actor domain.User) (uuid.UUID, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") || len(email) < 5 {
		return uuid.Nil, errs.FieldValidation("email", "That email address is not valid.")
	}
	if strings.TrimSpace(fullName) == "" {
		return uuid.Nil, errs.FieldValidation("full_name", "Add the person's name.")
	}
	if err := validateNewPassword(password, email, fullName); err != nil {
		return uuid.Nil, errs.FieldValidation("password", passwordPolicyMessage(err))
	}

	hash, err := HashPassword(password)
	if err != nil {
		return uuid.Nil, errs.Internal(err)
	}

	var id uuid.UUID
	err = a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		var err error
		id, err = a.repo.CreateStaff(ctx, tx, email, strings.TrimSpace(fullName), hash, roleID, actor.ID)
		if err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActStaffCreate, Entity: "user", EntityID: id.String(), Before: nil, After: map[string]any{"email": email, "role_id": roleID}}, nil
	})
	if err != nil {
		if store.IsUniqueViolation(err, "users_email_key") {
			return uuid.Nil, errs.FieldValidation("email", "That email already has an account.")
		}
		if store.IsForeignKeyViolation(err) {
			return uuid.Nil, errs.FieldValidation("role_id", "Choose a role.")
		}
		return uuid.Nil, errs.Internal(err)
	}
	return id, nil
}

// SetStaffActive enables or disables an account. An administrator cannot disable
// their own account, which would lock them out of the screen they are on.
func (a *AdminStaff) SetStaffActive(ctx context.Context, id uuid.UUID, active bool, actor domain.User) error {
	if id == actor.ID && !active {
		return errs.Validation("You cannot deactivate your own account.")
	}
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.SetStaffActive(ctx, tx, id, active); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActStaffActive, Entity: "user", EntityID: id.String(), Before: nil, After: map[string]any{"is_active": active}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("account")
		}
		return errs.Internal(err)
	}
	return nil
}

// SetStaffRole changes an account's role.
func (a *AdminStaff) SetStaffRole(ctx context.Context, id uuid.UUID, roleID int64, actor domain.User) error {
	if id == actor.ID {
		return errs.Validation("You cannot change your own role.")
	}
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.SetStaffRole(ctx, tx, id, roleID); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActStaffRole, Entity: "user", EntityID: id.String(), Before: nil, After: map[string]any{"role_id": roleID}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("account")
		}
		if store.IsForeignKeyViolation(err) {
			return errs.FieldValidation("role_id", "That role does not exist.")
		}
		return errs.Internal(err)
	}
	return nil
}

// SetRolePermissions replaces the ten flags of a role. It refuses an unknown flag
// rather than storing it, because a typo would silently grant nothing.
func (a *AdminStaff) SetRolePermissions(ctx context.Context, id int64, permissions []domain.Permission, actor domain.User) (domain.Role, error) {
	flags, seen, verr := domain.ValidatePermissions(permissions)
	if verr != nil {
		return domain.Role{}, errs.FieldValidation(verr.Field, verr.Message)
	}

	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		// S14: lock, read the before-image, validate and write all inside
		// this transaction — one pool connection, no stale before-image.
		if err := a.repo.LockRolesAdmin(ctx, tx); err != nil {
			return nil, err
		}
		beforeNow, err := a.repo.RoleByIDQ(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		// The administrator role keeps its own permission: a role that cannot edit
		// roles locks everyone out of the screen that grants it.
		if beforeNow.Name == "Administrator" && !seen[domain.PermRolePermission] {
			return nil, errs.FieldValidation("permissions",
				"An administrator keeps the role permission, or nobody can change roles again.")
		}
		if err := a.repo.SetRolePermissions(ctx, tx, id, flags); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActRoleUpdate, Entity: "role", EntityID: strconv.FormatInt(id, 10), Before: map[string]any{"permissions": beforeNow.Permissions}, After: map[string]any{"permissions": flags}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Role{}, errs.NotFound("role")
		}
		return domain.Role{}, errs.As(err)
	}

	return a.repo.RoleByID(ctx, id)
}

// CreateRole makes a new role with a permission set. The name must be new:
// two roles with one name would make the staff table unreadable.
func (a *AdminStaff) CreateRole(ctx context.Context, name string, permissions []domain.Permission, actor domain.User) (domain.Role, error) {
	name = strings.TrimSpace(name)
	if len(name) < 2 || len(name) > 80 {
		return domain.Role{}, errs.FieldValidation("name", "Give the role a name between 2 and 80 characters.")
	}
	flags, _, verr := domain.ValidatePermissions(permissions)
	if verr != nil {
		return domain.Role{}, errs.FieldValidation(verr.Field, verr.Message)
	}
	var id int64
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		var err error
		id, err = a.repo.CreateRole(ctx, tx, name, flags)
		if err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActRoleCreate, Entity: "role", EntityID: strconv.FormatInt(id, 10), Before: nil, After: map[string]any{"name": name, "permissions": flags}}, nil
	})
	if err != nil {
		if store.IsUniqueViolation(err, "roles_name_key") {
			return domain.Role{}, errs.FieldValidation("name", "A role with that name already exists.")
		}
		return domain.Role{}, errs.Internal(err)
	}
	return a.repo.RoleByID(ctx, id)
}

// DeleteRole removes a role that no account carries. The last administrator
// role cannot go: deleting it would strand the system without anyone able
// to administer it, which is exactly the lockout SetRolePermissions refuses.
func (a *AdminStaff) DeleteRole(ctx context.Context, id int64, actor domain.User) error {
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		// S14: every check reads through this transaction (never the pool),
		// serialized with other role writes by the advisory lock.
		if err := a.repo.LockRolesAdmin(ctx, tx); err != nil {
			return nil, err
		}
		beforeNow, err := a.repo.RoleByIDQ(ctx, tx, id, true)
		if err != nil {
			return nil, err
		}
		inUse, err := a.repo.RoleUserCountQ(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if inUse > 0 {
			return nil, errs.Conflict("That role is still assigned to accounts. Reassign them first.")
		}
		if beforeNow.Has(domain.PermAdministrator) {
			count, err := a.repo.AdministratorRoleCountQ(ctx, tx)
			if err != nil {
				return nil, err
			}
			if count <= 1 {
				return nil, errs.Conflict("That is the last administrator role. Create another administrator role first.")
			}
		}
		if err := a.repo.DeleteRole(ctx, tx, id); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActRoleDelete, Entity: "role", EntityID: strconv.FormatInt(id, 10), Before: map[string]any{"name": beforeNow.Name, "permissions": beforeNow.Permissions}, After: nil}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("role")
		}
		return errs.As(err)
	}
	return nil
}

// ResetStaffPassword is the administrator-assisted password reset: set a new
// password and end every live session of that account, in one transaction,
// so a reset account cannot be ridden by a session issued under the old
// password. There is no email flow in this deployment; an administrator who
// can sign in can unblock a locked-out colleague.
func (a *AdminStaff) ResetStaffPassword(ctx context.Context, id uuid.UUID, password string, actor domain.User) error {
	// Screened against the same policy as every other set-point, anchored
	// on the target account (SEC-013).
	target, err := a.repo.StaffByID(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("account")
		}
		return errs.Internal(err)
	}
	if err := validateNewPassword(password, target.Email, target.FullName); err != nil {
		return errs.FieldValidation("password", passwordPolicyMessage(err))
	}
	hash, err := HashPassword(password)
	if err != nil {
		return errs.Internal(err)
	}
	err = a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.SetStaffPassword(ctx, tx, id, hash); err != nil {
			if store.IsNotFound(err) {
				return nil, errs.NotFound("account")
			}
			return nil, err
		}
		if err := a.users.DeleteUserSessionsQ(ctx, tx, id); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActStaffPassword, Entity: "user", EntityID: id.String(), Before: nil, After: map[string]any{"sessions_revoked": true}}, nil
	})
	if err != nil {
		return errs.As(err)
	}
	return nil
}

// AdminRevokeSession ends one of another account's sessions, audited. The
// deletion is the effect: the victim's next request fails authentication.
func (a *AdminStaff) AdminRevokeSession(ctx context.Context, userID uuid.UUID, sessionID string, actor domain.User) (bool, error) {
	var revoked bool
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		ok, err := a.repo.RevokeSessionQ(ctx, tx, userID, sessionID)
		if err != nil {
			return nil, err
		}
		revoked = ok
		if !ok {
			return nil, nil
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActSessionTerminate, Entity: "user", EntityID: userID.String(), After: map[string]any{"session_id": sessionID}}, nil
	})
	if err != nil {
		return false, errs.As(err)
	}
	return revoked, nil
}

// AdminRevokeAllSessions ends every session of an account except the
// caller's own current one (so an administrator cannot lock themselves out
// through this surface), audited.
func (a *AdminStaff) AdminRevokeAllSessions(ctx context.Context, userID uuid.UUID, keepStoredID string, actor domain.User) error {
	if _, err := a.repo.StaffByID(ctx, userID); err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("account")
		}
		return errs.Internal(err)
	}
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.users.DeleteUserSessionsExceptQ(ctx, tx, userID, keepStoredID); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActSessionTerminate, Entity: "user", EntityID: userID.String(), After: map[string]any{"sessions_revoked": "all_but_actor"}}, nil
	})
	if err != nil {
		return errs.As(err)
	}
	return nil
}

// SessionView is one signed-in browser as the account screen shows it.
type SessionView struct {
	ID         string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// MySessions lists the signed-in browsers of one account.
func (a *AdminStaff) MySessions(ctx context.Context, userID uuid.UUID) ([]SessionView, error) {
	rows, err := a.repo.StaffSessions(ctx, userID)
	if err != nil {
		return nil, errs.Internal(err)
	}
	out := make([]SessionView, 0, len(rows))
	for _, r := range rows {
		out = append(out, SessionView{
			ID: r.ID, IP: r.IP, UserAgent: r.UserAgent,
			CreatedAt: r.CreatedAt, LastSeenAt: r.LastSeenAt, ExpiresAt: r.ExpiresAt,
		})
	}
	return out, nil
}

// RevokeSession ends one of the caller's own sessions.
func (a *AdminStaff) RevokeSession(ctx context.Context, userID uuid.UUID, sessionID string) (bool, error) {
	ok, err := a.repo.RevokeSession(ctx, userID, sessionID)
	if err != nil {
		return false, errs.Internal(err)
	}
	return ok, nil
}
