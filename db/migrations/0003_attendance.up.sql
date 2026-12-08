-- 0003_attendance: QR rotations and check-ins.

create table qr_rotations (
  session_id bigint not null references attendance_sessions(id) on delete cascade,
  rotation   smallint not null,
  issued_at  timestamptz not null default now(),
  expires_at timestamptz not null,
  issued_by  uuid references users(id),
  primary key (session_id, rotation),
  constraint rotation_positive check (rotation >= 0)
);

create table checkins (
  id            bigserial primary key,
  session_id    bigint not null references attendance_sessions(id) on delete cascade,
  student_id    uuid not null references students(id),
  checked_in_at timestamptz not null default now(),
  source        text not null default 'qr' check (source in ('qr','manual','import')),
  qr_rotation   smallint,
  actor_id      uuid references users(id),
  note          text,
  constraint checkin_unique unique (session_id, student_id),
  constraint manual_checkin_needs_note check (
    source <> 'manual' or (note is not null and length(btrim(note)) >= 3)
  ),
  constraint manual_checkin_needs_actor check (source <> 'manual' or actor_id is not null)
);
create index checkins_student_idx on checkins (student_id, checked_in_at desc);

create table absence_notes (
  id         bigserial primary key,
  session_id bigint not null references attendance_sessions(id) on delete cascade,
  student_id uuid not null references students(id),
  note       text not null,
  actor_id   uuid not null references users(id),
  created_at timestamptz not null default now(),
  constraint absence_unique unique (session_id, student_id)
);
