# 03 Database

PostgreSQL 16+. Read [README.md](README.md) first, then [02-backend.md](02-backend.md) section 4, which is the code that depends on this schema.

## 1. Principles

1. **The ledger is the source of truth for points; the balance is a cache.** Both are written in one transaction, and a reconciliation query proves they agree.
2. **Append, never update, never delete.** Awards, corrections and check-ins are events. The database enforces this with triggers, not with convention.
3. **Constraints do the work that the UI would otherwise have to.** A duplicate check-in, a negative balance, a limit breach: all refused by Postgres, so no code path can bypass them.
4. **Identity is a UUID; the W-code is a display value.** Every foreign key is a UUID. No screen shows a UUID.
5. **`timestamptz` everywhere, `Asia/Bangkok` for display.** The database stores instants; the client renders Buddhist-era dates.
6. **Money-like numbers are integers.** Points are `integer`, never `numeric`, never `float`.

## 2. Entity map

```
users ──< auth_sessions
  │
  ├──< audit_log
  │
  └── actor on ──< points_ledger >── students
                                    │
courses ──< attendance_sessions ────┤
   │            │                   │
   │            ├──< qr_rotations   │
   │            └──< checkins >─────┘
   │
   ├──< enrollments >── students
   └──< course_campaigns >── campaigns ──< points_ledger

students ──< point_balances (1:1)
         └──< redemptions >── rewards
         └──< absence_notes >── attendance_sessions
roles ──< users
```

Note the naming collision to avoid: Warwick calls a class meeting a "campaign" (`dCampaingID`) and the admin also calls a class an "attendance". Here, **`attendance_sessions`** is the class meeting, and **`campaigns`** is a point rule. The two are linked by `attendance_sessions.campaign_id`. One name, one meaning, everywhere.

## 3. Schema

### 3.1 Identity and auth

```sql
create extension if not exists pgcrypto;

create table roles (
  id          bigserial primary key,
  name        text not null unique,
  permissions text[] not null default '{}',
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);

create table users (
  id             uuid primary key default gen_random_uuid(),
  email          citext not null unique,
  full_name      text   not null,
  password_hash  text   not null,                 -- argon2id PHC string
  role_id        bigint not null references roles(id),
  is_active      boolean not null default true,
  created_at     timestamptz not null default now(),
  created_by     uuid references users(id),
  updated_at     timestamptz not null default now(),
  updated_by     uuid references users(id),
  must_change_password boolean not null default false
);

create table auth_sessions (
  id          text primary key,                    -- 32 random bytes, base64url
  user_id     uuid not null references users(id) on delete cascade,
  csrf_token  text not null,
  created_at  timestamptz not null default now(),
  last_seen_at timestamptz not null default now(),
  expires_at  timestamptz not null,
  ip          inet,
  user_agent  text
);
create index on auth_sessions (user_id);
create index on auth_sessions (expires_at);

create table login_attempts (
  id          bigserial primary key,
  email       citext,
  ip          inet not null,
  succeeded   boolean not null,
  at          timestamptz not null default now()
);
create index on login_attempts (ip, at desc);
```

### 3.2 Students

```sql
create table students (
  id             uuid primary key default gen_random_uuid(),
  wcode          text not null unique check (wcode ~ '^W[0-9]{6}$'),
  first_name_en  text not null,
  last_name_en   text not null,
  nickname       text,
  full_name      text generated always as (first_name_en || ' ' || last_name_en) stored,
  school         text,
  -- Phone material at rest (migrations 0023/0024): plaintext columns are
  -- dropped. Keyed hashes verify a login by recomputation; encrypted copies
  -- exist for admin masking and bundle export.
  phone_hash        text,
  parent_phone_hash text,
  phone_enc         text,
  parent_phone_enc  text,
  avatar_url     text,
  is_active      boolean not null default true,
  terminated_at  timestamptz,
  expires_at     timestamptz,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now()
);

-- Search by W-code, name or nickname in one index-backed query.
create extension if not exists pg_trgm;
create index on students using gin (full_name gin_trgm_ops);
create index on students using gin (nickname  gin_trgm_ops);
create index on students (wcode text_pattern_ops);
```

The W-code check constraint is deliberate: the pattern is `W` plus six digits, and a mistyped code is a support ticket at best and the wrong student at worst.

### 3.3 Campaigns (point rules)

```sql
create table campaigns (
  id               bigserial primary key,
  code             text unique,                    -- C0066, optional
  name             text not null,
  kind             text not null check (kind in ('attendance','enrollment','normal','specify_course')),
  points           integer not null check (points > 0),
  limit_per_student integer check (limit_per_student is null or limit_per_student > 0),
  is_active        boolean not null default true,
  created_at       timestamptz not null default now()
);
```

