package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// Role and staff persistence: roles, accounts, staff sessions. Split from
// admin.go (catalogue persistence) to mirror the service split; same
// Admin repository type, same package.

// CreateRole inserts a role and returns its id.
func (r *Admin) CreateRole(ctx context.Context, q Querier, name string, permissions []string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into roles (name, permissions) values ($1, $2) returning id`,
		name, permissions).Scan(&id)
	return id, err
}

// DeleteRole removes a role. The service refuses first when the role is in
// use or is the last administrator role; the foreign key is the backstop.
func (r *Admin) DeleteRole(ctx context.Context, q Querier, id int64) error {
	tag, err := q.Exec(ctx, `delete from roles where id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// RoleUserCount counts the accounts carrying a role.
func (r *Admin) RoleUserCount(ctx context.Context, id int64) (int, error) {
	return RoleUserCountQ(ctx, r.db, id)
}

// RoleUserCountQ is RoleUserCount through a caller-owned transaction (S14):
// the service must never acquire a second pool connection while its
// audited transaction already holds one.
func RoleUserCountQ(ctx context.Context, q Querier, id int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `select count(*)::int from users where role_id = $1`, id).Scan(&n)
	return n, err
}

// LockRolesAdmin serializes last-administrator checks across role writes
// (S14): concurrent editors cannot both pass the count check and delete
// the final administrator role.
func LockRolesAdmin(ctx context.Context, q Querier) error {
	_, err := q.Exec(ctx, `select pg_advisory_xact_lock(hashtext('staff-roles-admin'))`)
	return err
}

// AdministratorRoleCount counts roles carrying the administrator permission,
// so deleting one cannot strand the system with nobody able to administer it.
func (r *Admin) AdministratorRoleCount(ctx context.Context) (int, error) {
	return AdministratorRoleCountQ(ctx, r.db)
}

// AdministratorRoleCountQ is AdministratorRoleCount through a caller-owned
// transaction (S14); see RoleUserCountQ.
func AdministratorRoleCountQ(ctx context.Context, q Querier) (int, error) {
	var n int
	err := q.QueryRow(ctx, `
		select count(*)::int from roles where 'administrator' = any(permissions)`).Scan(&n)
	return n, err
}

