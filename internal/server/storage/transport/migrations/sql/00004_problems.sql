-- +goose Up
create table server_problems (
  id {{uuid "id"}} not null primary key,
  correlation_key text unique,
  kind text not null,
  subject text not null,
  node_id {{uuid "node_id"}},
  operation_id {{uuid "operation_id"}},
  detail text not null,
  state text not null check(state in ('active','resolved','closed')),
  first_ms bigint not null,
  last_ms bigint not null,
  occurrences bigint not null,
  closed_ms bigint,
  closed_by text not null default '',
  resolution text not null default '',
  is_condition integer not null default 0,
  observation_token text not null default ''
);
create index server_problems_order on server_problems(state,last_ms,id);
create index server_problems_expiry on server_problems(closed_ms);
-- A closed condition retains its latch even after its visible history expires.
create table server_problem_suppressions (
  correlation_key text not null primary key
);

-- +goose Down
drop table server_problem_suppressions;
drop table server_problems;
