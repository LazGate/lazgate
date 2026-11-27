-- +goose Up
create index idx_transport_outbox_id on transport_outbox_messages(id);

-- +goose Down
drop index if exists idx_transport_outbox_id;
