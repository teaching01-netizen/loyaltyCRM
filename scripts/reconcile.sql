-- Reconciliation gates G1-G10 (plan section 10) for a -keep-staging load.
-- Run: psql -d <db> -f scripts/reconcile.sql
-- All "expect" values are derived from staging (lake-derived), not hardcoded,
-- because the lake grows between rehearsal and cutover delta loads.
\echo === G1 counts: target vs staged ===
SELECT 'roles' AS entity, (SELECT count(*) FROM roles) AS target, (SELECT count(*) FROM mig.stg_roles) AS staged;
SELECT 'users', (SELECT count(*) FROM users), (SELECT count(*) FROM mig.stg_users);
SELECT 'campaigns', (SELECT count(*) FROM campaigns), (SELECT count(*) FROM mig.stg_campaigns);
SELECT 'students', (SELECT count(*) FROM students), (SELECT count(*) FROM mig.stg_students);
SELECT 'courses', (SELECT count(*) FROM courses), (SELECT count(*) FROM mig.stg_courses);
SELECT 'course_campaigns', (SELECT count(*) FROM course_campaigns), (SELECT count(*) FROM mig.stg_course_campaigns);
SELECT 'enrollments', (SELECT count(*) FROM enrollments), (SELECT count(*) FROM mig.stg_enrollments);
SELECT 'rewards', (SELECT count(*) FROM rewards), (SELECT count(*) FROM mig.stg_rewards);
SELECT 'redemptions', (SELECT count(*) FROM redemptions), (SELECT count(*) FROM mig.stg_redemptions);
SELECT 'sessions', (SELECT count(*) FROM attendance_sessions), (SELECT count(*) FROM mig.stg_sessions);
SELECT 'checkins', (SELECT count(*) FROM checkins), (SELECT count(*) FROM mig.stg_checkins);
SELECT 'ledger', (SELECT count(*) FROM points_ledger), (SELECT count(*) FROM mig.stg_ledger);

\echo === G2 distinct natural keys (expect 0 dup groups) ===
SELECT 'wcode_dups', count(*) FROM (SELECT wcode FROM students GROUP BY wcode HAVING count(*)>1) x;
SELECT 'email_dups', count(*) FROM (SELECT email FROM users GROUP BY email HAVING count(*)>1) x;
SELECT 'campaign_code_dups', count(*) FROM (SELECT code FROM campaigns WHERE code IS NOT NULL GROUP BY code HAVING count(*)>1) x;

\echo === G3 balances: vs ledger (expect 0 mismatch / 0 negative), vs old CurrentPoint (expect ~99 drift at full load) ===
SELECT 'mismatch_vs_ledger', count(*) FROM point_balances b
 WHERE b.balance <> COALESCE((SELECT sum(points) FROM points_ledger l WHERE l.student_id=b.student_id),0);
SELECT 'negative_balances', count(*) FROM point_balances WHERE balance < 0;
SELECT 'variance_vs_old_current', count(*) FROM mig.stg_expected_balances e
 JOIN point_balances b ON b.student_id = e.student_id::uuid
 WHERE b.balance <> e.old_current_point::integer;

\echo === G4 redemptions by status + historical redemption ledger rows (expect 0) ===
SELECT status, count(*) FROM redemptions GROUP BY status ORDER BY status;
SELECT 'redemption_origin_ledger_rows', count(*) FROM points_ledger WHERE origin='redemption';

\echo === G5 FK orphans (expect 0; constraints should already guarantee) ===
SELECT 'enrollments_no_student', count(*) FROM enrollments e LEFT JOIN students s ON s.id=e.student_id WHERE s.id IS NULL;
SELECT 'ledger_no_campaign', count(*) FROM points_ledger l LEFT JOIN campaigns c ON c.id=l.campaign_id WHERE l.campaign_id IS NOT NULL AND c.id IS NULL;
SELECT 'ledger_no_course', count(*) FROM points_ledger l LEFT JOIN courses c ON c.id=l.course_id WHERE l.course_id IS NOT NULL AND c.id IS NULL;
SELECT 'ledger_no_session', count(*) FROM points_ledger l LEFT JOIN attendance_sessions s ON s.id=l.session_id WHERE l.session_id IS NOT NULL AND s.id IS NULL;
SELECT 'sessions_no_campaign', count(*) FROM attendance_sessions s LEFT JOIN campaigns c ON c.id=s.campaign_id WHERE c.id IS NULL;
SELECT 'checkins_no_session', count(*) FROM checkins k LEFT JOIN attendance_sessions s ON s.id=k.session_id WHERE s.id IS NULL;

\echo === G7 class linkage (expect session_id NOT NULL for all class rows) ===
SELECT origin, count(*) AS rows, count(session_id) AS with_session FROM points_ledger GROUP BY origin ORDER BY origin;

\echo === G9 media (expect staged image refs with files present in media_assets) ===
SELECT 'media_assets', count(*) FROM media_assets;
SELECT 'students_with_avatar', count(*) FROM students WHERE avatar_url IS NOT NULL;
SELECT 'courses_with_image', count(*) FROM courses WHERE image_url IS NOT NULL;
SELECT 'rewards_with_image', count(*) FROM rewards WHERE image_url IS NOT NULL;