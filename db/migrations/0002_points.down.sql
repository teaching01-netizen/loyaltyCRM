drop trigger if exists students_seed_balance on students;
drop function if exists seed_point_balance();
drop trigger if exists points_ledger_immutable on points_ledger;
drop function if exists forbid_ledger_mutation();
drop table if exists point_balances;
drop table if exists points_ledger;
