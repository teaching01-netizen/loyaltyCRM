create table if not exists campaign_import_receipts(operation_id uuid not null, student_id uuid not null references students(id), primary key(operation_id,student_id));
