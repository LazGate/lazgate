-- +goose Up
DROP TABLE runtime_commands;

-- +goose Down
CREATE TABLE runtime_commands (
  id {{uuid "id"}} not null primary key,
  agent_installation_id {{uuid "agent_installation_id"}} not null references agent_installations(id),
  type text not null,
  payload text not null default '',
  status text not null,
  result text not null default '',
  error text not null default '',
  issued_at text not null,
  expires_at text,
  updated_at text not null
);
CREATE INDEX idx_runtime_commands_installation_status on runtime_commands(agent_installation_id, status, issued_at);
