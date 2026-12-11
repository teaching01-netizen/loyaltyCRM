package httpapi

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// Golden wire payloads. These pin the exact JSON bytes (keys, field order,
// omitempty and null conventions) of every wire payload type, populated and
// zero. The key-contract test in wire_test.go cannot see omitempty drift or
// field-order drift; these expectations are the guard for the wire uncloning:
// they must pass unchanged (same expected strings) before and after each
// clone is deleted and its service/domain twin tagged.

func goldenMarshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	return string(b)
}

func i64p(v int64) *int64          { return &v }
func i32p(v int32) *int32          { return &v }
func timep(v time.Time) *time.Time { return &v }

const (
	gz  = `"00000000-0000-0000-0000-000000000000"`
	gt0 = `"0001-01-01T00:00:00Z"`
)

func TestWireGoldenZeroValues(t *testing.T) {
	campaignZero := `{"campaign_id":0,"name":"","kind":"","points":0,"is_active":false}`
	studentRowZero := `{"student_id":` + gz + `,"wcode":"","full_name":"","nickname":"","school":"","balance":0}`
	sessionZero := `{"session_id":0,"course_id":0,"seq":0,"name":"","status":"","enrolled":0,"checked_in":0,"campaign":` + campaignZero + `}`
	qrZero := `{"rotation":0,"svg":"","token":"","issued_at":` + gt0 + `,"expires_at":` + gt0 + `,"rotations_remaining":0,"cycle_exhausted":false}`
	redemptionRewardZero := `{"reward_id":0,"name":""}`
	progressZero := `{"attended":0,"held":0,"points_earned":0,"upcoming":0}`
	detailCourseZero := `{"course_id":0,"course_name":"","teacher_name":"","starts_on":"","ends_on":"","detail":"","image_url":""}`

	cases := []struct {
		name    string
		payload any
		want    string
	}{
		{"healthResponse", healthResponse{}, `{"status":"","uptime_s":0}`},
		{"readyResponse", readyResponse{}, `{"status":"","database":""}`},
		{"meResponse", meResponse{}, `{"user_id":` + gz + `,"email":"","full_name":"","role":"","csrf_token":"","permissions":null}`},
		{"auditRow", auditRow{}, `{"entry_id":0,"actor_id":null,"actor_name":"","action":"","entity":"","entity_id":"","before":null,"after":null,"at":` + gt0 + `}`},
		{"auditListResponse", auditListResponse{}, `{"entries":null,"next_cursor":null}`},
		{"auditActionsResponse", auditActionsResponse{}, `{"actions":null}`},
		{"roleResponse", roleResponse{}, `{"role_id":0,"name":"","permissions":null}`},
		{"roleListResponse", roleListResponse{}, `{"roles":null,"all_permissions":null}`},
		{"staffRow", staffRow{}, `{"user_id":` + gz + `,"email":"","full_name":"","role_id":0,"role":"","permissions":null,"is_active":false,"created_at":` + gt0 + `}`},
		{"staffListResponse", staffListResponse{}, `{"staff":null,"roles":null}`},
		{"sessionRow", sessionRow{}, `{"session_id":"","ip":"","user_agent":"","created_at":` + gt0 + `,"last_seen_at":` + gt0 + `,"expires_at":` + gt0 + `,"this_session":false}`},
		{"mySessionsResponse", mySessionsResponse{}, `{"sessions":null}`},
		{"sessionResponse", sessionResponse{}, sessionZero},
		{"campaignResponse", campaignResponse{}, campaignZero},
		{"courseResponse", courseResponse{}, `{"course_id":0,"name":"","cycle_start":"","cycle_end":"","cycle_state":"","enrolled":0,"is_active":false}`},
		{"teacherRow", teacherRow{}, `{"user_id":` + gz + `,"full_name":""}`},
		{"teacherListResponse", teacherListResponse{}, `{"teachers":null}`},
		{"courseCampaignsResponse", courseCampaignsResponse{}, `{"other_campaign_ids":null}`},
		{"courseListResponse", courseListResponse{}, `{"courses":null,"total":0,"truncated":false}`},
		{"courseDetailResponse", courseDetailResponse{}, `{"course_id":0,"name":"","detail":"","image_url":"","cycle_start":"","cycle_end":"","cycle_state":"","teacher":"","enrolled":0,"limit_participation_points":null,"sessions":null}`},
		{"migrationEntityCount", migrationEntityCount{}, `{"entity":"","total":0,"new_count":0,"changed_count":0,"conflict_count":0,"quarantined_count":0}`},
		{"migrationQuarantineRow", migrationQuarantineRow{}, `{"entity":"","key":"","reason":""}`},
		{"harvestStatsBody", harvestStatsBody{}, `{"requests":0,"retries":0,"cache_hits":0,"details_fetched":0,"media_fetched":0,"media_cache_hits":0,"deleted_keys":0,"elapsed_seconds":0}`},
		{"migrationReportBody", migrationReportBody{}, `{"entities":null,"quarantine":null}`},
		{"migrationUploadResponse", migrationUploadResponse{}, `{"upload_id":"","entities":null,"quarantine":null}`},
		{"migrationApplyEntity", migrationApplyEntity{}, `{"entity":"","applied":0,"failed":false}`},
		{"migrationApplyResponse", migrationApplyResponse{}, `{"batch_id":0,"entities":null,"failures":null}`},
		{"syncStartResponse", syncStartResponse{}, `{"job_id":0,"status":""}`},
		{"syncJobResponse", syncJobResponse{}, `{"job_id":0,"kind":"","status":"","stage":"","started_at":` + gt0 + `,"finished_at":null,"error":"","report":null}`},
		{"migrationJobRow", migrationJobRow{}, `{"kind":"","id":0,"status":"","actor_name":"","at":` + gt0 + `,"summary":""}`},
		{"migrationJobsResponse", migrationJobsResponse{}, `{"jobs":null,"sync_configured":false,"rebuild_configured":false}`},
		{"awardResponse", awardResponse{}, `{"student_id":` + gz + `,"points":0,"balance":0}`},
		{"balanceResponse", balanceResponse{}, `{"balance":0}`},
		{"ledgerRow", ledgerRow{}, `{"entry_id":0,"student_id":` + gz + `,"points":0,"origin":"","description":"","at":` + gt0 + `}`},
		{"ledgerResponse", ledgerResponse{}, `{"student_id":` + gz + `,"wcode":"","full_name":"","balance":0,"month":"","months":null,"entries":null,"total":0}`},
		{"movementRow", movementRow{}, `{"entry_id":0,"student_id":` + gz + `,"wcode":"","full_name":"","points":0,"origin":"","campaign_id":null,"campaign_name":"","course_id":null,"course_name":"","description":"","adjusted":false,"actor_name":"","created_at":` + gt0 + `}`},
		{"movementListResponse", movementListResponse{}, `{"entries":null,"next_cursor":null}`},
		{"presetRow", presetRow{}, `{"preset_id":0,"reason":"","points":0,"is_active":false,"created_at":""}`},
		{"presetListResponse", presetListResponse{}, `{"presets":null}`},
		{"rewardRow", rewardRow{}, `{"reward_id":0,"name":"","description":"","points":0,"image_url":"","starts_on":"","ends_on":"","is_active":false,"ordering":0,"redeemed":0,"state":""}`},
		{"rewardListResponse", rewardListResponse{}, `{"rewards":null}`},
		{"redemptionStudent", redemptionStudent{}, `{"student_id":` + gz + `,"wcode":"","full_name":""}`},
		{"redemptionReward", redemptionReward{}, redemptionRewardZero},
		{"redemptionRow", redemptionRow{}, `{"redemption_id":0,"at":` + gt0 + `,"student":{"student_id":` + gz + `,"wcode":"","full_name":""},"reward":` + redemptionRewardZero + `,"points":0,"status":"","age_hours":0,"reason":""}`},
		{"redemptionListResponse", redemptionListResponse{}, `{"redemptions":null,"next_cursor":null}`},
		{"bulkFailure", bulkFailure{}, `{"id":"","code":"","detail":""}`},
		{"deliverResponse", deliverResponse{}, `{"delivered":null,"failed":null}`},
		{"campaignAwardResponse", campaignAwardResponse{}, `{"awarded":null,"failed":null}`},
		{"createdCourse", createdCourse{}, `{"course_id":0}`},
		{"createdCampaign", createdCampaign{}, `{"campaign_id":0}`},
		{"createdStudent", createdStudent{}, `{"student_id":` + gz + `}`},
		{"createdReward", createdReward{}, `{"reward_id":0}`},
		{"createdStaff", createdStaff{}, `{"user_id":` + gz + `}`},
		{"enrolledResponse", enrolledResponse{}, `{"added":0,"awarded":0,"award_failures":null}`},
		{"qrResponse", qrResponse{}, qrZero},
		{"rosterResponse", rosterResponse{}, `{"student_id":` + gz + `,"wcode":"","full_name":"","checked_in":false,"points_awarded":0,"can_award":false}`},
		{"roomResponse", roomResponse{}, `{"session":` + sessionZero + `,"qr":` + qrZero + `,"roster":null}`},
		{"absenceRow", absenceRow{}, `{"student_id":` + gz + `,"wcode":"","full_name":""}`},
		{"absenceListResponse", absenceListResponse{}, `{"session_id":0,"enrolled":0,"checked_in":0,"attendance_rate":0,"absent":null}`},
		{"studentRewardRow", studentRewardRow{}, `{"reward_id":0,"name":"","description":"","image_url":"","points":0,"ends_on":"","redeemed":false,"insufficient_point":false}`},
		{"catalogueResponse", catalogueResponse{}, `{"balance":0,"rewards":null}`},
		{"redeemedResponse", redeemedResponse{}, `{"redemption_id":0,"points":0,"balance":0}`},
		{"bagRow", bagRow{}, `{"redemption_id":0,"reward":` + redemptionRewardZero + `,"points":0,"status":"","at":` + gt0 + `,"reason":""}`},
		{"sessionStateRow", sessionStateRow{}, `{"session_id":0,"session_name":"","course_id":0,"course_name":"","checked_in":false,"points_earned":0}`},
		{"profileResponse", profileResponse{}, `{"student":` + studentRowZero + `,"months":null,"month":"","entries":null,"bag":null,"you":null}`},
		{"classRow", classRow{}, `{"session_id":0,"session_name":"","course_id":0,"course_name":"","status":"","points":0,"checked_in":false,"points_earned":0}`},
		{"homeResponse", homeResponse{}, `{"student":` + studentRowZero + `,"classes":null,"courses":null}`},
		{"homeCourseRow", homeCourseRow{}, `{"course_id":0,"course_name":"","teacher_name":"","starts_on":"","ends_on":"","attended":0,"held":0,"upcoming":0,"points_earned":0,"attendance":null,"next":null}`},
		{"homeAttendanceRow", homeAttendanceRow{}, `{"seq":0,"state":""}`},
		{"homeNextRow", homeNextRow{}, `{"session_id":0,"seq":0,"session_name":"","points":0,"status":"","checked_in":false}`},
		{"studentCourseProgressRow", studentCourseProgressRow{}, progressZero},
		{"studentCourseDetailCourseRow", studentCourseDetailCourseRow{}, detailCourseZero},
		{"studentCourseDetailSessionRow", studentCourseDetailSessionRow{}, `{"session_id":0,"seq":0,"session_name":"","status":"","points":0,"checked_in":false,"points_earned":0}`},
		{"studentCourseDetailResponse", studentCourseDetailResponse{}, `{"course":` + detailCourseZero + `,"progress":` + progressZero + `,"sessions":null}`},
		{"checkInInfoResponse", checkInInfoResponse{}, `{"valid":false,"course_name":"","session_name":"","expires_at":` + gt0 + `,"student":null}`},
		{"checkInPoints", checkInPoints{}, `{"awarded":0,"balance":0,"campaign_name":""}`},
		{"publicCheckInResponse", publicCheckInResponse{}, `{"checked_in":false,"already":false,"student":{"wcode":"","full_name":""},"points":null}`},
		{"campaignListResponse", campaignListResponse{}, `{"campaigns":null}`},
		{"studentResponse", studentResponse{}, `{"student_id":` + gz + `,"wcode":"","full_name":"","is_active":false,"balance":0}`},
		{"studentListResponse", studentListResponse{}, `{"students":null}`},
		{"studentRow", studentRow{}, studentRowZero},
		{"checkInStudent", checkInStudent{}, `{"wcode":"","full_name":""}`},
		{"mediaResponse", mediaResponse{}, `{"id":` + gz + `,"url":"","content_type":"","byte_size":0}`},
		{"problem", problem{}, `{"type":"","title":"","status":0,"code":"","detail":""}`},
		{"service.QRPayload", service.QRPayload{}, qrZero},
		{"service.EntityDiffView", service.EntityDiffView{}, `{"entity":"","total":0,"new_count":0,"changed_count":0,"conflict_count":0,"quarantined_count":0}`},
		{"service.QuarantineView", service.QuarantineView{}, `{"entity":"","key":"","reason":""}`},
		{"service.HarvestStatsView", service.HarvestStatsView{}, `{"requests":0,"retries":0,"cache_hits":0,"details_fetched":0,"media_fetched":0,"media_cache_hits":0,"deleted_keys":0,"elapsed_seconds":0}`},
		{"service.SyncReportView", service.SyncReportView{}, `{"entities":null,"quarantine":null}`},
		{"service.UploadReportView", service.UploadReportView{}, `{"upload_id":"","entities":null,"quarantine":null}`},
		{"service.ApplyEntityView", service.ApplyEntityView{}, `{"entity":"","applied":0,"failed":false}`},
		{"service.ApplyResultView", service.ApplyResultView{}, `{"batch_id":0,"entities":null,"failures":null}`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := goldenMarshal(t, c.payload); got != c.want {
				t.Errorf("%s zero:\n got %s\nwant %s", c.name, got, c.want)
			}
		})
	}
}