`limit_per_student` null means unlimited, which is what the Warwick admin shows as a blank Limit field.

### 3.4 Courses, enrolment, sessions

```sql
create table courses (
  id             bigserial primary key,
  name           text not null,
  detail         text,
  image_url      text,
  teacher_id     uuid references users(id),
  starts_on      date not null,
  ends_on        date not null check (ends_on >= starts_on),
  is_active      boolean not null default true,
  limit_participation_points integer check (limit_participation_points is null or limit_participation_points > 0),
  created_at     timestamptz not null default now(),
  check (ends_on - starts_on < 400)
);

create table course_campaigns (
  course_id   bigint not null references courses(id) on delete cascade,
  campaign_id bigint not null references campaigns(id),
  purpose     text not null check (purpose in ('enrollment','attendance','other')),
  primary key (course_id, campaign_id, purpose)
);

create table enrollments (
  course_id  bigint not null references courses(id) on delete cascade,
  student_id uuid   not null references students(id),
  enrolled_at timestamptz not null default now(),
  enrolled_by uuid references users(id),
  primary key (course_id, student_id)
);

create table attendance_sessions (
  id          bigserial primary key,
  course_id   bigint not null references courses(id) on delete cascade,
  campaign_id bigint not null references campaigns(id),
  seq         smallint not null,                   -- 1..N within the course
  name        text not null,                       -- "Class Attendance 3"
  starts_at   timestamptz,
  ends_at     timestamptz,
  status      text not null default 'scheduled'
              check (status in ('scheduled','live','closed','cancelled')),
  closed_at   timestamptz,
  closed_by   uuid references users(id),
  created_at  timestamptz not null default now(),
  unique (course_id, seq)
);
create index on attendance_sessions (course_id, status);
```

`unique (course_id, seq)` means a course cannot have two "Class Attendance 3". The `campaign_id` is the attendance campaign, which is the key the award path uses. Both are on the row, which is what removes Warwick's trap of passing the wrong one.

### 3.5 Check-ins

```sql
create table checkins (
  id         bigserial primary key,
  session_id bigint not null references attendance_sessions(id) on delete cascade,
  student_id uuid   not null references students(id),
  checked_in_at timestamptz not null default now(),
  source     text not null default 'qr' check (source in ('qr','manual','import','login')),
  qr_rotation smallint,                            -- which rotation the token carried; null for login
  actor_id   uuid references users(id),            -- set for manual corrections only
  note       text,                                 -- required for manual
  unique (session_id, student_id)
);
create index on checkins (student_id);

-- A manual entry names its author and its reason:
-- manual_checkin_needs_note: source <> 'manual' or length(btrim(note)) >= 3
-- manual_checkin_needs_actor: source <> 'manual' or actor_id is not null
```

The unique constraint is the idempotency guarantee for check-in. `ON CONFLICT DO NOTHING` in the service turns a duplicate scan into a no-op instead of an error.

`source` plus `actor_id` plus `note` is what makes a staff correction honest: the row says a human put it there and why. This is the capability the Warwick system lacked, and the reason the design doc's "cannot fabricate a check-in" rule is now obsolete.

A manual check-in with no note is refused:

```sql
alter table checkins add constraint manual_needs_note
  check (source <> 'manual' or (note is not null and length(btrim(note)) >= 3));
```

### 3.6 QR tokens

```sql
create table qr_rotations (
  session_id   bigint not null references attendance_sessions(id) on delete cascade,
  rotation     smallint not null,
  issued_at    timestamptz not null default now(),
  expires_at   timestamptz not null,
  issued_by    uuid references users(id),
  primary key (session_id, rotation)
);
```

The token itself is stateless (HMAC), so this table exists for two reasons: to know which rotation is current, and to make a superseded token rejectable even inside its own TTL. Rows are tiny (one per rotation per class) and are replaced on reopen/restart; no scheduled prune exists yet (listed in the review follow-ups: prune rows of non-live sessions older than a day).

### 3.7 Points

