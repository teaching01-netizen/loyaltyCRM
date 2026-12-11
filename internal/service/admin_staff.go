package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Staff and role administration: accounts, their roles, password resets
// and the caller's own signed-in browsers. Split from admin.go (catalogue
// writes) so each file owns one aggregate; same package, same Admin service.

// Staff input and output. Passwords are hashed here, never stored or echoed.

// StaffView is a staff row as the admin table shows it.
type StaffView struct {
	ID          uuid.UUID
	Email       string
	FullName    string
	RoleID      int64
	RoleName    string
	Permissions []domain.Permission
	IsActive    bool
	CreatedAt   time.Time
}

// Staff lists accounts.
func (a *Admin) Staff(ctx context.Context) ([]StaffView, error) {
	rows, err := a.admin.Staff(ctx)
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
func (a *Admin) Roles(ctx context.Context) ([]domain.Role, error) {
	roles, err := a.admin.Roles(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return roles, nil
}

// CreateStaff makes an account. The password is the only secret, and it never
// leaves this call.
func (a *Admin) CreateStaff(ctx context.Context, email, fullName, password string, roleID int64, actor domain.User) (uuid.UUID, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") || len(email) < 5 {
		return uuid.Nil, errs.FieldValidation("email", "That email address is not valid.")
	}
	if strings.TrimSpace(fullName) == "" {
		return uuid.Nil, errs.FieldValidation("full_name", "Add the person's name.")
	}
	if len(password) < 10 {
		return uuid.Nil, errs.FieldValidation("password", "Use at least 10 characters.")
	}

	hash, err := HashPassword(password)
	if err != nil {
		return uuid.Nil, errs.Internal(err)
	}

	var id uuid.UUID
	err = a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = a.admin.CreateStaff(ctx, tx, email, strings.TrimSpace(fullName), hash, roleID, actor.ID)
		if err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActStaffCreate, "user", id.String(), nil,
			map[string]any{"email": email, "role_id": roleID})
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
func (a *Admin) SetStaffActive(ctx context.Context, id uuid.UUID, active bool, actor domain.User) error {
	if id == actor.ID && !active {
		return errs.Validation("You cannot deactivate your own account.")
	}
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.SetStaffActive(ctx, tx, id, active); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActStaffActive, "user", id.String(), nil,
			map[string]any{"is_active": active})
	})
	if err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("account")
		}
		return errs.Internal(err)
	}
	return nil
}

// SetStaffRole changes an account's role.
func (a *Admin) SetStaffRole(ctx context.Context, id uuid.UUID, roleID int64, actor domain.User) error {
	if id == actor.ID {
		return errs.Validation("You cannot change your own role.")
	}
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.SetStaffRole(ctx, tx, id, roleID); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActStaffRole, "user", id.String(), nil,
			map[string]any{"role_id": roleID})
	})
	if err != nil {
		if err == store.ErrNoRows {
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
func (a *Admin) SetRolePermissions(ctx context.Context, id int64, permissions []domain.Permission, actor domain.User) (domain.Role, error) {
	flags, seen, err := validatePermissions(permissions)
	if err != nil {
		return domain.Role{}, err
	}

	before, err := a.admin.RoleByID(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Role{}, errs.NotFound("role")
		}
		return domain.Role{}, errs.Internal(err)
	}

	// The administrator role keeps its own permission: a role that cannot edit
	// roles locks everyone out of the screen that grants it.
	if before.Name == "Administrator" && !seen[domain.PermRolePermission] {
		return domain.Role{}, errs.FieldValidation("permissions",
			"An administrator keeps the role permission, or nobody can change roles again.")
	}

	err = a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.SetRolePermissions(ctx, tx, id, flags); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActRoleUpdate, "role", strconv.FormatInt(id, 10),
			map[string]any{"permissions": before.Permissions}, map[string]any{"permissions": flags})
	})
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Role{}, errs.NotFound("role")
		}
		return domain.Role{}, errs.Internal(err)
	}

	return a.admin.RoleByID(ctx, id)
}