func TestWireGoldenPopulatedValues(t *testing.T) {
	uid := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	uid2 := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	t1 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	t2 := time.Date(2026, 1, 2, 4, 4, 5, 0, time.UTC)
	u1 := `"11111111-1111-1111-1111-111111111111"`
	ts1 := `"2026-01-02T03:04:05Z"`
	ts2 := `"2026-01-02T04:04:05Z"`

	campJSON := `{"campaign_id":7,"code":"ATT","name":"Attend","kind":"attendance","points":5,"limit_per_student":3,"is_active":true}`
	roleJSON := `{"role_id":3,"name":"Teacher","permissions":["home"]}`
	sessionJSON := `{"session_id":11,"course_id":12,"seq":2,"name":"S","status":"live","starts_at":` + ts1 + `,"ends_at":` + ts2 + `,"enrolled":30,"checked_in":10,"campaign":` + campJSON + `,"limit_participation_points":5}`
	courseJSON := `{"course_id":1,"name":"Math","detail":"D","image_url":"/i.png","cycle_start":"2026-01-01","cycle_end":"2026-03-01","cycle_state":"in_cycle","enrolled":20,"is_active":true,"teacher":"T","teacher_id":` + u1 + `,"live_session_id":9,"next_session_id":10,"limit_participation_points":4}`
	teacherJSON := `{"user_id":` + u1 + `,"full_name":"Teach"}`
	entityCountJSON := `{"entity":"students","total":10,"new_count":1,"changed_count":2,"conflict_count":3,"quarantined_count":4}`
	quarantineJSON := `{"entity":"students","key":"k1","reason":"bad"}`
	harvestJSON := `{"requests":1,"retries":2,"cache_hits":3,"details_fetched":4,"media_fetched":5,"media_cache_hits":6,"deleted_keys":7,"elapsed_seconds":8}`
	reportJSON := `{"entities":[` + entityCountJSON + `],"quarantine":[` + quarantineJSON + `],"summary":"sum","harvest":` + harvestJSON + `}`
	applyEntityJSON := `{"entity":"students","applied":12,"failed":true}`
	jobRowJSON := `{"kind":"sync","id":8,"status":"completed","actor_name":"Act","at":` + ts1 + `,"summary":"sum"}`
	ledgerJSON := `{"entry_id":1,"student_id":` + u1 + `,"points":5,"origin":"class","campaign_id":7,"campaign_name":"Camp","course_id":2,"course_name":"Math","session_id":3,"reward_id":4,"redemption_id":5,"reward_name":"R","description":"desc","corrects_entry_id":6,"actor_id":` + u1 + `,"actor_name":"Act","at":` + ts1 + `}`
	movementJSON := `{"entry_id":1,"student_id":` + u1 + `,"wcode":"W1","full_name":"Stu","points":5,"origin":"class","campaign_id":7,"campaign_name":"Camp","course_id":2,"course_name":"Math","description":"d","adjusted":true,"actor_name":"Act","created_at":` + ts1 + `}`
	presetJSON := `{"preset_id":1,"reason":"r","points":5,"is_active":true,"created_at":"2026-01-02"}`
	rewardJSON := `{"reward_id":1,"name":"R","description":"D","points":100,"image_url":"/r.png","starts_on":"2026-01-01","ends_on":"2026-12-31","is_active":true,"ordering":2,"redeemed":3,"state":"live"}`
	redemptionStudentJSON := `{"student_id":` + u1 + `,"wcode":"W1","full_name":"Stu"}`
	redemptionRewardJSON := `{"reward_id":1,"name":"R","image_url":"/r.png"}`
	redemptionJSON := `{"redemption_id":1,"at":` + ts1 + `,"student":` + redemptionStudentJSON + `,"reward":` + redemptionRewardJSON + `,"points":100,"status":"awaiting","age_hours":5,"reason":"why"}`
	bulkJSON := `{"id":"x1","code":"not_found","detail":"gone"}`
	qrJSON := `{"rotation":3,"svg":"svg-body","token":"tok","issued_at":` + ts1 + `,"expires_at":` + ts2 + `,"rotations_remaining":4,"cycle_exhausted":true}`
	rosterJSON := `{"student_id":` + u1 + `,"wcode":"W1","full_name":"Stu","nickname":"Nick","school":"School","avatar_url":"/a.png","checked_in":true,"checked_in_at":` + ts1 + `,"checkin_source":"qr","added_by":"Act","points_awarded":5,"can_award":true}`
	absenceJSON := `{"student_id":` + u1 + `,"wcode":"W1","full_name":"Stu","school":"School","note":"n","note_by":"Act","noted_at":` + ts1 + `}`
	studentRewardJSON := `{"reward_id":1,"name":"R","description":"D","image_url":"/r.png","points":100,"ends_on":"2026-12-31","redeemed":true,"insufficient_point":false}`
	bagJSON := `{"redemption_id":1,"reward":` + redemptionRewardJSON + `,"points":100,"status":"awaiting","at":` + ts1 + `,"reason":"why"}`
	sessionStateJSON := `{"session_id":11,"session_name":"S1","course_id":12,"course_name":"Math","checked_in":true,"checked_in_at":` + ts1 + `,"source":"qr","points_earned":5}`
	studentRowJSON := `{"student_id":` + u1 + `,"wcode":"W1","full_name":"Stu","nickname":"Nick","school":"School","balance":90}`
	classJSON := `{"session_id":11,"session_name":"S1","course_id":12,"course_name":"Math","status":"live","starts_at":` + ts1 + `,"points":5,"checked_in":true,"points_earned":5}`
	attendanceJSON := `{"seq":1,"state":"attended"}`
	nextJSON := `{"session_id":11,"seq":2,"session_name":"S2","starts_at":` + ts1 + `,"points":5,"status":"scheduled","checked_in":false}`
	homeCourseJSON := `{"course_id":12,"course_name":"Math","teacher_name":"T","starts_on":"2026-01-01","ends_on":"2026-03-01","attended":3,"held":4,"upcoming":5,"points_earned":15,"attendance":[` + attendanceJSON + `],"next":` + nextJSON + `}`
	progressJSON := `{"attended":3,"held":4,"points_earned":15,"upcoming":5}`
	detailCourseJSON := `{"course_id":12,"course_name":"Math","teacher_name":"T","starts_on":"2026-01-01","ends_on":"2026-03-01","detail":"D","image_url":"/i.png"}`
	detailSessionJSON := `{"session_id":11,"seq":1,"session_name":"S1","status":"closed","starts_at":` + ts1 + `,"ends_at":` + ts2 + `,"points":5,"checked_in":true,"points_earned":5}`
	checkInPointsJSON := `{"awarded":5,"balance":90,"campaign_name":"Camp"}`
	studentRespJSON := `{"student_id":` + u1 + `,"wcode":"W1","full_name":"Stu","first_name_en":"Stu","last_name_en":"L","nickname":"Nick","school":"School","avatar_url":"/a.png","phone":"111","parent_phone":"222","is_active":true,"balance":90}`
	auditJSON := `{"entry_id":9,"actor_id":` + u1 + `,"actor_name":"Act","action":"x","entity":"user","entity_id":"e1","before":{"a":1},"after":{"x":true},"at":` + ts1 + `}`
	staffJSON := `{"user_id":` + u1 + `,"email":"a@b.c","full_name":"A","role_id":3,"role":"Teacher","permissions":["home"],"is_active":true,"created_at":` + ts1 + `}`
	sessionRowJSON := `{"session_id":"s1","ip":"127.0.0.1","user_agent":"ua","created_at":` + ts1 + `,"last_seen_at":` + ts1 + `,"expires_at":` + ts2 + `,"this_session":true}`

	camp := campaignResponse{CampaignID: 7, Code: "ATT", Name: "Attend", Kind: domain.KindAttendance, Points: 5, LimitPerStudent: i32p(3), IsActive: true}
	role := roleResponse{RoleID: 3, Name: "Teacher", Permissions: []domain.Permission{"home"}}
	sess := sessionResponse{SessionID: 11, CourseID: 12, Seq: 2, Name: "S", Status: domain.StatusLive, StartsAt: timep(t1), EndsAt: timep(t2), Enrolled: 30, CheckedIn: 10, Campaign: camp, LimitPoints: i32p(5)}
	course := courseResponse{CourseID: 1, Name: "Math", Detail: "D", ImageURL: "/i.png", CycleStart: "2026-01-01", CycleEnd: "2026-03-01", CycleState: domain.CycleInCycle, Enrolled: 20, IsActive: true, Teacher: "T", TeacherID: &uid, LiveSession: i64p(9), NextSession: i64p(10), LimitPoints: i32p(4)}
	teacher := teacherRow{UserID: uid, FullName: "Teach"}
	entCount := migrationEntityCount{Entity: "students", Total: 10, New: 1, Changed: 2, Conflict: 3, Quarantined: 4}
	quar := migrationQuarantineRow{Entity: "students", Key: "k1", Reason: "bad"}
	harvest := harvestStatsBody{Requests: 1, Retries: 2, CacheHits: 3, DetailsFetched: 4, MediaFetched: 5, MediaCacheHits: 6, DeletedKeys: 7, ElapsedSeconds: 8}
	report := migrationReportBody{Entities: []migrationEntityCount{entCount}, Quarantine: []migrationQuarantineRow{quar}, Summary: "sum", Harvest: &harvest}
	applyEnt := migrationApplyEntity{Entity: "students", Applied: 12, Failed: true}
	jobRow := migrationJobRow{Kind: "sync", ID: 8, Status: "completed", ActorName: "Act", At: t1, Summary: "sum"}
	ledgerOne := ledgerRow{EntryID: 1, StudentID: uid, Points: 5, Origin: domain.OriginClass, CampaignID: i64p(7), CampaignName: "Camp", CourseID: i64p(2), CourseName: "Math", SessionID: i64p(3), RewardID: i64p(4), RedemptionID: i64p(5), RewardName: "R", Description: "desc", CorrectsEntryID: i64p(6), ActorID: &uid, ActorName: "Act", At: t1}
	movementOne := movementRow{EntryID: 1, StudentID: uid, WCode: "W1", FullName: "Stu", Points: 5, Origin: "class", CampaignID: i64p(7), CampaignName: "Camp", CourseID: i64p(2), CourseName: "Math", Description: "d", Adjusted: true, ActorName: "Act", CreatedAt: t1}
	preset := presetRow{PresetID: 1, Reason: "r", Points: 5, IsActive: true, CreatedAt: "2026-01-02"}
	reward := rewardRow{RewardID: 1, Name: "R", Description: "D", Points: 100, ImageURL: "/r.png", StartsOn: "2026-01-01", EndsOn: "2026-12-31", IsActive: true, Ordering: 2, Redeemed: 3, State: domain.RewardLive}
	redStudent := redemptionStudent{StudentID: uid, WCode: "W1", FullName: "Stu"}
	redReward := redemptionReward{RewardID: 1, Name: "R", ImageURL: "/r.png"}
	redemption := redemptionRow{RedemptionID: 1, At: t1, Student: redStudent, Reward: redReward, Points: 100, Status: domain.RedemptionAwaiting, AgeHours: 5, Reason: "why"}
	bulk := bulkFailure{ID: "x1", Code: "not_found", Detail: "gone"}
	qr := qrResponse{Rotation: 3, SVG: "svg-body", Token: "tok", IssuedAt: t1, ExpiresAt: t2, RotationsRemaining: 4, CycleExhausted: true}
	roster := rosterResponse{StudentID: uid, WCode: "W1", FullName: "Stu", Nickname: "Nick", School: "School", AvatarURL: "/a.png", CheckedIn: true, CheckedInAt: timep(t1), Source: "qr", AddedBy: "Act", PointsAwarded: 5, CanAward: true}
	absence := absenceRow{StudentID: uid, WCode: "W1", FullName: "Stu", School: "School", Note: "n", NoteBy: "Act", NotedAt: timep(t1)}
	studentReward := studentRewardRow{RewardID: 1, Name: "R", Description: "D", ImageURL: "/r.png", Points: 100, EndsOn: "2026-12-31", Redeemed: true}
	bag := bagRow{RedemptionID: 1, Reward: redReward, Points: 100, Status: domain.RedemptionAwaiting, At: t1, Reason: "why"}
	sessState := sessionStateRow{SessionID: 11, SessionName: "S1", CourseID: 12, CourseName: "Math", CheckedIn: true, CheckedInAt: timep(t1), Source: "qr", PointsEarned: 5}
	stuRow := studentRow{StudentID: uid, WCode: "W1", FullName: "Stu", Nickname: "Nick", School: "School", Balance: 90}
	classOne := classRow{SessionID: 11, SessionName: "S1", CourseID: 12, CourseName: "Math", Status: "live", StartsAt: timep(t1), Points: 5, CheckedIn: true, PointsEarned: 5}
	attOne := homeAttendanceRow{Seq: 1, State: "attended"}
	nextOne := homeNextRow{SessionID: 11, Seq: 2, SessionName: "S2", StartsAt: timep(t1), Points: 5, Status: "scheduled"}
	homeCourse := homeCourseRow{CourseID: 12, CourseName: "Math", TeacherName: "T", StartsOn: "2026-01-01", EndsOn: "2026-03-01", Attended: 3, Held: 4, Upcoming: 5, PointsEarned: 15, Attendance: []homeAttendanceRow{attOne}, Next: &nextOne}
	progress := studentCourseProgressRow{Attended: 3, Held: 4, PointsEarned: 15, Upcoming: 5}
	detailCourse := studentCourseDetailCourseRow{CourseID: 12, CourseName: "Math", TeacherName: "T", StartsOn: "2026-01-01", EndsOn: "2026-03-01", Detail: "D", ImageURL: "/i.png"}
	detailSession := studentCourseDetailSessionRow{SessionID: 11, Seq: 1, SessionName: "S1", Status: "closed", StartsAt: timep(t1), EndsAt: timep(t2), Points: 5, CheckedIn: true, PointsEarned: 5}
	chkPoints := checkInPoints{Awarded: 5, Balance: 90, CampaignName: "Camp"}
	stuResp := studentResponse{StudentID: uid, WCode: "W1", FullName: "Stu", FirstNameEN: "Stu", LastNameEN: "L", Nickname: "Nick", School: "School", AvatarURL: "/a.png", Phone: "111", ParentPhone: "222", IsActive: true, Balance: 90}
	auditOne := auditRow{EntryID: 9, ActorID: &uid, ActorName: "Act", Action: "x", Entity: "user", EntityID: "e1", Before: map[string]any{"a": float64(1)}, After: map[string]any{"x": true}, At: t1}
	staffOne := staffRow{UserID: uid, Email: "a@b.c", FullName: "A", RoleID: 3, Role: "Teacher", Permissions: []domain.Permission{"home"}, IsActive: true, CreatedAt: t1}
	sessionRowOne := sessionRow{SessionID: "s1", IP: "127.0.0.1", UserAgent: "ua", CreatedAt: t1, LastSeenAt: t1, ExpiresAt: t2, ThisSession: true}

	cases := []struct {
		name    string
		payload any
		want    string
	}{
		{"healthResponse", healthResponse{Status: "ok", UptimeS: 42}, `{"status":"ok","uptime_s":42}`},
		{"readyResponse", readyResponse{Status: "ok", Database: "postgres"}, `{"status":"ok","database":"postgres"}`},
		{"meResponse", meResponse{UserID: uid, Email: "a@b.c", FullName: "A", Role: "admin", CSRFToken: "tok", Permissions: []domain.Permission{"administrator"}}, `{"user_id":` + u1 + `,"email":"a@b.c","full_name":"A","role":"admin","csrf_token":"tok","permissions":["administrator"]}`},
		{"auditRow", auditOne, auditJSON},
		{"auditListResponse", auditListResponse{Entries: []auditRow{auditOne}, NextCursor: i64p(99)}, `{"entries":[` + auditJSON + `],"next_cursor":99}`},
		{"auditActionsResponse", auditActionsResponse{Actions: []string{"a", "b"}}, `{"actions":["a","b"]}`},
		{"roleResponse", role, roleJSON},
		{"roleListResponse", roleListResponse{Roles: []roleResponse{role}, AllPermissions: []domain.Permission{"home", "course"}}, `{"roles":[` + roleJSON + `],"all_permissions":["home","course"]}`},
		{"staffRow", staffOne, staffJSON},
		{"staffListResponse", staffListResponse{Staff: []staffRow{staffOne}, Roles: []roleResponse{role}}, `{"staff":[` + staffJSON + `],"roles":[` + roleJSON + `]}`},
		{"sessionRow", sessionRowOne, sessionRowJSON},
		{"mySessionsResponse", mySessionsResponse{Sessions: []sessionRow{sessionRowOne}}, `{"sessions":[` + sessionRowJSON + `]}`},
		{"sessionResponse", sess, sessionJSON},
		{"campaignResponse", camp, campJSON},
		{"campaignResponse code omitted", campaignResponse{CampaignID: 7, Name: "Attend", Kind: domain.KindAttendance, Points: 5, IsActive: true}, `{"campaign_id":7,"name":"Attend","kind":"attendance","points":5,"is_active":true}`},
		{"courseResponse", course, courseJSON},
		{"teacherRow", teacher, teacherJSON},
		{"teacherListResponse", teacherListResponse{Teachers: []teacherRow{teacher}}, `{"teachers":[` + teacherJSON + `]}`},
		{"courseCampaignsResponse", courseCampaignsResponse{AttendanceCampaignID: i64p(1), EnrollmentCampaignID: i64p(2), OtherCampaignIDs: []int64{3, 4}}, `{"attendance_campaign_id":1,"enrollment_campaign_id":2,"other_campaign_ids":[3,4]}`},
		{"courseListResponse", courseListResponse{Courses: []courseResponse{course}, Total: 1}, `{"courses":[` + courseJSON + `],"total":1,"truncated":false}`},
		{"courseDetailResponse", courseDetailResponse{CourseID: 1, Name: "Math", Detail: "D", ImageURL: "/i.png", CycleStart: "2026-01-01", CycleEnd: "2026-03-01", CycleState: domain.CycleInCycle, Teacher: "T", TeacherID: &uid, Enrolled: 20, LimitPoints: i32p(6), Sessions: []sessionResponse{sess}}, `{"course_id":1,"name":"Math","detail":"D","image_url":"/i.png","cycle_start":"2026-01-01","cycle_end":"2026-03-01","cycle_state":"in_cycle","teacher":"T","teacher_id":` + u1 + `,"enrolled":20,"limit_participation_points":6,"sessions":[` + sessionJSON + `]}`},
		{"migrationEntityCount", entCount, entityCountJSON},
		{"migrationQuarantineRow", quar, quarantineJSON},
		{"harvestStatsBody", harvest, harvestJSON},
		{"migrationReportBody", report, reportJSON},
		{"migrationUploadResponse", migrationUploadResponse{UploadID: "up1", Entities: []migrationEntityCount{entCount}, Quarantine: []migrationQuarantineRow{quar}}, `{"upload_id":"up1","entities":[` + entityCountJSON + `],"quarantine":[` + quarantineJSON + `]}`},
		{"migrationApplyEntity", applyEnt, applyEntityJSON},
		{"migrationApplyResponse", migrationApplyResponse{BatchID: 5, Entities: []migrationApplyEntity{applyEnt}, Failures: []string{"f1"}}, `{"batch_id":5,"entities":[` + applyEntityJSON + `],"failures":["f1"]}`},
		{"syncStartResponse", syncStartResponse{JobID: 8, Status: "running"}, `{"job_id":8,"status":"running"}`},
		{"syncJobResponse", syncJobResponse{JobID: 8, Kind: "sync", Status: "completed", Stage: "done", StartedAt: t1, FinishedAt: timep(t2), Report: &report}, `{"job_id":8,"kind":"sync","status":"completed","stage":"done","started_at":` + ts1 + `,"finished_at":` + ts2 + `,"error":"","report":` + reportJSON + `}`},
		{"migrationJobRow", jobRow, jobRowJSON},
		{"migrationJobsResponse", migrationJobsResponse{Jobs: []migrationJobRow{jobRow}, SyncConfigured: true}, `{"jobs":[` + jobRowJSON + `],"sync_configured":true,"rebuild_configured":false}`},
		{"awardResponse", awardResponse{StudentID: uid, Points: 5, Balance: 90}, `{"student_id":` + u1 + `,"points":5,"balance":90}`},
		{"balanceResponse", balanceResponse{Balance: 90}, `{"balance":90}`},
		{"ledgerRow", ledgerOne, ledgerJSON},
		{"ledgerRow nil pointers omitted", ledgerRow{EntryID: 1, StudentID: uid, Points: 5, Origin: domain.OriginClass, Description: "desc", At: t1}, `{"entry_id":1,"student_id":` + u1 + `,"points":5,"origin":"class","description":"desc","at":` + ts1 + `}`},
		{"ledgerResponse", ledgerResponse{StudentID: uid, WCode: "W1", FullName: "Stu", Balance: 90, Month: "2026-01", Months: []string{"2026-01"}, Entries: []ledgerRow{ledgerOne}, Total: 5}, `{"student_id":` + u1 + `,"wcode":"W1","full_name":"Stu","balance":90,"month":"2026-01","months":["2026-01"],"entries":[` + ledgerJSON + `],"total":5}`},
		{"movementRow", movementOne, movementJSON},
		{"movementRow nil campaign null", movementRow{EntryID: 1, StudentID: uid, WCode: "W1", FullName: "Stu", Points: 5, Origin: "class", Description: "d", CreatedAt: t1}, `{"entry_id":1,"student_id":` + u1 + `,"wcode":"W1","full_name":"Stu","points":5,"origin":"class","campaign_id":null,"campaign_name":"","course_id":null,"course_name":"","description":"d","adjusted":false,"actor_name":"","created_at":` + ts1 + `}`},
		{"movementListResponse", movementListResponse{Entries: []movementRow{movementOne}, NextCursor: i64p(1)}, `{"entries":[` + movementJSON + `],"next_cursor":1}`},
		{"presetRow", preset, presetJSON},
		{"presetListResponse", presetListResponse{Presets: []presetRow{preset}}, `{"presets":[` + presetJSON + `]}`},
		{"rewardRow", reward, rewardJSON},
		{"rewardListResponse", rewardListResponse{Rewards: []rewardRow{reward}}, `{"rewards":[` + rewardJSON + `]}`},
		{"redemptionStudent", redStudent, redemptionStudentJSON},
		{"redemptionReward", redReward, redemptionRewardJSON},
		{"redemptionRow", redemption, redemptionJSON},
		{"redemptionListResponse", redemptionListResponse{Redemptions: []redemptionRow{redemption}, NextCursor: i64p(1)}, `{"redemptions":[` + redemptionJSON + `],"next_cursor":1}`},
		{"bulkFailure", bulk, bulkJSON},
		{"deliverResponse", deliverResponse{Delivered: []string{"x1"}, Failed: []bulkFailure{bulk}}, `{"delivered":["x1"],"failed":[` + bulkJSON + `]}`},
		{"campaignAwardResponse", campaignAwardResponse{Awarded: []string{"s1"}, Failed: []bulkFailure{bulk}}, `{"awarded":["s1"],"failed":[` + bulkJSON + `]}`},
		{"createdCourse", createdCourse{CourseID: 1}, `{"course_id":1}`},
		{"createdCampaign", createdCampaign{CampaignID: 2}, `{"campaign_id":2}`},
		{"createdStudent", createdStudent{StudentID: uid2}, `{"student_id":"22222222-2222-2222-2222-222222222222"}`},
		{"createdReward", createdReward{RewardID: 3}, `{"reward_id":3}`},
		{"createdStaff", createdStaff{UserID: uid}, `{"user_id":` + u1 + `}`},
		{"enrolledResponse", enrolledResponse{Added: 2, Awarded: 1, AwardFailures: []bulkFailure{bulk}}, `{"added":2,"awarded":1,"award_failures":[` + bulkJSON + `]}`},
		{"qrResponse", qr, qrJSON},
		{"rosterResponse", roster, rosterJSON},
		{"roomResponse", roomResponse{Session: sess, QR: qr, Roster: []rosterResponse{roster}}, `{"session":` + sessionJSON + `,"qr":` + qrJSON + `,"roster":[` + rosterJSON + `]}`},
		{"absenceRow", absence, absenceJSON},
		{"absenceListResponse", absenceListResponse{SessionID: 11, Enrolled: 30, CheckedIn: 10, AttendanceRate: 0.5, Absent: []absenceRow{absence}}, `{"session_id":11,"enrolled":30,"checked_in":10,"attendance_rate":0.5,"absent":[` + absenceJSON + `]}`},
		{"studentRewardRow", studentReward, studentRewardJSON},
		{"catalogueResponse", catalogueResponse{Balance: 50, Rewards: []studentRewardRow{studentReward}, PerClassPoints: 10}, `{"balance":50,"rewards":[` + studentRewardJSON + `],"per_class_points":10}`},
		{"catalogueResponse per_class_points=0 omitted", catalogueResponse{Balance: 50, Rewards: []studentRewardRow{studentReward}}, `{"balance":50,"rewards":[` + studentRewardJSON + `]}`},
		{"redeemedResponse", redeemedResponse{RedemptionID: 1, Points: 100, Balance: 50}, `{"redemption_id":1,"points":100,"balance":50}`},
		{"bagRow", bag, bagJSON},
		{"sessionStateRow", sessState, sessionStateJSON},
		{"sessionStateRow nil optionals omitted", sessionStateRow{SessionID: 11, SessionName: "S1", CourseID: 12, CourseName: "Math", PointsEarned: 5}, `{"session_id":11,"session_name":"S1","course_id":12,"course_name":"Math","checked_in":false,"points_earned":5}`},
		{"profileResponse", profileResponse{Student: stuRow, Months: []string{"2026-01"}, Month: "2026-01", Entries: []ledgerRow{ledgerOne}, Bag: []bagRow{bag}, You: &sessState, CollectionPlace: "office", CollectionHours: "9-17"}, `{"student":` + studentRowJSON + `,"months":["2026-01"],"month":"2026-01","entries":[` + ledgerJSON + `],"bag":[` + bagJSON + `],"you":` + sessionStateJSON + `,"collection_place":"office","collection_hours":"9-17"}`},
		{"classRow", classOne, classJSON},
		{"homeResponse", homeResponse{Student: stuRow, Classes: []classRow{classOne}, Courses: []homeCourseRow{homeCourse}}, `{"student":` + studentRowJSON + `,"classes":[` + classJSON + `],"courses":[` + homeCourseJSON + `]}`},
		{"homeCourseRow", homeCourse, homeCourseJSON},
		{"homeAttendanceRow", attOne, attendanceJSON},
		{"homeNextRow", nextOne, nextJSON},
		{"studentCourseProgressRow", progress, progressJSON},
		{"studentCourseDetailCourseRow", detailCourse, detailCourseJSON},
		{"studentCourseDetailSessionRow", detailSession, detailSessionJSON},
		{"studentCourseDetailResponse", studentCourseDetailResponse{Course: detailCourse, Progress: progress, Sessions: []studentCourseDetailSessionRow{detailSession}}, `{"course":` + detailCourseJSON + `,"progress":` + progressJSON + `,"sessions":[` + detailSessionJSON + `]}`},
		{"checkInInfoResponse", checkInInfoResponse{Valid: true, CourseName: "Math", SessionName: "S1", ExpiresAt: t1, Student: &stuRow}, `{"valid":true,"course_name":"Math","session_name":"S1","expires_at":` + ts1 + `,"student":` + studentRowJSON + `}`},
		{"checkInInfoResponse nil student", checkInInfoResponse{Valid: true, CourseName: "Math", SessionName: "S1", ExpiresAt: t1}, `{"valid":true,"course_name":"Math","session_name":"S1","expires_at":` + ts1 + `,"student":null}`},
		{"checkInPoints", chkPoints, checkInPointsJSON},
		{"publicCheckInResponse", publicCheckInResponse{CheckedIn: true, Student: checkInStudent{WCode: "W1", FullName: "Stu"}, Points: &chkPoints}, `{"checked_in":true,"already":false,"student":{"wcode":"W1","full_name":"Stu"},"points":` + checkInPointsJSON + `}`},
		{"publicCheckInResponse nil points", publicCheckInResponse{Already: true, Student: checkInStudent{WCode: "W1", FullName: "Stu"}}, `{"checked_in":false,"already":true,"student":{"wcode":"W1","full_name":"Stu"},"points":null}`},
		{"campaignListResponse", campaignListResponse{Campaigns: []campaignResponse{camp}}, `{"campaigns":[` + campJSON + `]}`},
		{"studentResponse", stuResp, studentRespJSON},
		{"studentListResponse", studentListResponse{Students: []studentResponse{stuResp}}, `{"students":[` + studentRespJSON + `]}`},
		{"studentRow", stuRow, studentRowJSON},
		{"checkInStudent", checkInStudent{WCode: "W1", FullName: "Stu"}, `{"wcode":"W1","full_name":"Stu"}`},
		{"mediaResponse", mediaResponse{ID: uid, URL: "/m.png", ContentType: "image/png", ByteSize: 123}, `{"id":` + u1 + `,"url":"/m.png","content_type":"image/png","byte_size":123}`},
		{"problem", problem{Type: "about:blank", Title: "Not found", Status: 404, Code: "not_found", Detail: "gone", Instance: "/x", Fields: map[string]string{"wcode": "bad"}}, `{"type":"about:blank","title":"Not found","status":404,"code":"not_found","detail":"gone","instance":"/x","fields":{"wcode":"bad"}}`},
		{"service.QRPayload", service.QRPayload{Rotation: 3, SVG: "svg-body", Token: "tok", IssuedAt: t1, ExpiresAt: t2, RotationsRemaining: 4, CycleExhausted: true}, qrJSON},
		{"service.EntityDiffView", service.EntityDiffView{Entity: "students", Total: 10, New: 1, Changed: 2, Conflict: 3, Quarantined: 4}, entityCountJSON},
		{"service.QuarantineView", service.QuarantineView{Entity: "students", Key: "k1", Reason: "bad"}, quarantineJSON},
		{"service.HarvestStatsView", service.HarvestStatsView{Requests: 1, Retries: 2, CacheHits: 3, DetailsFetched: 4, MediaFetched: 5, MediaCacheHits: 6, DeletedKeys: 7, ElapsedSeconds: 8}, harvestJSON},
		{"service.SyncReportView", service.SyncReportView{Entities: []service.EntityDiffView{{Entity: "students", Total: 10, New: 1, Changed: 2, Conflict: 3, Quarantined: 4}}, Quarantine: []service.QuarantineView{{Entity: "students", Key: "k1", Reason: "bad"}}, Summary: "sum", Harvest: &service.HarvestStatsView{Requests: 1, Retries: 2, CacheHits: 3, DetailsFetched: 4, MediaFetched: 5, MediaCacheHits: 6, DeletedKeys: 7, ElapsedSeconds: 8}}, reportJSON},
		{"service.UploadReportView", service.UploadReportView{UploadID: "up1", Entities: []service.EntityDiffView{{Entity: "students", Total: 10, New: 1, Changed: 2, Conflict: 3, Quarantined: 4}}, Quarantine: []service.QuarantineView{{Entity: "students", Key: "k1", Reason: "bad"}}}, `{"upload_id":"up1","entities":[` + entityCountJSON + `],"quarantine":[` + quarantineJSON + `]}`},
		{"service.ApplyEntityView", service.ApplyEntityView{Entity: "students", Applied: 12, Failed: true}, applyEntityJSON},
		{"service.ApplyResultView", service.ApplyResultView{BatchID: 5, Entities: []service.ApplyEntityView{{Entity: "students", Applied: 12, Failed: true}}, Failures: []string{"f1"}}, `{"batch_id":5,"entities":[` + applyEntityJSON + `],"failures":["f1"]}`},
		{"service.JobHistoryView via migrationJobRow twin", jobRow, jobRowJSON},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := goldenMarshal(t, c.payload); got != c.want {
				t.Errorf("%s populated:\n got %s\nwant %s", c.name, got, c.want)
			}
		})
	}
}

