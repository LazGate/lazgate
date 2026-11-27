-- +goose Up
alter table transport_outbox_messages add column attempts bigint not null default 0;

-- +goose Down
alter table transport_outbox_messages drop column attempts;
