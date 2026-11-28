-- Initial schema for clean installations.
-- +goose Up
-- +goose StatementBegin
CREATE TABLE transport_key_verifier (id integer primary key, verifier text not null);

CREATE TABLE "transport_outbox_messages" (
  actor_id {{uuid "actor_id"}} not null,
  id {{uuid "id"}} not null,
  type text not null,
  status text not null,
  available_at_ms bigint not null,
  expiration_base_ms bigint not null check(expiration_base_ms > 0),
  created_at_ms bigint not null,
  terminal_at_ms bigint,
  payload {{binary}},
  result {{binary}},
  error text not null default '', attempts bigint not null default 0,
  primary key(actor_id,id)
);

CREATE TABLE transport_processed_messages (
  actor_id {{uuid "actor_id"}} not null,
  id {{uuid "id"}} not null,
  type text not null,
  status text not null check(status in ('processing','unprocessed','succeeded','failed')),
  result {{binary}},
  error text not null default '',
  processed_at_ms bigint not null,
  primary key(actor_id,id)
);

CREATE INDEX idx_transport_outbox_lease on transport_outbox_messages(actor_id,status,available_at_ms,id);

CREATE INDEX idx_transport_outbox_expiry on transport_outbox_messages(status,expiration_base_ms);

CREATE INDEX idx_transport_outbox_cleanup on transport_outbox_messages(status,type,terminal_at_ms);

CREATE INDEX idx_transport_outbox_actor_expiry on transport_outbox_messages(actor_id,status,expiration_base_ms);

CREATE INDEX idx_transport_outbox_id on transport_outbox_messages(id);

CREATE INDEX idx_transport_outbox_actor_expiration_base on transport_outbox_messages(actor_id,status,type,expiration_base_ms);

CREATE INDEX idx_transport_outbox_actor_type_available on transport_outbox_messages(actor_id,status,type,available_at_ms);

CREATE INDEX idx_transport_processed_cleanup on transport_processed_messages(status,type,processed_at_ms);

CREATE INDEX idx_transport_processed_type_time on transport_processed_messages(type,processed_at_ms);


-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE "transport_processed_messages";
DROP TABLE "transport_outbox_messages";
DROP TABLE "transport_key_verifier";
-- +goose StatementEnd
