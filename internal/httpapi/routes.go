package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/warwick/checkin/internal/domain"
)

// route is one line of the table the router is built from. Routes as data
// rather than as a sequence of calls buys two things: a duplicate is caught when
// the router is built, and a test can walk the table instead of guessing what
// the router registered.
type route struct {
	method  string
	pattern string
	handler http.HandlerFunc
	// permission is empty when the group's own middleware is the whole gate.
	permission domain.Permission
}

// mount registers one group's routes.
//
// chi silently replaces a handler registered twice on the same method and
// pattern: the second registration wins, including its permission, and nothing
// fails. That is a permission bug that reads as a table of routes, so it panics
// here instead, where a test building the router finds it.
func mount(r chi.Router, routes []route) {
	seen := make(map[string]struct{}, len(routes))
	for _, ro := range routes {
		key := ro.method + " " + ro.pattern
		if _, dup := seen[key]; dup {
			panic("httpapi: route registered twice: " + key)
		}
		seen[key] = struct{}{}

		h := http.Handler(ro.handler)
		if ro.permission != "" {
			h = permission(ro.permission)(h)
		}
		if d, ok := deadlineForPattern(ro.pattern); ok {
			h = withDeadline(d)(h)
		}
		r.Method(ro.method, ro.pattern, h)
	}
}

// healthRoutes need no session and sit outside the timeout.
func (s *Server) healthRoutes() []route {
	return []route{
		{http.MethodGet, "/healthz", s.handleHealth, ""},
		{http.MethodGet, "/readyz", s.handleReady, ""},
	}
}

// mediaRoutes serve uploaded images. They are public: a course or reward
// image is display material shown to students too, and its id is an
// unguessable UUID. Uploads live in the staff group below.
func (s *Server) mediaRoutes() []route {
	return []route{
		{http.MethodGet, "/media/{mediaID}", s.handleGetMedia, ""},
	}
}

// authRoutes are the staff door. Login is throttled inside the service.
func (s *Server) authRoutes() []route {
	return []route{
		{http.MethodPost, "/auth/login", s.handleLogin, ""},
	}
}

// authSessionRoutes read or end the session they arrive with.
func (s *Server) authSessionRoutes() []route {
	return []route{
		{http.MethodPost, "/auth/logout", s.handleLogout, ""},
		{http.MethodGet, "/auth/me", s.handleMe, ""},
		// Self-service: the caller proves the current password in the
		// service. This is also the one door a must-change session may use.
		{http.MethodPost, "/auth/password/change", s.handlePasswordChange, ""},
	}
}

// studentLoginRoutes are a student's own door, at home rather than in a room.
func (s *Server) studentLoginRoutes() []route {
	return []route{
		{http.MethodPost, "/login", s.handleStudentLogin, ""},
		{http.MethodPost, "/logout", s.handleStudentSignOut, ""},
	}
}

// studentRoutes are a signed-in student's own home and the rewards they can
// reach; check-in itself is scan-only, through the token routes.
func (s *Server) studentRoutes() []route {
	return []route{
		{http.MethodGet, "/me", s.handleStudentHome, ""},
		{http.MethodGet, "/courses/{courseId}", s.handleStudentCourseDetail, ""},
		{http.MethodGet, "/rewards", s.handleStudentCatalogue, ""},
		{http.MethodPost, "/redeem", s.handleStudentRedeem, ""},
		{http.MethodDelete, "/redemptions/{redemptionID}", s.handleStudentCancel, ""},
		{http.MethodGet, "/bag", s.handleStudentBag, ""},
		// Own login devices (SEC-002): full-login only (this group already
		// requires a full login session, so scan capabilities cannot list
		// or revoke devices).
		{http.MethodGet, "/devices", s.handleStudentDevices, ""},
		{http.MethodDelete, "/devices/{sessionID}", s.handleStudentRevokeDevice, ""},
	}
}