// SetStaffPassword replaces a password hash. Revoking the account's sessions
// is the caller's next step in the same transaction.
func (r *Admin) SetStaffPassword(ctx context.Context, q Querier, id uuid.UUID, hash string) error {
	tag, err := q.Exec(ctx, `
		update users set password_hash = $2, must_change_password = true, updated_at = now() where id = $1`, id, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// formatClassName keeps the generated names identical to the seed's.
func formatClassName(base string, seq int) string {
	return base + " " + itoa(seq)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [8]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

// ---------------------------------------------------------------------------
// Staff
// ---------------------------------------------------------------------------

// StaffRow is one staff account with its role and permission set.
type StaffRow struct {
	ID          uuid.UUID
	Email       string
	FullName    string
	RoleID      int64
	RoleName    string
	Permissions []string
	IsActive    bool
	CreatedAt   time.Time
}

// Staff lists every account.
func (r *Admin) Staff(ctx context.Context) ([]StaffRow, error) {
	rows, err := r.db.Query(ctx, `
		select u.id, u.email, u.full_name, r.id, r.name, r.permissions, u.is_active, u.created_at
		from users u join roles r on r.id = u.role_id
		order by u.is_active desc, u.full_name, u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]StaffRow, 0, 16)
	for rows.Next() {
		var s StaffRow
		if err := rows.Scan(&s.ID, &s.Email, &s.FullName, &s.RoleID, &s.RoleName,
			&s.Permissions, &s.IsActive, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// StaffByID loads one account row (email/name for password-policy anchors
// and admin operations).
func (r *Admin) StaffByID(ctx context.Context, id uuid.UUID) (StaffRow, error) {
	var s StaffRow
	err := r.db.QueryRow(ctx, `
		select u.id, u.email, u.full_name, r.id, r.name, r.permissions, u.is_active, u.created_at
		from users u join roles r on r.id = u.role_id where u.id = $1`, id).
		Scan(&s.ID, &s.Email, &s.FullName, &s.RoleID, &s.RoleName, &s.Permissions, &s.IsActive, &s.CreatedAt)
	return s, err
}

// CreateStaff inserts an account with a hashed password.
func (r *Admin) CreateStaff(ctx context.Context, q Querier, email, fullName, hash string, roleID int64, actorID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id, created_by, must_change_password)
		values ($1, $2, $3, $4, $5, true)
		returning id`, email, fullName, hash, roleID, actorID).Scan(&id)
	return id, err
}

// SetStaffActive enables or disables an account and drops its sessions when it
// is disabled, so a deactivation takes effect on the next request.
func (r *Admin) SetStaffActive(ctx context.Context, q Querier, id uuid.UUID, active bool) error {
	tag, err := q.Exec(ctx, `
		update users set is_active = $2, updated_at = now() where id = $1`, id, active)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	if !active {
		if _, err := q.Exec(ctx, `delete from auth_sessions where user_id = $1`, id); err != nil {
			return err
		}
	}
	return nil
}

// SetStaffRole changes an account's role.
func (r *Admin) SetStaffRole(ctx context.Context, q Querier, id uuid.UUID, roleID int64) error {
	tag, err := q.Exec(ctx, `
		update users set role_id = $2, updated_at = now() where id = $1`, id, roleID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// Roles lists the assignable roles.
func (r *Admin) Roles(ctx context.Context) ([]domain.Role, error) {
	rows, err := r.db.Query(ctx, `select id, name, permissions from roles order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Role, 0, 4)
	for rows.Next() {
		var role domain.Role
		var perms []string
		if err := rows.Scan(&role.ID, &role.Name, &perms); err != nil {
			return nil, err
		}
		role.Permissions = make([]domain.Permission, len(perms))
		for i, p := range perms {
			role.Permissions[i] = domain.Permission(p)
		}
		out = append(out, role)
	}
	return out, rows.Err()
}

// SetRolePermissions replaces a role's ten flags, which is the act the Warwick
// Role & Permission screen performed.
func (r *Admin) SetRolePermissions(ctx context.Context, q Querier, id int64, permissions []string) error {
	tag, err := q.Exec(ctx, `
		update roles set permissions = $2, updated_at = now() where id = $1`, id, permissions)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// RoleByID loads one role with its flags.
func (r *Admin) RoleByID(ctx context.Context, id int64) (domain.Role, error) {
	return RoleByIDQ(ctx, r.db, id, false)
}

// RoleByIDQ loads one role through q. With forUpdate it takes the row lock,
// so a role write's before-image, validation and update are one serialized
// unit inside the caller's transaction (S14) — never a second pool read.
func RoleByIDQ(ctx context.Context, q Querier, id int64, forUpdate bool) (domain.Role, error) {
	var role domain.Role
	var perms []string
	sql := `select id, name, permissions from roles where id = $1`
	if forUpdate {
		sql += " for update"
	}
	err := q.QueryRow(ctx, sql, id).Scan(&role.ID, &role.Name, &perms)
	if err != nil {
		return domain.Role{}, err
	}
	role.Permissions = make([]domain.Permission, len(perms))
	for i, p := range perms {
		role.Permissions[i] = domain.Permission(p)
	}
	return role, nil
}

// RoleByIDQ is RoleByIDQ as a repository method (see the package func).
func (r *Admin) RoleByIDQ(ctx context.Context, q Querier, id int64, forUpdate bool) (domain.Role, error) {
	return RoleByIDQ(ctx, q, id, forUpdate)
}

// RoleUserCountQ is RoleUserCount as a repository method.
func (r *Admin) RoleUserCountQ(ctx context.Context, q Querier, id int64) (int, error) {
	return RoleUserCountQ(ctx, q, id)
}

// AdministratorRoleCountQ is AdministratorRoleCount as a repository method.
func (r *Admin) AdministratorRoleCountQ(ctx context.Context, q Querier) (int, error) {
	return AdministratorRoleCountQ(ctx, q)
}

// LockRolesAdmin is LockRolesAdmin as a repository method.
func (r *Admin) LockRolesAdmin(ctx context.Context, q Querier) error {
	return LockRolesAdmin(ctx, q)
}

// StaffSessions lists the live sessions of one account, which the plan's session
// list needs so a person can see where they are signed in.
func (r *Admin) StaffSessions(ctx context.Context, userID uuid.UUID) ([]Session, error) {
	rows, err := r.db.Query(ctx, `
		select id, user_id, ip::text, coalesce(user_agent, ''), created_at, last_seen_at, expires_at
		from auth_sessions
		where user_id = $1 and expires_at > now()
		order by last_seen_at desc, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Session
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.UserID, &s.IP, &s.UserAgent, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RevokeSession ends one session other than the caller's own, so a person can
// sign out a browser they no longer have.
func (r *Admin) RevokeSession(ctx context.Context, userID uuid.UUID, sessionID string) (bool, error) {
	return r.RevokeSessionQ(ctx, r.db, userID, sessionID)
}

// RevokeSessionQ is RevokeSession inside the caller's transaction.
func (r *Admin) RevokeSessionQ(ctx context.Context, q Querier, userID uuid.UUID, sessionID string) (bool, error) {
	tag, err := q.Exec(ctx, `
		delete from auth_sessions where id = $1 and user_id = $2`, sessionID, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
