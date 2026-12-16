// Command seed creates a staff account and, in dev, a small demo term, so a
// fresh clone runs. It is idempotent by email and by (course, seq), so it
// can be re-run.
//
// SEC-004: there is no default password. In dev each seeded account takes
// SEED_ADMIN_PASSWORD / SEED_TEACHER_PASSWORD when set, otherwise a random
// password generated here and printed once. Outside dev the command refuses
// to run unless -generate-password is passed explicitly; it then creates
// only the bootstrap administrator with a generated password and no demo
// data. Generated initial passwords are flagged must-change, so the account
// cannot operate past the password change, and re-running with
// -generate-password re-mints an account that is still on its initial
// password (the operator recovery path) without touching chosen passwords.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/joho/godotenv/autoload"

	"github.com/warwick/checkin/internal/cmdutil"
	"github.com/warwick/checkin/internal/service"
)

const (
	adminEmail   = "admin@warwick.test"
	adminName    = "Waranya Chaiwinij"
	teacherEmail = "teacher@warwick.test"
	teacherName  = "Pi Johm"
)

var generatePassword = flag.Bool("generate-password", false,
	"required outside dev: generate a random initial admin password (printed once, must change at first sign-in)")

func main() {
	flag.Parse()
	if err := run(*generatePassword); err != nil {
		slog.Error("seed failed", "err", err)
		os.Exit(1)
	}
}

// checkSeedGate is the environment gate: outside dev, seeding is an
// explicit operator act, never a side effect of following the runbook.
func checkSeedGate(isDev, generate bool) error {
	if isDev || generate {
		return nil
	}
	return fmt.Errorf("seed: refusing to run outside dev without -generate-password: " +
		"pass -generate-password to create the bootstrap administrator with a generated initial password")
}

// seedPassword resolves one account's initial password. An env-provided
// password is dev-only and operator-chosen (no forced change); otherwise
// 256 bits of crypto/rand are generated, flagged must-change, and reported
// generated so the caller prints it exactly once. Nothing here is a literal.
func seedPassword(envName, envValue string, isDev, generate bool) (password string, mustChange, generated bool, err error) {
	if envValue != "" {
		if !isDev {
			return "", false, false, fmt.Errorf("seed: %s is dev-only; unset it outside dev and pass -generate-password", envName)
		}
		if len(envValue) < 10 {
			return "", false, false, fmt.Errorf("seed: %s must be at least 10 characters", envName)
		}
		return envValue, false, false, nil
	}
	if err := checkSeedGate(isDev, generate); err != nil {
		return "", false, false, err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", false, false, fmt.Errorf("seed: generating initial password: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), true, true, nil
}

func printInitialPassword(email, password string, mustChange bool) {
	note := "from the environment"
	if mustChange {
		note = "generated for this installation; the account must change it at first sign-in"
	}
	fmt.Fprintf(os.Stderr, "seed: initial password for %s (%s): %s\n", email, note, password)
}

