-- +goose Up
create table admin_notifications (
 id {{uuid "id"}} not null primary key,
 source_key text not null unique,
 kind text not null,
 phase text not null,
 subject text not null,
 problem_id {{uuid "problem_id"}},
 node_id {{uuid "node_id"}},
 operation_id {{uuid "operation_id"}},
 created_ms bigint not null
);
create index admin_notifications_order on admin_notifications(created_ms,id);
create table admin_notification_reads (
 notification_id {{uuid "notification_id"}} not null references admin_notifications(id) on delete cascade,
 admin_id {{uuid "admin_id"}} not null,
 primary key(admin_id,notification_id)
);
create index admin_notification_reads_notification on admin_notification_reads(notification_id);
-- +goose Down
drop table admin_notification_reads;
drop table admin_notifications;