// checkInPublicRoutes are public: the QR token is the capability.
func (s *Server) checkInPublicRoutes() []route {
	return []route{
		{http.MethodGet, "/", s.handleCheckInInfo, ""},
		{http.MethodPost, "/", s.handleCheckIn, ""},
		{http.MethodPost, "/identify", s.handleIdentify, ""},
	}
}

// checkInStudentRoutes need the short student session that identify issues.
func (s *Server) checkInStudentRoutes() []route {
	return []route{
		{http.MethodPost, "/scan", s.handleStudentCheckIn, ""},
		{http.MethodGet, "/rewards", s.handleStudentRewards, ""},
		{http.MethodPost, "/redeem", requireStudentLogin(http.HandlerFunc(s.handleStudentRedeem)).ServeHTTP, ""},
		{http.MethodDelete, "/redemptions/{redemptionID}", requireStudentLogin(http.HandlerFunc(s.handleStudentCancel)).ServeHTTP, ""},
		{http.MethodGet, "/me", s.handleStudentMe, ""},
		{http.MethodPost, "/signout", s.handleStudentSignOut, ""},
	}
}

// staffRoutes need a staff session and the CSRF token, both applied by the
// group this table is mounted in.
//
// The permission on a route is the one the screen behind it is reached by. The
// campaign award sheet is a campaign row action, which is why it takes
// PermCampaign and not PermPoint: a teacher who may edit campaigns may give
// their points.
func (s *Server) staffRoutes() []route {
	return []route{
		{http.MethodGet, "/courses", s.handleCourses, ""},
		{http.MethodGet, "/courses/{courseID}", s.handleCourse, ""},
		{http.MethodGet, "/courses/{courseID}/campaigns", s.handleCourseCampaigns, domain.PermCourse},
		{http.MethodGet, "/teachers", s.handleTeachers, domain.PermCourse},

		{http.MethodPost, "/courses", s.handleCreateCourse, domain.PermCourse},
		{http.MethodPut, "/courses/{courseID}", s.handleUpdateCourse, domain.PermCourse},
		{http.MethodPatch, "/courses/{courseID}", s.handleToggleCourse, domain.PermCourse},
		{http.MethodGet, "/courses/{courseID}/enrollments", s.handleEnrollments, domain.PermCourse},
		{http.MethodPost, "/courses/{courseID}/enrollments", s.handleEnroll, domain.PermCourse},
		{http.MethodDelete, "/courses/{courseID}/enrollments/{studentID}", s.handleUnenroll, domain.PermCourse},

		{http.MethodGet, "/campaigns", s.handleCampaigns, domain.PermCampaign},
		{http.MethodPost, "/campaigns", s.handleCreateCampaign, domain.PermCampaign},
		{http.MethodPut, "/campaigns/{campaignID}", s.handleUpdateCampaign, domain.PermCampaign},
		{http.MethodPost, "/campaigns/{campaignID}/awards", s.handleCampaignAwards, domain.PermCampaign},
		{http.MethodGet, "/campaigns/{campaignID}/recipients", s.handleCampaignRecipients, domain.PermCampaign},

		{http.MethodPost, "/students", s.handleCreateStudent, domain.PermStudent},
		{http.MethodPut, "/students/{studentID}", s.handleUpdateStudent, domain.PermStudent},
		{http.MethodPost, "/students/{studentID}/terminate", s.handleTerminateStudent, domain.PermStudent},
		{http.MethodPost, "/students/{studentID}/reactivate", s.handleReactivateStudent, domain.PermStudent},

		{http.MethodGet, "/staff", s.handleStaff, domain.PermAdministrator},
		{http.MethodPost, "/staff", s.handleCreateStaff, domain.PermAdministrator},
		{http.MethodPatch, "/staff/{userID}", s.handlePatchStaff, domain.PermAdministrator},
		// Administrator session control: list any user's sessions and
		// terminate one or all of them.
		{http.MethodGet, "/staff/{userID}/sessions", s.handleStaffSessions, domain.PermAdministrator},
		{http.MethodDelete, "/staff/{userID}/sessions", s.handleAdminRevokeAllSessions, domain.PermAdministrator},
		{http.MethodDelete, "/staff/{userID}/sessions/{sessionID}", s.handleAdminRevokeSession, domain.PermAdministrator},

		{http.MethodGet, "/roles", s.handleRoles, domain.PermRolePermission},
		{http.MethodPost, "/roles", s.handleCreateRole, domain.PermRolePermission},
		{http.MethodPut, "/roles/{roleID}", s.handleUpdateRole, domain.PermRolePermission},
		{http.MethodDelete, "/roles/{roleID}", s.handleDeleteRole, domain.PermRolePermission},

		// Uploaded course/reward images. The handler itself checks the
		// course-or-reward permission, because either catalogue may upload.
		{http.MethodPost, "/media", s.handleUploadMedia, ""},

		// Global points surfaces.
		{http.MethodGet, "/points/movement", s.handleMovement, domain.PermPoint},
		{http.MethodGet, "/points/movement.csv", s.handleMovementCSV, domain.PermPoint},
		{http.MethodGet, "/points/balances", s.handleBalances, domain.PermPoint},
		{http.MethodGet, "/points/balances.csv", s.handleBalancesCSV, domain.PermPoint},
		{http.MethodGet, "/points/presets", s.handlePresets, domain.PermPoint},
		{http.MethodGet, "/points/presets/import-template", s.handleAdjustmentImportTemplate, domain.PermPoint},
		{http.MethodPost, "/points/presets", s.handleCreatePreset, domain.PermPoint},
		{http.MethodDelete, "/points/presets/{presetID}", s.handleDeletePreset, domain.PermPoint},
		{http.MethodPost, "/points/presets/{presetID}/adjustments/import", s.handleBulkAdjustImport, domain.PermPoint},

		// Spreadsheet imports and their templates. The template handler
		// checks the same permission per kind that its import route carries.
		{http.MethodGet, "/templates/{kind}", s.handleTemplate, ""},
		{http.MethodPost, "/imports/students", s.handleImportStudents, domain.PermStudent},
		{http.MethodPost, "/imports/enrollments", s.handleImportEnrollments, domain.PermCourse},
		{http.MethodPost, "/imports/campaigns", s.handleImportCampaigns, domain.PermCampaign},
		{http.MethodPost, "/imports/courses", s.handleImportCourses, domain.PermCourse},
		{http.MethodPost, "/imports/campaign-awards", s.handleImportCampaignAwards, domain.PermCampaign},

		// Migration & Sync page (doc 09): bundle export/upload and legacy
		// sync jobs. Administrator-only, like the staff and audit surfaces:
		// a bundle carries student phones and password hashes.
		{http.MethodPost, "/migration/export", s.handleMigrationExport, domain.PermAdministrator},
		{http.MethodPost, "/migration/upload", s.handleMigrationUpload, domain.PermAdministrator},
		{http.MethodPost, "/migration/upload/{uploadID}/apply", s.handleMigrationApply, domain.PermAdministrator},
		{http.MethodPost, "/migration/sync", s.handleMigrationSyncStart, domain.PermAdministrator},
		{http.MethodGet, "/migration/schedule", s.handleMigrationSchedule, domain.PermAdministrator},
		{http.MethodPost, "/migration/schedule", s.handleMigrationSaveSchedule, domain.PermAdministrator},
		{http.MethodPost, "/migration/connection", s.handleMigrationTestConnection, domain.PermAdministrator},
		{http.MethodPost, "/migration/sync/{jobID}/cancel", s.handleMigrationCancelSync, domain.PermAdministrator},
		{http.MethodPost, "/migration/full-sync/{jobID}/review", s.handleFullReview, domain.PermAdministrator},
		{http.MethodPost, "/migration/full-sync/{jobID}/apply", s.handleFullApply, domain.PermAdministrator},
		{http.MethodPost, "/migration/full-sync", s.handleMigrationFullSyncStart, domain.PermAdministrator},
		{http.MethodGet, "/migration/sync/{jobID}", s.handleMigrationSyncJob, domain.PermAdministrator},
		{http.MethodPost, "/migration/sync/{jobID}/apply", s.handleMigrationSyncApply, domain.PermAdministrator},
		{http.MethodGet, "/migration/jobs", s.handleMigrationJobs, domain.PermAdministrator},

		// The audit log names who did what, which is not a teacher's business.
		{http.MethodGet, "/audit", s.handleAudit, domain.PermAdministrator},
		{http.MethodGet, "/audit/actions", s.handleAuditActions, domain.PermAdministrator},

		// A person's own sessions, and nothing else's.
		{http.MethodGet, "/account/sessions", s.handleMySessions, ""},
		{http.MethodDelete, "/account/sessions/{sessionID}", s.handleRevokeMySession, ""},

		// The classroom surface is PermClassAttendance, not merely a staff
		// session (SEC-001): a home-only account must not open rooms,
		// award or correct points, or read roster streams. The room and
		// ledger services repeat the check as a backstop.
		{http.MethodGet, "/sessions/{sessionID}", s.handleRoom, domain.PermClassAttendance},
		{http.MethodPost, "/sessions/{sessionID}/open", s.handleOpenRoom, domain.PermClassAttendance},
		{http.MethodPost, "/sessions/{sessionID}/close", s.handleCloseRoom, domain.PermClassAttendance},
		{http.MethodPost, "/sessions/{sessionID}/qr/rotate", s.handleRotateQR, domain.PermClassAttendance},
		{http.MethodPost, "/sessions/{sessionID}/qr/pause", s.handlePauseQR, domain.PermClassAttendance},
		{http.MethodPost, "/sessions/{sessionID}/qr/restart", s.handleRestartQR, domain.PermClassAttendance},
		{http.MethodGet, "/sessions/{sessionID}/stream", s.handleStream, domain.PermClassAttendance},

		{http.MethodPost, "/sessions/{sessionID}/awards", s.handleAward, domain.PermClassAttendance},
		{http.MethodPost, "/awards/{entryID}/correct", s.handleCorrect, domain.PermClassAttendance},

		{http.MethodGet, "/sessions/{sessionID}/absences", s.handleAbsences, domain.PermClassAttendance},
		{http.MethodGet, "/sessions/{sessionID}/absences.csv", s.handleAbsencesCSV, domain.PermClassAttendance},
		{http.MethodPost, "/sessions/{sessionID}/checkins/manual", s.handleManualCheckIn, domain.PermClassAttendance},
		{http.MethodDelete, "/sessions/{sessionID}/checkins/{studentID}", s.handleUndoManualCheckIn, domain.PermClassAttendance},
		{http.MethodPut, "/sessions/{sessionID}/absences/{studentID}", s.handleNoteAbsence, domain.PermClassAttendance},

		{http.MethodGet, "/students", s.handleStudents, ""},
		{http.MethodGet, "/students/{studentID}/ledger", s.handleLedger, domain.PermPoint},
		{http.MethodGet, "/students/{studentID}/ledger.csv", s.handleLedgerCSV, domain.PermPoint},
		{http.MethodPost, "/students/{studentID}/adjustments", s.handleAdjustment, domain.PermPoint},

		{http.MethodGet, "/rewards", s.handleRewards, domain.PermReward},
		{http.MethodPost, "/rewards", s.handleCreateReward, domain.PermReward},
		{http.MethodPut, "/rewards/{rewardID}", s.handleUpdateReward, domain.PermReward},

		{http.MethodGet, "/redemptions", s.handleRedemptions, domain.PermRedemption},
		{http.MethodGet, "/redemptions.csv", s.handleRedemptionsCSV, domain.PermRedemption},
		{http.MethodPost, "/redemptions/deliver", s.handleDeliver, domain.PermRedemption},
		{http.MethodPost, "/redemptions/{redemptionID}/reject", s.handleReject, domain.PermRedemption},
	}
}