// ensureStaffAccount inserts the account, or keeps the existing password.
// passwordApplies reports whether the resolved password is the live one (a
// fresh insert, or a re-mint of an account still on its initial password in
// generated mode); only then may the caller print it. A chosen password is
// never overwritten by re-running the seed.
func ensureStaffAccount(ctx context.Context, pool *pgxpool.Pool, email, name, roleName, hash string, mustChange, generated bool, createdBy string) (id string, passwordApplies bool, err error) {
	var existingID string
	var existingMustChange bool
	err = pool.QueryRow(ctx, `select id::text, must_change_password from users where email = $1`, email).Scan(&existingID, &existingMustChange)
	switch {
	case err == nil:
		if _, err := pool.Exec(ctx, `update users set full_name = $2 where id = $1`, existingID, name); err != nil {
			return "", false, fmt.Errorf("existing %s: %w", email, err)
		}
		if existingMustChange && generated {
			if _, err := pool.Exec(ctx, `update users set password_hash = $2, must_change_password = true where id = $1`, existingID, hash); err != nil {
				return "", false, fmt.Errorf("re-minting %s: %w", email, err)
			}
			return existingID, true, nil
		}
		return existingID, false, nil
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return "", false, fmt.Errorf("looking up %s: %w", email, err)
	}
	err = pool.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id, created_by, must_change_password)
		select $1, $2, $3, r.id, nullif($4, '')::uuid, $5 from roles r where r.name = $6
		returning id::text`, email, name, hash, createdBy, mustChange, roleName).Scan(&existingID)
	if err != nil {
		return "", false, fmt.Errorf("creating %s: %w", email, err)
	}
	return existingID, true, nil
}

func run(generate bool) error {
	cfg, err := cmdutil.LoadConfig()
	if err != nil {
		return err
	}
	if err := checkSeedGate(cfg.IsDev(), generate); err != nil {
		return err
	}

	adminPw, adminMust, adminGenerated, err := seedPassword("SEED_ADMIN_PASSWORD", os.Getenv("SEED_ADMIN_PASSWORD"), cfg.IsDev(), generate)
	if err != nil {
		return err
	}
	var teacherPw string
	var teacherMust, teacherGenerated bool
	if cfg.IsDev() {
		teacherPw, teacherMust, teacherGenerated, err = seedPassword("SEED_TEACHER_PASSWORD", os.Getenv("SEED_TEACHER_PASSWORD"), cfg.IsDev(), generate)
		if err != nil {
			return err
		}
	}

	ctx := context.Background()
	pool, err := cmdutil.OpenPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	// The administrator role is created by the first migration.
	adminHash, err := service.HashPassword(adminPw)
	if err != nil {
		return err
	}
	adminID, adminApplies, err := ensureStaffAccount(ctx, pool, adminEmail, adminName, "Administrator", adminHash, adminMust, adminGenerated, "")
	if err != nil {
		return err
	}
	if adminApplies {
		printInitialPassword(adminEmail, adminPw, adminMust)
	} else {
		slog.Info("seed: administrator already exists; its password is unchanged", "admin_email", adminEmail)
	}

	if !cfg.IsDev() {
		// Production bootstrap is the administrator only: no demo teacher,
		// courses, or students with patterned phone numbers.
		slog.Info("seeded bootstrap administrator", "admin_email", adminEmail, "must_change", adminMust)
		return nil
	}

	// A teacher, so the room can be opened by someone whose role is not admin.
	teacherHash, err := service.HashPassword(teacherPw)
	if err != nil {
		return err
	}
	teacherID, teacherApplies, err := ensureStaffAccount(ctx, pool, teacherEmail, teacherName, "Teacher", teacherHash, teacherMust, teacherGenerated, adminID)
	if err != nil {
		return err
	}
	if teacherApplies {
		printInitialPassword(teacherEmail, teacherPw, teacherMust)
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
	// Ten digits, as the schema requires. Dev only: this block never runs
	// outside dev (see the bootstrap return above).
	students := [][3]string{
		{"W240567", "Payton Rodboon", "0810000567"},
		{"W123456", "Adisak Seesom", "0810000456"},
		{"W241190", "Napat Kanjana", "0810001190"},
		{"W260252", "Tapanee Tesprateep", "0810000252"},
		{"W240881", "Thanchanok Prasert", "0810000881"},
		{"W250774", "Mind Chayanon", "0810000774"},
	}
	// Demo phones rest hashed+encrypted like real ones (SEC-002), keyed by
	// the same QR_SECRET the api runs with — set it in .env/.env.example
	// before seeding so demo logins verify after a restart.
	phones := service.NewPhoneCrypto(cfg.QRSecret)
	for _, s := range students {
		parts := splitName(s[1])
		phoneEnc, err := phones.Encrypt(s[2])
		if err != nil {
			return fmt.Errorf("student %s encrypt: %w", s[0], err)
		}
		if _, err := pool.Exec(ctx, `
			insert into students (wcode, first_name_en, last_name_en, school, phone_hash, phone_enc)
			values ($1, $2, $3, 'PDS', $4, $5)
			on conflict (wcode) do update set
				first_name_en = excluded.first_name_en,
				phone_hash = excluded.phone_hash,
				phone_enc = excluded.phone_enc`,
			s[0], parts[0], parts[1], phones.Hash(s[2]), phoneEnc); err != nil {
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

	// Never log a password value: generated initial passwords were printed
	// once above; env-provided ones are the operator's own secret.
	slog.Info("seeded", "admin_email", adminEmail, "teacher_email", teacherEmail, "admin_must_change", adminMust, "teacher_must_change", teacherMust, "admin_generated", adminGenerated, "teacher_generated", teacherGenerated)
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
