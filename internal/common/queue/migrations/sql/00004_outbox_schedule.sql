-- +goose Up
create index idx_transport_outbox_actor_expiry on transport_outbox_messages(actor_id,status,expires_at_ms);

-- +goose Down
drop index if exists idx_transport_outbox_actor_expiry;