// TestWireGoldenTransforms pins the production-shaped outputs of the kept
// transform adapters: empty pages marshal [], next_cursor is null (not
// omitted), nil points / nil Session marshal null, per_class_points=0 is
// omitted, and ledgerRow omits a nil campaign_id while movementRow emits it
// as null.
func TestWireGoldenTransforms(t *testing.T) {
	uid := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	t1 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	_ = t1

	cases := []struct {
		name    string
		payload any
		want    string
	}{
		{"toAudit empty page", toAudit(nil), `{"entries":[],"next_cursor":null}`},
		{"toAudit one entry", toAudit([]service.AuditEntryView{{ID: 9, ActorName: "Act", Action: "x", Entity: "user", EntityID: "e1", Before: json.RawMessage(`{"a":1}`), At: t1}}), `{"entries":[{"entry_id":9,"actor_id":null,"actor_name":"Act","action":"x","entity":"user","entity_id":"e1","before":{"a":1},"after":null,"at":"2026-01-02T03:04:05Z"}],"next_cursor":9}`},
		{"toMovement empty page", toMovement(nil), `{"entries":[],"next_cursor":null}`},
		{"toMovement nil campaign is null", toMovement([]service.MovementView{{LedgerEntry: domain.LedgerEntry{ID: 7, StudentID: uid, Points: 5, Origin: domain.OriginClass, Description: "d", CreatedAt: t1}, WCode: "W1", FullName: "Stu"}}), `{"entries":[{"entry_id":7,"student_id":"11111111-1111-1111-1111-111111111111","wcode":"W1","full_name":"Stu","points":5,"origin":"class","campaign_id":null,"campaign_name":"","course_id":null,"course_name":"","description":"d","adjusted":false,"actor_name":"","created_at":"2026-01-02T03:04:05Z"}],"next_cursor":7}`},
		{"toLedgerRows nil campaign omitted", toLedger(service.LedgerView{Student: domain.Student{ID: uid, WCode: "W1", FullName: "Stu", Balance: 90}, Month: "2026-01", Months: []string{"2026-01"}, Entries: []domain.LedgerEntry{{ID: 1, StudentID: uid, Points: 5, Origin: domain.OriginClass, Description: "desc", CreatedAt: t1}}}), `{"student_id":"11111111-1111-1111-1111-111111111111","wcode":"W1","full_name":"Stu","balance":90,"month":"2026-01","months":["2026-01"],"entries":[{"entry_id":1,"student_id":"11111111-1111-1111-1111-111111111111","points":5,"origin":"class","description":"desc","at":"2026-01-02T03:04:05Z"}],"total":0}`},
		{"toRedemptions empty page", toRedemptions(nil), `{"redemptions":[],"next_cursor":null}`},
		{"toCatalogue per_class_points=0 omitted", toCatalogue(service.Catalogue{Balance: 5, Rewards: []service.CatalogueReward{{ID: 1, Name: "Reward", Points: 10}}}), `{"balance":5,"rewards":[{"reward_id":1,"name":"Reward","description":"","image_url":"","points":10,"ends_on":"0001-01-01","redeemed":false,"insufficient_point":false}]}`},
		{"toProfile nil You is null", toProfile(service.Profile{}, "", ""), `{"student":{"student_id":"00000000-0000-0000-0000-000000000000","wcode":"","full_name":"","nickname":"","school":"","balance":0},"months":null,"month":"","entries":[],"bag":[],"you":null}`},
		{"toPublicCheckIn nil points", toPublicCheckIn(service.CheckInOutcome{Student: domain.Student{WCode: "W1", FullName: "Stu"}}), `{"checked_in":true,"already":false,"student":{"wcode":"W1","full_name":"Stu"},"points":null}`},
		{"toPublicCheckIn already with points nil", toPublicCheckIn(service.CheckInOutcome{Already: true, Student: domain.Student{WCode: "W1", FullName: "Stu"}}), `{"checked_in":false,"already":true,"student":{"wcode":"W1","full_name":"Stu"},"points":null}`},
		{"toSyncJob nil report", toSyncJob(service.SyncJobView{ID: 8, Kind: "sync", Status: "running", Stage: "syncing", StartedAt: t1}), `{"job_id":8,"kind":"sync","status":"running","stage":"syncing","started_at":"2026-01-02T03:04:05Z","finished_at":null,"error":"","report":null}`},
		{"toSyncJob report nil slices become []", toSyncJob(service.SyncJobView{ID: 8, Kind: "sync", Status: "completed", Stage: "done", StartedAt: t1, Report: &service.SyncReportView{}}), `{"job_id":8,"kind":"sync","status":"completed","stage":"done","started_at":"2026-01-02T03:04:05Z","finished_at":null,"error":"","report":{"entities":[],"quarantine":[]}}`},
		{"toMigrationJobs nil rows become []", toMigrationJobs(nil, true, false), `{"jobs":[],"sync_configured":true,"rebuild_configured":false}`},
		{"toMigrationApply nil failures become []", toMigrationApply(service.ApplyResultView{BatchID: 5}), `{"batch_id":5,"entities":[],"failures":[]}`},
		{"toMigrationUpload nil slices become []", toMigrationUpload(service.UploadReportView{UploadID: "up1"}), `{"upload_id":"up1","entities":[],"quarantine":[]}`},
		{"toHome empty", toHome(service.Home{}), `{"student":{"student_id":"00000000-0000-0000-0000-000000000000","wcode":"","full_name":"","nickname":"","school":"","balance":0},"classes":[],"courses":[]}`},
		{"toStudentCourseDetail nil sessions become []", toStudentCourseDetail(service.CourseDetail{}), `{"course":{"course_id":0,"course_name":"","teacher_name":"","starts_on":"0001-01-01","ends_on":"0001-01-01","detail":"","image_url":""},"progress":{"attended":0,"held":0,"points_earned":0,"upcoming":0},"sessions":[]}`},
		{"toRewards nil become []", toRewards(nil), `{"rewards":[]}`},
		{"toPresets nil become []", toPresets(nil), `{"presets":[]}`},
		{"toSessions nil become []", toSessions(nil, "x"), `{"sessions":[]}`},
		{"toAbsences empty", toAbsences(service.AbsenceReport{}), `{"session_id":0,"enrolled":0,"checked_in":0,"attendance_rate":0,"absent":[]}`},
		{"toRoom empty roster become []", toRoom(service.RoomView{}), `{"session":{"session_id":0,"course_id":0,"seq":0,"name":"","status":"","enrolled":0,"checked_in":0,"campaign":{"campaign_id":0,"name":"","kind":"","points":0,"is_active":false}},"qr":{"rotation":0,"svg":"","token":"","issued_at":"0001-01-01T00:00:00Z","expires_at":"0001-01-01T00:00:00Z","rotations_remaining":0,"cycle_exhausted":false},"roster":[]}`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := goldenMarshal(t, c.payload); got != c.want {
				t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
			}
		})
	}
}
