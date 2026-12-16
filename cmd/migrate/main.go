// Command migrate applies the embedded migrations. It is run in the release step,
// never on boot: two replicas booting at once must not race a migration.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	_ "github.com/joho/godotenv/autoload"

	"github.com/warwick/checkin/db"
	"github.com/warwick/checkin/internal/cmdutil"
	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/service"
)

// backfillPhones derives phone_hash/enc for every student still carrying
// plaintext (SEC-002). Idempotent: rows already hashed are untouched
// because their plaintext was dropped with the column in 0024, and this
// only runs between the 0023 and 0024 steps. Requires the same QR_SECRET
// the api will run with; in dev an unset QR_SECRET is ephemeral per
// process, so the run warns loudly (set it in .env for stable logins).
func backfillPhones(ctx context.Context, pool *pgxpool.Pool, appCfg config.Config) error {
	if os.Getenv("QR_SECRET") == "" {
		slog.Warn("backfill: QR_SECRET unset; phone hashes derive from an ephemeral secret and logins will break when it changes - set QR_SECRET in .env")
	}
	crypto := service.NewPhoneCrypto(appCfg.QRSecret)
	// Each page commits both representations and clears the source under
	// the same row lock. A restart skips pages already converted.
	var last *string
	total := 0
	for {
		var batch pgx.Batch
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				select id::text, coalesce(phone,''), coalesce(parent_phone,'') from students
				where (phone is not null or parent_phone is not null)
				  and ($1::uuid is null or id > $1::uuid)
				order by id limit 500 for update`, last)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id, phone, parent string
				if err := rows.Scan(&id, &phone, &parent); err != nil {
					return err
				}
				last = &id
				var hash, enc, parentHash, parentEnc string
				if phone != "" {
					hash = crypto.Hash(phone)
					enc, err = crypto.Encrypt(phone)
					if err != nil {
						return err
					}
				}
				if parent != "" {
					parentHash = crypto.Hash(parent)
					parentEnc, err = crypto.Encrypt(parent)
					if err != nil {
						return err
					}
				}
				batch.Queue(`update students set
					phone_hash = case when phone is null then phone_hash else nullif($2,'') end,
					parent_phone_hash = case when parent_phone is null then parent_phone_hash else nullif($3,'') end,
					phone_enc = case when phone is null then phone_enc else nullif($4,'') end,
					parent_phone_enc = case when parent_phone is null then parent_phone_enc else nullif($5,'') end,
					phone = null, parent_phone = null where id = $1`, id, hash, parentHash, enc, parentEnc)
			}
			if err := rows.Err(); err != nil {
				return err
			}
			if batch.Len() == 0 {
				return nil
			}
			return tx.SendBatch(ctx, &batch).Close()
		})
		if err != nil {
			return fmt.Errorf("phone backfill: %w", err)
		}
		total += batch.Len()
		if batch.Len() < 500 {
			break
		}
	}
	slog.Info("phone backfill", "students", total)
	return nil
}

// sweepRewardDescriptions sanitizes stored reward descriptions in place
// (SEC-006 migrate-time sweep): rows written before write-time sanitization
// existed may carry raw markup. Idempotent — a second run changes zero
// rows — and reports both counts in the migrate log.
func sweepRewardDescriptions(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `select id, coalesce(description,'') from rewards where description is not null and description <> ''`)
	if err != nil {
		return fmt.Errorf("reward sweep read: %w", err)
	}
	type rewardRow struct {
		id          int64
		description string
	}
	var pending []rewardRow
	for rows.Next() {
		var r rewardRow
		if err := rows.Scan(&r.id, &r.description); err != nil {
			rows.Close()
			return fmt.Errorf("reward sweep scan: %w", err)
		}
		pending = append(pending, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reward sweep read: %w", err)
	}
	changed := 0
	for _, r := range pending {
		cleaned := service.SanitizeRichText(r.description)
		if cleaned == r.description {
			continue
		}
		if _, err := pool.Exec(ctx, `update rewards set description = $2 where id = $1`, r.id, cleaned); err != nil {
			return fmt.Errorf("reward sweep update %d: %w", r.id, err)
		}
		changed++
	}
	slog.Info("reward description sweep", "scanned", len(pending), "sanitized", changed)
	return nil
}

func main() {
	if err := run(); err != nil {
		slog.Error("migrate failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	command := "up"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	appCfg, err := cmdutil.LoadConfig()
	if err != nil {
		return err
	}
	dsn := appCfg.DatabaseURL

	source, err := iofs.New(db.Migrations, "migrations")
	if err != nil {
		return fmt.Errorf("embedded migrations: %w", err)
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("database url: %w", err)
	}
	// One session holds the release lock, the second runs the backfill and sweep.
	cfg.MaxConns = 2

	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()

	// golang-migrate's postgres driver wants a database/sql connection, so the
	// pgx pool is opened through its stdlib adapter rather than twice.
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	conn, err := sqlDB.Conn(context.Background())
	if err != nil {
		return fmt.Errorf("migration connection: %w", err)
	}
	defer conn.Close()

	// The driver's lock covers individual Migrate/Up calls only. Serialize
	// from version selection through backfill and sweep so a second runner
	// cannot target 23 after the first has advanced past it. This dedicated
	// session ends at pool.Close. Use the two-int namespace, separate from
	// the driver's bigint lock.
	if _, err := conn.ExecContext(context.Background(), "select pg_advisory_lock(1128811339, 1)"); err != nil {
		return fmt.Errorf("release lock: %w", err)
	}

	driver, err := postgres.WithConnection(context.Background(), conn, &postgres.Config{})
	if err != nil {
		return fmt.Errorf("migration driver: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", source, "postgres", driver)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer m.Close()

	switch command {
	case "force":
		// Recovery from a dirty version (e.g. a guarded down-migration
		// refused): set the version without running migrations.
		if len(os.Args) < 3 {
			return fmt.Errorf("force requires a version: migrate force <n>")
		}
		n, err := strconv.Atoi(os.Args[2])
		if err != nil {
			return fmt.Errorf("force version: %w", err)
		}
		if err := m.Force(n); err != nil {
			return fmt.Errorf("force: %w", err)
		}
		slog.Info("forced version", "version", n)
		return nil
	case "up":
		// SEC-002: phones move from plaintext to keyed-hash + encrypted
		// form between 0023 and 0024. Stop at 23, backfill with the
		// deployment secret, then continue (0024 refuses un-backfilled rows).
		v, dirty, verr := m.Version()
		if verr != nil && !errors.Is(verr, migrate.ErrNilVersion) {
			return verr
		}
		if !dirty && (errors.Is(verr, migrate.ErrNilVersion) || v < 23) {
			if merr := m.Migrate(23); merr != nil && !errors.Is(merr, migrate.ErrNoChange) {
				return fmt.Errorf("migrate to 23 (pre-backfill): %w", merr)
			}
			if berr := backfillPhones(context.Background(), pool, appCfg); berr != nil {
				return berr
			}
		} else if !dirty && v == 23 {
			if berr := backfillPhones(context.Background(), pool, appCfg); berr != nil {
				return berr
			}
		}
		err = m.Up()
	case "down":
		err = m.Steps(-1)
	case "version":
		v, dirty, verr := m.Version()
		if verr != nil && !errors.Is(verr, migrate.ErrNilVersion) {
			return verr
		}
		slog.Info("version", "version", v, "dirty", dirty)
		return nil
	default:
		return fmt.Errorf("unknown command %q: up, down, force <n> or version", command)
	}

	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		v, dirty, _ := m.Version()
		return fmt.Errorf("%s failed at version %d (dirty %v): %w", command, v, dirty, err)
	}

	v, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return err
	}
	if command == "up" {
		if serr := sweepRewardDescriptions(context.Background(), pool); serr != nil {
			return serr
		}
	}

	slog.Info("migrated", "version", v, "dirty", dirty)
	return nil
}
