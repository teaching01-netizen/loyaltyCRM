// Command seed creates a staff account and a small demo term, so a fresh clone
// runs. It is idempotent by email and by (course, seq), so it can be re-run.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/joho/godotenv/autoload"

	"github.com/warwick/checkin/internal/cmdutil"
	"github.com/warwick/checkin/internal/service"
)

const (
	adminEmail    = "admin@warwick.test"
	adminPassword = "warwick-dev-password"
	adminName     = "Waranya Chaiwinij"
)

func main() {
	if err := run(); err != nil {
		slog.Error("seed failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := cmdutil.LoadConfig()
	if err != nil {
		return err
	}

	ctx := context.Background()
	pool, err := cmdutil.OpenPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	hash, err := service.HashPassword(adminPassword)
	if err != nil {
		return err
	}

	// The administrator role is created by the first migration.
	var adminID string
	err = pool.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id)
		select $1, $2, $3, r.id from roles r where r.name = 'Administrator'
		on conflict (email) do update set full_name = excluded.full_name
		returning id::text`, adminEmail, adminName, hash).Scan(&adminID)
	if err != nil {
		return fmt.Errorf("admin user: %w", err)
	}

	// A teacher, so the room can be opened by someone whose role is not admin.
	teacherHash, err := service.HashPassword(adminPassword)
	if err != nil {
		return err
	}
	var teacherID string
	err = pool.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id, created_by)
		select $1, $2, $3, r.id, $4::uuid from roles r where r.name = 'Teacher'
		on conflict (email) do update set full_name = excluded.full_name
		returning id::text`, "teacher@warwick.test", "Pi Johm", teacherHash, adminID).Scan(&teacherID)
	if err != nil {
		return fmt.Errorf("teacher user: %w", err)
	}

	// Three point rules and one course, matching the shape of the live system:
	// an enrollment rule, a manual rule, and a per-class attendance rule.
	var enrollmentCampaign, attendanceCampaign int64
	err = pool.QueryRow(ctx, `
		insert into campaigns (code, name, kind, points, limit_per_student)
		values ('C0001', 'Enrolled ACT Science PPP', 'enrollment', 25, 1)
		on conflict (code) do update set name = excluded.name
		returning id`).Scan(&enrollmentCampaign)
	if err != nil {
		return fmt.Errorf("enrollment campaign: %w", err)
	}

	err = pool.QueryRow(ctx, `
		insert into campaigns (code, name, kind, points, limit_per_student)
		values ('C0006', 'Class Attendance 3', 'attendance', 10, 1)
		on conflict (code) do update set name = excluded.name
		returning id`).Scan(&attendanceCampaign)
	if err != nil {
		return fmt.Errorf("attendance campaign: %w", err)
	}

	var courseID int64
	now := time.Now()
	// Idempotent by name: the seed runs twice in a term, and a second course
	// with the same name is a bug that shows up as duplicated classes.
	err = pool.QueryRow(ctx, `
		insert into courses
			(name, detail, teacher_id, starts_on, ends_on, is_active, limit_participation_points, created_by)
		select $1, $2, $3::uuid, $4::date, $5::date, true, 10, $3::uuid
		where not exists (select 1 from courses where name = $1)
		returning id`,
		"ACT Science PPP (Oct - Dec 2026)",
		"Science preparation for the ACT, three classes a week.",
		teacherID,
		now.AddDate(0, 0, -14).Format("2006-01-02"),
		now.AddDate(0, 0, 28).Format("2006-01-02"),
	).Scan(&courseID)

	// An existing course is looked up rather than skipped, so the rest of the
	// seed still finds its sessions and enrolments.
	if errors.Is(err, pgx.ErrNoRows) {
		if err := pool.QueryRow(ctx,
			`select id from courses where name = $1`, "ACT Science PPP (Oct - Dec 2026)").Scan(&courseID); err != nil {
			return fmt.Errorf("existing course: %w", err)
		}
		err = nil
	}

	if err == nil {
		if _, err := pool.Exec(ctx, `
			insert into course_campaigns (course_id, campaign_id, purpose)
			values ($1, $2, 'enrollment'), ($1, $3, 'attendance')
			on conflict do nothing`, courseID, enrollmentCampaign, attendanceCampaign); err != nil {
			return fmt.Errorf("course campaigns: %w", err)
		}

		// Ten class meetings, because that is the shape of a Warwick course.
		for seq := 1; seq <= 10; seq++ {
			if _, err := pool.Exec(ctx, `
				insert into attendance_sessions (course_id, campaign_id, seq, name)
				values ($1, $2, $3, $4)
				on conflict (course_id, seq) do nothing`,
				courseID, attendanceCampaign, seq,
				fmt.Sprintf("Class Attendance %d", seq)); err != nil {
				return fmt.Errorf("class %d: %w", seq, err)
			}
		}
	}

	// Six students, with the names the design's roster uses.
	// A student signs in with their number and a phone, so the seed has both.
	// Ten digits, as the schema requires.
	students := [][3]string{
		{"W240567", "Payton Rodboon", "0810000567"},
		{"W123456", "Adisak Seesom", "0810000456"},
		{"W241190", "Napat Kanjana", "0810001190"},
		{"W260252", "Tapanee Tesprateep", "0810000252"},
		{"W240881", "Thanchanok Prasert", "0810000881"},
		{"W250774", "Mind Chayanon", "0810000774"},
	}
	for _, s := range students {
		parts := splitName(s[1])
		if _, err := pool.Exec(ctx, `
			insert into students (wcode, first_name_en, last_name_en, school, phone)
			values ($1, $2, $3, 'PDS', $4)
			on conflict (wcode) do update set
				first_name_en = excluded.first_name_en,
				phone = excluded.phone`,
			s[0], parts[0], parts[1], s[2]); err != nil {
			return fmt.Errorf("student %s: %w", s[0], err)
		}
	}

	if courseID != 0 {
		if _, err := pool.Exec(ctx, `
			insert into enrollments (course_id, student_id, enrolled_by)
			select $1, s.id, $2::uuid from students s
			on conflict do nothing`, courseID, teacherID); err != nil {
			return fmt.Errorf("enrollments: %w", err)
		}
	}

	// Never log the password value: the seeded accounts use the
	// dev-default password documented in the README.
	slog.Info("seeded", "admin_email", adminEmail, "teacher_email", "teacher@warwick.test", "password_note", "dev-default password from README is in effect")
	return nil
}

// splitName keeps the seed readable: every demo name is two words.
func splitName(full string) [2]string {
	for i := 0; i < len(full); i++ {
		if full[i] == ' ' {
			return [2]string{full[:i], full[i+1:]}
		}
	}
	return [2]string{full, ""}
}