// validatePermissions checks a permission list against the fixed ten and
// de-duplicates it. An unknown flag is refused rather than stored, because a
// typo would silently grant nothing.
func validatePermissions(permissions []domain.Permission) ([]string, map[domain.Permission]bool, error) {
	known := make(map[domain.Permission]bool, len(domain.AllPermissions))
	for _, p := range domain.AllPermissions {
		known[p] = true
	}
	seen := make(map[domain.Permission]bool, len(permissions))
	flags := make([]string, 0, len(permissions))
	for _, p := range permissions {
		if !known[p] {
			return nil, nil, errs.FieldValidation("permissions", "That permission does not exist.")
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		flags = append(flags, string(p))
	}
	return flags, seen, nil
}

// CreateRole makes a new role with a permission set. The name must be new:
// two roles with one name would make the staff table unreadable.
func (a *Admin) CreateRole(ctx context.Context, name string, permissions []domain.Permission, actor domain.User) (domain.Role, error) {
	name = strings.TrimSpace(name)
	if len(name) < 2 || len(name) > 80 {
		return domain.Role{}, errs.FieldValidation("name", "Give the role a name between 2 and 80 characters.")
	}
	flags, _, err := validatePermissions(permissions)
	if err != nil {
		return domain.Role{}, err
	}
	var id int64
	err = a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = a.admin.CreateRole(ctx, tx, name, flags)
		if err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActRoleCreate, "role", strconv.FormatInt(id, 10), nil,
			map[string]any{"name": name, "permissions": flags})
	})
	if err != nil {
		if store.IsUniqueViolation(err, "roles_name_key") {
			return domain.Role{}, errs.FieldValidation("name", "A role with that name already exists.")
		}
		return domain.Role{}, errs.Internal(err)
	}
	return a.admin.RoleByID(ctx, id)
}

// DeleteRole removes a role that no account carries. The last administrator
// role cannot go: deleting it would strand the system without anyone able
// to administer it, which is exactly the lockout SetRolePermissions refuses.
func (a *Admin) DeleteRole(ctx context.Context, id int64, actor domain.User) error {
	before, err := a.admin.RoleByID(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("role")
		}
		return errs.Internal(err)
	}
	inUse, err := a.admin.RoleUserCount(ctx, id)
	if err != nil {
		return errs.Internal(err)
	}
	if inUse > 0 {
		return errs.Conflict("That role is still assigned to accounts. Reassign them first.")
	}
	if before.Has(domain.PermAdministrator) {
		count, err := a.admin.AdministratorRoleCount(ctx)
		if err != nil {
			return errs.Internal(err)
		}
		if count <= 1 {
			return errs.Conflict("That is the last administrator role. Create another administrator role first.")
		}
	}
	err = a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.DeleteRole(ctx, tx, id); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActRoleDelete, "role", strconv.FormatInt(id, 10),
			map[string]any{"name": before.Name, "permissions": before.Permissions}, nil)
	})
	if err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("role")
		}
		return errs.Internal(err)
	}
	return nil
}

// ResetStaffPassword is the administrator-assisted password reset: set a new
// password and end every live session of that account, in one transaction,
// so a reset account cannot be ridden by a session issued under the old
// password. There is no email flow in this deployment; an administrator who
// can sign in can unblock a locked-out colleague.
func (a *Admin) ResetStaffPassword(ctx context.Context, id uuid.UUID, password string, actor domain.User) error {
	if len(password) < 10 {
		return errs.FieldValidation("password", "Use at least 10 characters.")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return errs.Internal(err)
	}
	err = a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.SetStaffPassword(ctx, tx, id, hash); err != nil {
			if err == store.ErrNoRows {
				return errs.NotFound("account")
			}
			return err
		}
		if err := a.users.DeleteUserSessionsQ(ctx, tx, id); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActStaffPassword, "user", id.String(), nil,
			map[string]any{"sessions_revoked": true})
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
func (a *Admin) MySessions(ctx context.Context, userID uuid.UUID) ([]SessionView, error) {
	rows, err := a.admin.StaffSessions(ctx, userID)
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
func (a *Admin) RevokeSession(ctx context.Context, userID uuid.UUID, sessionID string) (bool, error) {
	ok, err := a.admin.RevokeSession(ctx, userID, sessionID)
	if err != nil {
		return false, errs.Internal(err)
	}
	return ok, nil
}