```sql
create table points_ledger (
  id            bigserial primary key,
  student_id    uuid not null references students(id),
  points        integer not null check (points <> 0),
  origin        text not null check (origin in ('class','campaign','adjustment','redemption')),
  campaign_id   bigint references campaigns(id),
  course_id     bigint references courses(id),
  session_id    bigint references attendance_sessions(id),
  reward_id     bigint,                            -- FK added after rewards
  redemption_id bigint references redemptions(id), -- the redemption a spend/refund backs (migration 0008)
  campaign_limit integer check (campaign_limit is null or campaign_limit > 0), -- limit in force (0006)
  description   text not null,
  corrects_entry_id bigint references points_ledger(id),
  actor_id      uuid references users(id),
  created_at    timestamptz not null default now(),
  check (
    (origin = 'class'      and session_id is not null and campaign_id is not null) or
    (origin = 'campaign'   and campaign_id is not null) or
    (origin = 'adjustment') or
    (origin = 'redemption' and reward_id is not null)
  ),
  check (corrects_entry_id is null or corrects_entry_id <> id)
);
create index on points_ledger (student_id, created_at desc, id desc);
create index on points_ledger (session_id) where session_id is not null;
create index on points_ledger (corrects_entry_id) where corrects_entry_id is not null;
create index on points_ledger (created_at desc, id desc); -- global movement page

create table point_balances (
  student_id uuid primary key references students(id) on delete cascade,
  balance    integer not null default 0 check (balance >= 0),
  updated_at timestamptz not null default now()
);
```

Append-only, enforced:

```sql
create or replace function forbid_ledger_mutation() returns trigger language plpgsql as $$
begin
  raise exception 'points_ledger is append-only; write a correction row instead'
    using errcode = 'restrict_violation';
end $$;

create trigger points_ledger_immutable
  before update or delete on points_ledger
  for each row execute function forbid_ledger_mutation();
```

The `balance >= 0` check is the database refusing to let a bug spend points that are not there. The service also checks it, and the constraint is what makes the service's check trustworthy.

The partial uniqueness that prevents a double award from a campaign limit of one:

```sql
create unique index points_ledger_one_per_campaign
  on points_ledger (student_id, campaign_id)
  where origin = 'campaign' and corrects_entry_id is null and campaign_limit = 1;
```

When `limit_per_student = 1`, the service relies on this index (each campaign award carries the limit that was in force on its row); a concurrent double award fails the second insert instead of racing a `SELECT COUNT`. For limits greater than one, the row lock in the service is the guard, because a partial index cannot count.

### 3.8 Rewards and redemption

```sql
create table rewards (
  id           bigserial primary key,
  name         text not null,
  description  text,
  image_url    text,
  points       integer not null check (points > 0),
  starts_on    date not null,
  ends_on      date not null check (ends_on >= starts_on),
  is_active    boolean not null default true,
  ordering     integer not null default 0,
  created_at   timestamptz not null default now()
);

alter table points_ledger
  add constraint points_ledger_reward_fk
  foreign key (reward_id) references rewards(id);

create table redemptions (
  id           bigserial primary key,
  student_id   uuid not null references students(id),
  reward_id    bigint not null references rewards(id),
  points       integer not null check (points > 0),  -- snapshot at redemption time
  status       text not null default 'awaiting'
               check (status in ('awaiting','delivered','rejected','cancelled')),
  reason       text,
  created_at   timestamptz not null default now(),
  resolved_at  timestamptz,
  resolved_by  uuid references users(id),
  check (status <> 'rejected' or (reason is not null and length(btrim(reason)) >= 3))
);
create index on redemptions (status, created_at);
create index on redemptions (student_id);
```

`points` is a snapshot, not a join to `rewards.points`, because a reward's price changes and a redemption must not. This is the same reasoning the Warwick data model documents.

Rejecting without a reason is refused by the check constraint, which is why the UI makes the reason a required field in the sheet rather than a nicety.

### 3.9 Absences and audit

```sql
create table absence_notes (
  id         bigserial primary key,
  session_id bigint not null references attendance_sessions(id) on delete cascade,
  student_id uuid   not null references students(id),
  note       text   not null,
  actor_id   uuid references users(id) not null,
  created_at timestamptz not null default now(),
  unique (session_id, student_id)
);

create table audit_log (
  id         bigserial primary key,
  actor_id   uuid references users(id),
  action     text not null,
  entity     text not null,
  entity_id  text not null,
  before     jsonb,
  after      jsonb,
  at         timestamptz not null default now(),
  request_id text
);
create index on audit_log (entity, entity_id, at desc);
create index on audit_log (actor_id, at desc);
```

`audit_log` is written by the service for every mutation that a human could be asked about: an award, a correction, a manual check-in, a redemption status change, a role change. It is not a generic trigger-based CDC log; it records intent.

## 4. The queries that matter

### 4.1 The roster, in one round trip

This is the screen. One query, no N+1, no client-side joining. It returns each enrolled active student with their balance, check-in row and the two eligibility counts (class-origin points in this session, automatic campaign awards in this session), all filtered the way the award path counts them (`corrects_entry_id is null`).

