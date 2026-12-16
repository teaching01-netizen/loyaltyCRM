package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/store"
)

// adminAuditer is the Admin aggregates' transaction seam: audited
// transactions plus pool reads outside one. *store.Store satisfies it.
type adminAuditer interface {
	store.Querier
	Audited(ctx context.Context, fn func(q store.Querier) (*store.AuditSpec, error)) error
}

// Admin is the write surface a coordinator maintains, split by aggregate
// behind this facade: courses (with campaigns and enrolments), students,
// rewards and staff (accounts, roles, sessions) live in admin_courses.go,
// admin_students.go, admin_rewards.go and admin_staff.go. Every method
// validates here or in its aggregate, because the database constraints are
// the last line, not the first message. The facade keeps the exported
// method set httpapi and Importer call; behaviour is unchanged.
type Admin struct {
	Courses    *AdminCourses
	Students   *AdminStudents
	Rewards    *AdminRewards
	AdminStaff *AdminStaff
}

// NewAdmin wires the admin service over injected repositories: the
// transaction runner, the admin repository (shared by the aggregates), the
// student-session and user repositories, and the ledger -- which is how an
// enrolment pays its enrolment campaign (F2): enrolment and the award are
// one business act, split into two transactions so a refused award never
// un-enrols a student.
func NewAdmin(tx adminAuditer, admin *store.Admin, sessions *store.StudentSessions, users *store.Users, ledger *Ledger, phones *PhoneCrypto) *Admin {
	return &Admin{
		Courses:    &AdminCourses{tx: tx, repo: admin, ledger: ledger},
		Students:   &AdminStudents{tx: tx, repo: admin, sessions: sessions, phones: phones},
		Rewards:    &AdminRewards{tx: tx, repo: admin},
		AdminStaff: &AdminStaff{tx: tx, repo: admin, users: users},
	}
}

func (a *Admin) CreateCourse(ctx context.Context, d CourseDraft, actor domain.User) (int64, error) {
	return a.Courses.CreateCourse(ctx, d, actor)
}

func (a *Admin) UpdateCourse(ctx context.Context, id int64, d CourseDraft, actor domain.User) error {
	return a.Courses.UpdateCourse(ctx, id, d, actor)
}

func (a *Admin) SetCourseActive(ctx context.Context, id int64, active bool, actor domain.User) error {
	return a.Courses.SetCourseActive(ctx, id, active, actor)
}

func (a *Admin) Enroll(ctx context.Context, courseID int64, studentIDs []uuid.UUID, actor domain.User) (EnrollResult, error) {
	return a.Courses.Enroll(ctx, courseID, studentIDs, actor)
}

func (a *Admin) Unenroll(ctx context.Context, courseID int64, studentID uuid.UUID, actor domain.User) error {
	return a.Courses.Unenroll(ctx, courseID, studentID, actor)
}

func (a *Admin) EnrolledStudents(ctx context.Context, courseID int64) ([]domain.Student, error) {
	return a.Courses.EnrolledStudents(ctx, courseID)
}

func (a *Admin) CreateCampaign(ctx context.Context, d CampaignDraft, actor domain.User) (int64, error) {
	return a.Courses.CreateCampaign(ctx, d, actor)
}

func (a *Admin) UpdateCampaign(ctx context.Context, id int64, d CampaignDraft, actor domain.User) error {
	return a.Courses.UpdateCampaign(ctx, id, d, actor)
}

func (a *Admin) Campaigns(ctx context.Context, kind string) ([]domain.Campaign, error) {
	return a.Courses.Campaigns(ctx, kind)
}

func (a *Admin) Teachers(ctx context.Context) ([]TeacherOption, error) {
	return a.Courses.Teachers(ctx)
}

func (a *Admin) CourseCampaigns(ctx context.Context, courseID int64) (CourseCampaignLinks, error) {
	return a.Courses.CourseCampaigns(ctx, courseID)
}

func (a *Admin) CreateStudent(ctx context.Context, d StudentDraft, actor domain.User) (uuid.UUID, error) {
	return a.Students.CreateStudent(ctx, d, actor)
}

func (a *Admin) UpdateStudent(ctx context.Context, id uuid.UUID, d StudentDraft, actor domain.User) error {
	return a.Students.UpdateStudent(ctx, id, d, actor)
}

func (a *Admin) Terminate(ctx context.Context, id uuid.UUID, actor domain.User) error {
	return a.Students.Terminate(ctx, id, actor)
}

func (a *Admin) Reactivate(ctx context.Context, id uuid.UUID, actor domain.User) error {
	return a.Students.Reactivate(ctx, id, actor)
}

func (a *Admin) CreateReward(ctx context.Context, d RewardDraft, actor domain.User) (int64, error) {
	return a.Rewards.CreateReward(ctx, d, actor)
}

func (a *Admin) UpdateReward(ctx context.Context, id int64, d RewardDraft, actor domain.User) error {
	return a.Rewards.UpdateReward(ctx, id, d, actor)
}

func (a *Admin) Staff(ctx context.Context) ([]StaffView, error) {
	return a.AdminStaff.Staff(ctx)
}

func (a *Admin) Roles(ctx context.Context) ([]domain.Role, error) {
	return a.AdminStaff.Roles(ctx)
}

func (a *Admin) CreateStaff(ctx context.Context, email, fullName, password string, roleID int64, actor domain.User) (uuid.UUID, error) {
	return a.AdminStaff.CreateStaff(ctx, email, fullName, password, roleID, actor)
}

func (a *Admin) SetStaffActive(ctx context.Context, id uuid.UUID, active bool, actor domain.User) error {
	return a.AdminStaff.SetStaffActive(ctx, id, active, actor)
}

func (a *Admin) SetStaffRole(ctx context.Context, id uuid.UUID, roleID int64, actor domain.User) error {
	return a.AdminStaff.SetStaffRole(ctx, id, roleID, actor)
}

func (a *Admin) SetRolePermissions(ctx context.Context, id int64, permissions []domain.Permission, actor domain.User) (domain.Role, error) {
	return a.AdminStaff.SetRolePermissions(ctx, id, permissions, actor)
}

func (a *Admin) CreateRole(ctx context.Context, name string, permissions []domain.Permission, actor domain.User) (domain.Role, error) {
	return a.AdminStaff.CreateRole(ctx, name, permissions, actor)
}

func (a *Admin) DeleteRole(ctx context.Context, id int64, actor domain.User) error {
	return a.AdminStaff.DeleteRole(ctx, id, actor)
}

func (a *Admin) ResetStaffPassword(ctx context.Context, id uuid.UUID, password string, actor domain.User) error {
	return a.AdminStaff.ResetStaffPassword(ctx, id, password, actor)
}

func (a *Admin) AdminRevokeSession(ctx context.Context, userID uuid.UUID, sessionID string, actor domain.User) (bool, error) {
	return a.AdminStaff.AdminRevokeSession(ctx, userID, sessionID, actor)
}

func (a *Admin) AdminRevokeAllSessions(ctx context.Context, userID uuid.UUID, keepStoredID string, actor domain.User) error {
	return a.AdminStaff.AdminRevokeAllSessions(ctx, userID, keepStoredID, actor)
}

func (a *Admin) MySessions(ctx context.Context, userID uuid.UUID) ([]SessionView, error) {
	return a.AdminStaff.MySessions(ctx, userID)
}

func (a *Admin) RevokeSession(ctx context.Context, userID uuid.UUID, sessionID string) (bool, error) {
	return a.AdminStaff.RevokeSession(ctx, userID, sessionID)
}