There is deliberately **no `can_award` column in SQL**: an earlier draft computed one here, and it drifted from the award path. The query answers what happened, and `service.Eligibility` (over `domain.EvaluateAward`) turns it into `CanAward` with the same rule the write path enforces — session status, the two caps, whether the student checked in (required for a closed class), and whether the student's account is active and unexpired. `TestRosterAndAwardAgreeOnEligibility` pins the agreement across the full matrix.

```sql
-- The counts both surfaces share (roster lateral joins):
select coalesce(sum(l.points), 0)::int
from points_ledger l
where l.student_id = s.id and l.session_id = sess.id and l.origin = 'class'
  and l.corrects_entry_id is null;          -- corrected awards still count

select count(*)::int
from points_ledger l
where l.student_id = s.id and l.campaign_id = sess.campaign_id
  and l.session_id = sess.id and l.actor_id is null
  and l.corrects_entry_id is null;          -- the scan's automatic award
```

### 4.2 The ledger, month-scoped

```sql
-- name: LedgerMonth :many
select l.id, l.created_at, l.points, l.origin, l.description,
       cam.name as campaign_name, co.name as course_name, r.name as reward_name,
       l.corrects_entry_id
from points_ledger l
left join campaigns cam on cam.id = l.campaign_id
left join courses   co  on co.id  = l.course_id
left join rewards   r   on r.id   = l.reward_id
where l.student_id = $1
  and l.created_at >= $2 and l.created_at < $3
order by l.created_at desc, l.id desc;
```

The month range is computed in Go in `Asia/Bangkok` and passed as two instants, so the boundary is the same for every client.

### 4.3 Reconciliation, run in CI and on a schedule

```sql
-- name: BalanceDrift :many
select b.student_id, b.balance, coalesce(sum(l.points), 0)::int as ledger_sum
from point_balances b
left join points_ledger l on l.student_id = b.student_id
group by b.student_id, b.balance
having b.balance <> coalesce(sum(l.points), 0);
```

This query must return zero rows. It is the assertion that the cache equals the truth, and it is the first thing to run when a points number looks wrong.

## 5. Indexes and why

| Index | Serves |
|---|---|
| `students (wcode text_pattern_ops)` | Prefix search by W-code, which is how a coordinator looks up a student |
| `students gin (full_name, nickname)` | The one search field matching English name, Thai name and nickname |
| `enrollments (course_id, student_id)` PK | The roster join |
| `checkins (session_id, student_id)` unique | Idempotent check-in, and the roster's left join |
| `points_ledger (student_id, created_at desc)` | The ledger screen |
| `points_ledger (session_id)` partial | The roster's lateral sum |
| `points_ledger_one_per_campaign` partial unique | The limit-of-one rule, enforced by the database |
| `redemptions (status, created_at)` | The queue, oldest first |

No index on `students.full_name` with a btree: it would only serve an exact match nobody performs.

## 6. Migration and seeding

- `golang-migrate`, files embedded in the binary, numbered `0001_init.up.sql` upward. Every migration has a real `down`.
- Migrations run in the release step: `cmd/migrate up`. Never on boot.
- A migration that adds a column does it in two steps across two releases (nullable, backfill, then `NOT NULL`) so a rolling deploy never sees a missing value.
- `cmd/seed` creates the staff bootstrap accounts (with generated must-change passwords when none are configured) and, in dev only, a demo term with demo students, courses and campaigns. It is idempotent by email and by the demo term's keys. It writes no points.

## 7. Backup and recovery

- Managed Postgres with point-in-time recovery, 7 days minimum. The ledger is the only data that cannot be reconstructed, so the retention decision is about that table.
- A nightly `pg_dump --schema-only` into the repo's release artifacts, so a schema is always readable without a database.
- The reconciliation query runs nightly; a non-empty result pages someone, because a drifting balance is a data-integrity incident, not a display bug.

## 8. What we deliberately do not do

- No soft deletes on `students` or `courses`. `is_active` is the flag; a deleted student would break the ledger's foreign keys and the audit trail's meaning.
- No `points_ledger` updates or deletes. The trigger refuses them.
- No `numeric` for points. Integers, always.
- No `timestamptz`-free columns. No `timestamp` without a zone anywhere.
- No triggers for business logic beyond the two guards (immutability, and `updated_at`). Rules live in the service, constraints live in the database, and the split is deliberate.
- No row-level security yet. One tenant, one school. If this ever serves multiple schools, RLS on `course_id` is the first thing to add, and it is a schema decision that should be made before the second school exists.
- No full-text search extension. Trigram similarity is enough for names.
