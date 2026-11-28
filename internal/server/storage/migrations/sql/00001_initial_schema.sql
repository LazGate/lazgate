-- Initial schema for clean installations.
-- +goose Up
-- +goose StatementBegin
CREATE TABLE policy_tags (
  id {{uuid "id"}} not null primary key,
  slug text not null unique,
  name text not null,
  allowed_node_ids text not null default '[]',
  connection_limit integer not null,
  status text not null,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE users (
  id {{uuid "id"}} not null primary key,
  username text not null,
  display_name text not null default '',
  status text not null,
  created_at text not null,
  updated_at text not null
, "system_user" INTEGER NOT NULL DEFAULT 0 CHECK("system_user" IN (0,1)));

CREATE TABLE user_policy_tags (
  id {{uuid "id"}} not null primary key,
  user_id {{uuid "user_id"}} not null references users(id),
  tag_id {{uuid "tag_id"}} not null references policy_tags(id),
  created_at text not null,
  unique(user_id, tag_id)
);

CREATE TABLE user_portal_tokens (
  id {{uuid "id"}} not null primary key,
  user_id {{uuid "user_id"}} not null references users(id),
  token_encrypted text not null,
  token_hash {{binary32 "token_hash"}} not null unique,
  status text not null,
  expires_at text,
  last_used_at text,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE nodes (
  id {{uuid "id"}} not null primary key,
  name text not null unique,
  type text not null,
  region text not null default '',
  status text not null,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE node_instances (
  id {{uuid "id"}} not null primary key,
  node_id {{uuid "node_id"}} not null references nodes(id),
  host text not null,
  ssh_port integer not null default 22,
  ssh_user text not null default '',
  ssh_key text not null default '',
  status text not null,
  created_at text not null,
  updated_at text not null,
  activated_at text,
  retired_at text
);

CREATE TABLE agent_installations (
  id {{uuid "id"}} not null primary key,
  node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
  agent_type text not null,
  status text not null,
  certificate_fingerprint_sha256 {{binary32 "certificate_fingerprint_sha256"}} not null unique,
  certificate_serial text not null default '',
  certificate_not_before text,
  certificate_not_after text,
  created_at text not null,
  updated_at text not null,
  unique(id, node_instance_id)
);

CREATE TABLE connections (
  id {{uuid "id"}} not null primary key,
  user_id {{uuid "user_id"}} not null references users(id),
  node_id {{uuid "node_id"}} not null references nodes(id),
  name text not null,
  protocol text not null,
  desired_status text not null,
  applied_status text not null,
  desired_version_ms bigint not null,
  applied_version_ms bigint not null default 0,
  last_error_id {{uuid "last_error_id"}},
  created_at text not null,
  updated_at text not null,
  unique(id, node_id)
);

CREATE TABLE amnezia_api_connection_refs (
  connection_id {{uuid "connection_id"}} not null primary key references connections(id),
  remote_id text not null,
  remote_name text not null default '',
  created_at text not null,
  updated_at text not null
);

CREATE TABLE amnezia_api_node_configs (
  node_id {{uuid "node_id"}} not null primary key references nodes(id),
  base_url text not null,
  api_key_encrypted text not null default '',
  created_at text not null,
  updated_at text not null
);

CREATE TABLE amneziawg_connection_materials (
	connection_id {{uuid "connection_id"}} not null primary key references connections(id),
	node_id {{uuid "node_id"}} not null references nodes(id),
  client_public_key text not null,
  client_private_key_encrypted text not null,
  preshared_key_encrypted text not null,
  assigned_ipv4 text not null,
  created_at text not null,
	updated_at text not null,
	foreign key(connection_id, node_id) references connections(id, node_id),
  unique(node_id, assigned_ipv4),
  unique(node_id, client_public_key)
);

CREATE TABLE amneziawg_node_configs (
  node_id {{uuid "node_id"}} not null primary key references nodes(id),
  endpoint_host text not null,
  endpoint_port integer not null check(endpoint_port between 1 and 65535),
  listen_port integer not null check(listen_port between 1 and 65535),
  server_ipv4 text not null,
  client_ipv4_cidr text not null,
  first_client_ipv4 text not null,
  last_client_ipv4 text not null,
  dns text not null,
  mtu integer not null check(mtu between 1 and 65535),
  persistent_keepalive integer not null check(persistent_keepalive between 0 and 65535),
  client_route_allowed_ips text not null,
  server_private_key_encrypted text not null,
  server_public_key text not null,
  jc integer not null check(jc between 0 and 65535),
  jmin integer not null check(jmin between 0 and 65535),
  jmax integer not null check(jmax between 0 and 65535),
  s1 integer not null check(s1 between 0 and 65535),
  s2 integer not null check(s2 between 0 and 65535),
  s3 integer not null check(s3 between 0 and 65535),
  s4 integer not null check(s4 between 0 and 65535),
  h1 text not null,
  h2 text not null,
  h3 text not null,
  h4 text not null,
  i1 text not null,
  i2 text not null,
  i3 text not null,
  i4 text not null,
  i5 text not null,
  timings_json text not null default '{}',
  random_trailers boolean not null default false,
  disable_cookies boolean not null default false,
  applied_config_version_ms bigint not null default 0,
  config_error_id {{uuid "config_error_id"}},
  client_route_mode text not null default '',
  client_excluded_routes text not null default '',
  config_version_ms bigint not null,
  created_at text not null,
  updated_at text not null, header_protection_key_encrypted TEXT NOT NULL DEFAULT '', content_padding_addition TEXT NOT NULL DEFAULT '', blocked_countries_json TEXT NOT NULL DEFAULT '[]', protect_internal BOOLEAN NOT NULL DEFAULT FALSE, outgoing_ipv6 boolean NOT NULL DEFAULT false,
  check(jmin <= jmax)
);

CREATE TABLE audit_logs (
  id {{uuid "id"}} not null primary key,
  actor text not null,
  action text not null,
  entity_type text not null,
  entity_id {{uuid "entity_id"}},
  details text not null default '',
  created_at text not null
);

CREATE TABLE connection_subscription_tokens (
  id {{uuid "id"}} not null primary key,
  connection_id {{uuid "connection_id"}} not null references connections(id),
  token_encrypted text not null,
  token_hash {{binary32 "token_hash"}} not null unique,
  status text not null,
  expires_at text,
  last_used_at text,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE connection_usage_totals (
  connection_id {{uuid "connection_id"}} not null primary key references connections(id),
  tx_bytes bigint not null default 0 check(tx_bytes >= 0),
  rx_bytes bigint not null default 0 check(rx_bytes >= 0),
  updated_at_ms bigint not null
);

CREATE TABLE hysteria2_connection_materials (
  connection_id {{uuid "connection_id"}} not null primary key references connections(id),
  password_encrypted text not null,
  password_hash text not null,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE hysteria_masquerade_filesets (
  id {{binary32 "id"}} not null primary key,
  archive_encrypted text not null,
  manifest_json text not null,
  created_at_ms bigint not null
);

CREATE TABLE hysteria2_node_configs (
  masquerade_fileset_id {{binary32 "masquerade_fileset_id"}} references hysteria_masquerade_filesets(id),
  applied_masquerade_fileset_id {{binary32 "applied_masquerade_fileset_id"}} references hysteria_masquerade_filesets(id),
  settings_encrypted text not null default '',
  applied_config_version_ms bigint not null default 0,
  config_error_id {{uuid "config_error_id"}},
  node_id {{uuid "node_id"}} not null primary key references nodes(id),
  endpoint_host text not null,
  endpoint_port integer not null check(endpoint_port between 1 and 65535),
  obfs_enabled integer not null default 0,
  obfs_type text not null default '',
  obfs_password_encrypted text not null default '',
  use_ipv6 integer not null default 0,
  masquerade_url text not null default '',
  config_version_ms bigint not null,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE node_online_connections (
 node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 native_auth_id text not null,
 connection_id {{uuid "connection_id"}} references connections(id),
 count integer not null,
 first_seen_at text not null,
 last_seen_at text not null, received_at_ms bigint not null default 0,
 primary key(node_instance_id, native_auth_id)
);

CREATE TABLE node_runtime (
  agent_installation_id {{uuid "agent_installation_id"}} not null primary key references agent_installations(id),
  node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
  agent_status text not null default 'offline',
  last_heartbeat_at text,
  agent_version text not null default '',
  protocol_version text not null default '',
  service_status text not null default '',
  recent_message text not null default '',
  updated_at text not null, heartbeat_interval_seconds integer not null default 20, collection_interval_seconds integer not null default 30,
  foreign key(agent_installation_id, node_instance_id) references agent_installations(id, node_instance_id)
);

CREATE TABLE node_status_intervals (
  id {{uuid "id"}} not null primary key,
  agent_installation_id {{uuid "agent_installation_id"}} not null references agent_installations(id),
  node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
  status text not null,
  started_at_ms bigint not null,
  ended_at_ms bigint,
  foreign key(agent_installation_id, node_instance_id) references agent_installations(id, node_instance_id)
);

CREATE TABLE user_activity (
    user_id {{uuid "user_id"}} NOT NULL PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    last_seen_ms BIGINT NOT NULL
);

CREATE TABLE application_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    payload TEXT NOT NULL
, revision bigint not null default 1);

CREATE TABLE telemetry_settings (id integer primary key, timezone text not null);

CREATE TABLE traffic_hourly (
 user_id {{uuid "user_id"}} not null references users(id), node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 bucket_start_ms bigint not null, bucket_end_ms bigint not null,
 rx_bytes bigint not null, tx_bytes bigint not null, connections_json text not null,
 aggregated boolean not null default false,
 primary key(bucket_start_ms,user_id,node_instance_id)
);

CREATE TABLE traffic_daily (
 user_id {{uuid "user_id"}} not null references users(id), node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 bucket_start_ms bigint not null, bucket_end_ms bigint not null,
 rx_bytes bigint not null, tx_bytes bigint not null, connections_json text not null,
 aggregated boolean not null default false,
 primary key(bucket_start_ms,user_id,node_instance_id)
);

CREATE TABLE traffic_monthly (
 user_id {{uuid "user_id"}} not null references users(id), node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 bucket_start_ms bigint not null, bucket_end_ms bigint not null,
 rx_bytes bigint not null, tx_bytes bigint not null, connections_json text not null,
 primary key(bucket_start_ms,user_id,node_instance_id)
);

CREATE TABLE "usage_records" (
 request_id {{uuid "request_id"}} not null,
 connection_id {{uuid "connection_id"}} not null references connections(id),
 node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 from_ms bigint not null,
 to_ms bigint not null,
 received_at_ms bigint not null,
 tx_bytes bigint not null check(tx_bytes >= 0),
 rx_bytes bigint not null check(rx_bytes >= 0),
 aggregated boolean not null default false,
 primary key(node_instance_id,request_id,connection_id)
);

CREATE TABLE "vpn_state_intervals" (
 id {{uuid "id"}} not null,
 agent_installation_id {{uuid "agent_installation_id"}} not null,
 node_instance_id {{uuid "node_instance_id"}} not null,
 status text not null,
 started_at_ms bigint not null,
 ended_at_ms bigint not null,
 primary key(node_instance_id,id),
 check(ended_at_ms > started_at_ms)
);

CREATE TABLE agent_settings_delivery (
 installation_id {{uuid "installation_id"}} not null primary key,
 bootstrap_payload text not null,
 scheduled_revision bigint not null,
 applied_revision bigint not null default 0
);

CREATE TABLE ssh_host_keys (
    host TEXT NOT NULL,
    port INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    public_key TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (host, port)
);

CREATE TABLE ddns_entries (
    id {{uuid "id"}} PRIMARY KEY,
    name TEXT NOT NULL,
    provider TEXT NOT NULL,
    domain TEXT NOT NULL,
    subdomain TEXT NOT NULL,
    token_encrypted TEXT NOT NULL,
    checked_ms BIGINT NOT NULL, zone_ref TEXT NOT NULL DEFAULT '',
    UNIQUE(provider, domain, subdomain)
);

CREATE TABLE ddns_default (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    entry_id {{uuid "entry_id"}} NOT NULL REFERENCES ddns_entries(id)
);

CREATE TABLE ddns_hosts (
 name TEXT PRIMARY KEY,
 entry_id {{uuid "entry_id"}} NOT NULL REFERENCES ddns_entries(id),
 node_id {{uuid "node_id"}} NOT NULL,
 ipv4 TEXT NOT NULL,
 ipv6 TEXT NOT NULL,
 ready BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE TABLE node_network_settings (
 node_id {{uuid "node_id"}} PRIMARY KEY,
 settings TEXT NOT NULL
);

CREATE TABLE masque_connection_materials (
 connection_id {{uuid "connection_id"}} PRIMARY KEY REFERENCES connections(id),
 password_encrypted TEXT NOT NULL,
 password_hash TEXT NOT NULL,
 public_key_spki TEXT NOT NULL DEFAULT '',
 certificate_encrypted TEXT NOT NULL DEFAULT '',
 private_key_encrypted TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);

CREATE TABLE masque_node_configs (
 node_id {{uuid "node_id"}} PRIMARY KEY REFERENCES nodes(id),
 endpoint_host TEXT NOT NULL,
 settings_encrypted TEXT NOT NULL,
 outgoing_ipv6 INTEGER NOT NULL,
 client_ca_pem TEXT NOT NULL,
 client_ca_key_encrypted TEXT NOT NULL,
 config_version_ms BIGINT NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);

CREATE TABLE cascade_host_identities (
 host_id {{uuid "host_id"}} PRIMARY KEY,
 machine_id TEXT NOT NULL
);

CREATE TABLE cascade_hosts (
 node_id {{uuid "node_id"}} PRIMARY KEY REFERENCES nodes(id),
 host_id {{uuid "host_id"}} NOT NULL REFERENCES cascade_host_identities(host_id),
 machine_id TEXT NOT NULL
);

CREATE TABLE cascade_links (
 id {{uuid "id"}} PRIMARY KEY,
 host_id {{uuid "host_id"}} NOT NULL,
 exit_node_id {{uuid "exit_node_id"}} NOT NULL REFERENCES nodes(id),
 protocol TEXT NOT NULL CHECK(protocol IN ('hysteria2', 'amneziawg')),
 user_id {{uuid "user_id"}} NOT NULL UNIQUE,
 connection_id {{uuid "connection_id"}} NOT NULL UNIQUE,
 UNIQUE(host_id, protocol)
);

CREATE TABLE cascades (
 id {{uuid "id"}} NOT NULL PRIMARY KEY,
 node_id {{uuid "node_id"}} NOT NULL UNIQUE REFERENCES nodes(id),
 link_id {{uuid "link_id"}} NOT NULL REFERENCES cascade_links(id),
 name TEXT NOT NULL,
 policy TEXT NOT NULL,
 created_at_ms BIGINT NOT NULL,
 updated_at_ms BIGINT NOT NULL
);

CREATE TABLE connection_representation_data (
 connection_id {{uuid "connection_id"}} NOT NULL REFERENCES connections(id),
 representation TEXT NOT NULL,
 data_encrypted TEXT NOT NULL,
 PRIMARY KEY (connection_id, representation)
);

CREATE TABLE profile_groups (
 id {{uuid "id"}} NOT NULL PRIMARY KEY,
 slug TEXT NOT NULL UNIQUE,
 name TEXT NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);

CREATE TABLE client_profiles (
 id {{uuid "id"}} NOT NULL PRIMARY KEY,
 group_id {{uuid "group_id"}} NOT NULL REFERENCES profile_groups(id),
 client TEXT NOT NULL,
 slug TEXT NOT NULL,
 name TEXT NOT NULL,
 description TEXT NOT NULL,
 status TEXT NOT NULL,
 config_json TEXT NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(group_id,client),
 UNIQUE(client,slug)
);

CREATE TABLE connection_groups (
 id {{uuid "id"}} NOT NULL PRIMARY KEY,
 user_id {{uuid "user_id"}} NOT NULL REFERENCES users(id),
 name TEXT NOT NULL,
 created_at TEXT NOT NULL
);

CREATE TABLE connection_group_members (
 connection_id {{uuid "connection_id"}} NOT NULL PRIMARY KEY REFERENCES connections(id),
 group_id {{uuid "group_id"}} NOT NULL REFERENCES connection_groups(id)
);

CREATE TABLE connection_group_tokens (
 group_id {{uuid "group_id"}} NOT NULL PRIMARY KEY REFERENCES connection_groups(id),
 token_encrypted TEXT NOT NULL,
 token_hash {{binary32 "token_hash"}} NOT NULL UNIQUE
);

CREATE UNIQUE INDEX user_portal_tokens_active_user_unique
  on user_portal_tokens(user_id)
  where status = 'active';

CREATE UNIQUE INDEX agent_installations_active_instance_type_unique
  on agent_installations(node_instance_id, agent_type)
  where status = 'active';

CREATE INDEX audit_logs_created_at_idx on audit_logs(created_at);

CREATE UNIQUE INDEX connection_subscription_tokens_active_connection_unique
  on connection_subscription_tokens(connection_id)
  where status = 'active';

CREATE UNIQUE INDEX connections_user_node_name_unique_active
  on connections(user_id, node_id, name)
  where desired_status != 'deleted';

CREATE INDEX idx_connections_user_id on connections(user_id, id);

CREATE INDEX idx_connections_node_id on connections(node_id, id);

CREATE INDEX idx_node_instances_node_status on node_instances(node_id, status);

CREATE INDEX idx_node_online_connections_seen on node_online_connections(connection_id,last_seen_at);

CREATE INDEX idx_node_runtime_instance on node_runtime(node_instance_id);

CREATE INDEX idx_node_status_intervals_instance_time on node_status_intervals(node_instance_id, started_at_ms, ended_at_ms);

CREATE INDEX audit_logs_page ON audit_logs(created_at, id);

CREATE INDEX status_intervals_retention on node_status_intervals(ended_at_ms) where ended_at_ms is not null;

CREATE INDEX traffic_hourly_pending on traffic_hourly(bucket_end_ms) where aggregated=false;

CREATE INDEX traffic_daily_pending on traffic_daily(bucket_end_ms) where aggregated=false;

CREATE INDEX traffic_hourly_user on traffic_hourly(user_id,bucket_start_ms);

CREATE INDEX traffic_daily_user on traffic_daily(user_id,bucket_start_ms);

CREATE INDEX traffic_monthly_user on traffic_monthly(user_id,bucket_start_ms);

CREATE INDEX traffic_hourly_node on traffic_hourly(node_instance_id,bucket_start_ms);

CREATE INDEX traffic_daily_node on traffic_daily(node_instance_id,bucket_start_ms);

CREATE INDEX traffic_monthly_node on traffic_monthly(node_instance_id,bucket_start_ms);

CREATE INDEX idx_node_online_received on node_online_connections(received_at_ms);

CREATE INDEX usage_records_unaggregated on usage_records(received_at_ms,node_instance_id,request_id,connection_id) where aggregated=false;

CREATE INDEX usage_records_pending_time on usage_records(from_ms) where aggregated=false;

CREATE INDEX usage_records_retention on usage_records(received_at_ms) where aggregated=true;

CREATE INDEX vpn_state_window on vpn_state_intervals(node_instance_id,started_at_ms,ended_at_ms);

CREATE INDEX vpn_state_retention on vpn_state_intervals(ended_at_ms,node_instance_id,id);

CREATE INDEX ddns_hosts_entry ON ddns_hosts(entry_id);

CREATE INDEX cascade_hosts_host ON cascade_hosts(host_id);

CREATE INDEX cascades_link ON cascades(link_id);

CREATE INDEX connection_groups_user ON connection_groups(user_id);

CREATE INDEX connection_group_members_group ON connection_group_members(group_id);

INSERT INTO "profile_groups" ("id", "slug", "name", "created_at", "updated_at") VALUES ({{uuidLiteral "5DB3958F-9F8F-5E8E-85B0-512144489737"}}, 'all', 'All', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "profile_groups" ("id", "slug", "name", "created_at", "updated_at") VALUES ({{uuidLiteral "9ED00321-0467-50BB-90B4-C0942FB1866A"}}, 'blocked-social-ai', 'Social AI', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "profile_groups" ("id", "slug", "name", "created_at", "updated_at") VALUES ({{uuidLiteral "2CA4D7D6-DC8C-51BB-A43A-334CDBA35C59"}}, 'blocked-tg', 'Telegram', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "B8153482-BB50-4B70-81FA-000000000001"}}, {{uuidLiteral "5DB3958F-9F8F-5E8E-85B0-512144489737"}}, 'happ', 'all', 'All', 'All internet traffic through VPN; local networks directly', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"}],"default":"vpn"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "B8153482-BB50-4B70-81FA-000000000003"}}, {{uuidLiteral "9ED00321-0467-50BB-90B4-C0942FB1866A"}}, 'happ', 'blocked-social-ai', 'Social AI', 'Telegram, Facebook, Instagram, WhatsApp, Pinterest, YouTube, ChatGPT, Codex, LinkedIn', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"domain_suffix","value":"aboutfacebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.net","action":"vpn"},{"match":"domain_suffix","value":"fb.com","action":"vpn"},{"match":"domain_suffix","value":"fb.me","action":"vpn"},{"match":"domain_suffix","value":"fb.watch","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.com","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.net","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.com","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.net","action":"vpn"},{"match":"domain_suffix","value":"messenger.com","action":"vpn"},{"match":"domain_suffix","value":"meta.com","action":"vpn"},{"match":"domain_suffix","value":"wa.me","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.com","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.net","action":"vpn"},{"match":"domain_suffix","value":"cdninstagram.com","action":"vpn"},{"match":"domain_suffix","value":"ig.me","action":"vpn"},{"match":"domain_suffix","value":"igcdn.com","action":"vpn"},{"match":"domain_suffix","value":"igtv.com","action":"vpn"},{"match":"domain_suffix","value":"instagram.com","action":"vpn"},{"match":"domain_suffix","value":"instagrampartners.com","action":"vpn"},{"match":"domain_suffix","value":"chat.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatic.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatsig.com","action":"vpn"},{"match":"domain_suffix","value":"oaiusercontent.com","action":"vpn"},{"match":"domain_suffix","value":"openai.com","action":"vpn"},{"match":"domain_suffix","value":"sora.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"host.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"turn.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"openai.com.cdn.cloudflare.net","action":"vpn"},{"match":"domain_suffix","value":"openaiapi-site.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"openaicom.imgix.net","action":"vpn"},{"match":"domain_suffix","value":"production-openaicom-storage.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"bizographics.com","action":"vpn"},{"match":"domain_suffix","value":"licdn.com","action":"vpn"},{"match":"domain_suffix","value":"linkedin.at","action":"vpn"},{"match":"domain_suffix","value":"linkedin.com","action":"vpn"},{"match":"domain_suffix","value":"lnkd.in","action":"vpn"},{"match":"domain_suffix","value":"l-0005.dc-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"l-0005.l-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"pin.it","action":"vpn"},{"match":"domain_suffix","value":"pinimg.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.ru","action":"vpn"},{"match":"domain_suffix","value":"pinterestmail.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.map.fastly.net","action":"vpn"},{"match":"domain_suffix","value":"ggpht.com","action":"vpn"},{"match":"domain_suffix","value":"googlevideo.com","action":"vpn"},{"match":"domain_suffix","value":"withyoutube.com","action":"vpn"},{"match":"domain_suffix","value":"youtu.be","action":"vpn"},{"match":"domain_suffix","value":"youtube.com","action":"vpn"},{"match":"domain_suffix","value":"youtube.ru","action":"vpn"},{"match":"domain_suffix","value":"youtube.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtube-nocookie.com","action":"vpn"},{"match":"domain_suffix","value":"youtubei.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtubekids.com","action":"vpn"},{"match":"domain_suffix","value":"yt.be","action":"vpn"},{"match":"domain_suffix","value":"ytimg.com","action":"vpn"},{"match":"domain","value":"yt3.googleusercontent.com","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"},{"match":"cidr","value":"31.13.24.0/21","action":"vpn"},{"match":"cidr","value":"31.13.64.0/18","action":"vpn"},{"match":"cidr","value":"45.64.40.0/22","action":"vpn"},{"match":"cidr","value":"57.141.0.0/20","action":"vpn"},{"match":"cidr","value":"57.141.16.0/22","action":"vpn"},{"match":"cidr","value":"57.141.20.0/23","action":"vpn"},{"match":"cidr","value":"57.144.0.0/14","action":"vpn"},{"match":"cidr","value":"66.220.144.0/20","action":"vpn"},{"match":"cidr","value":"69.63.176.0/20","action":"vpn"},{"match":"cidr","value":"69.171.224.0/19","action":"vpn"},{"match":"cidr","value":"74.119.76.0/22","action":"vpn"},{"match":"cidr","value":"102.132.96.0/20","action":"vpn"},{"match":"cidr","value":"102.132.112.0/24","action":"vpn"},{"match":"cidr","value":"102.132.115.0/24","action":"vpn"},{"match":"cidr","value":"102.132.116.0/23","action":"vpn"},{"match":"cidr","value":"102.132.119.0/24","action":"vpn"},{"match":"cidr","value":"102.132.120.0/23","action":"vpn"},{"match":"cidr","value":"102.132.123.0/24","action":"vpn"},{"match":"cidr","value":"102.132.125.0/24","action":"vpn"},{"match":"cidr","value":"102.132.126.0/24","action":"vpn"},{"match":"cidr","value":"102.221.188.0/22","action":"vpn"},{"match":"cidr","value":"103.4.96.0/22","action":"vpn"},{"match":"cidr","value":"129.134.0.0/17","action":"vpn"},{"match":"cidr","value":"129.134.130.0/24","action":"vpn"},{"match":"cidr","value":"129.134.132.0/24","action":"vpn"},{"match":"cidr","value":"129.134.135.0/24","action":"vpn"},{"match":"cidr","value":"129.134.136.0/22","action":"vpn"},{"match":"cidr","value":"129.134.140.0/24","action":"vpn"},{"match":"cidr","value":"129.134.143.0/24","action":"vpn"},{"match":"cidr","value":"129.134.144.0/24","action":"vpn"},{"match":"cidr","value":"129.134.148.0/23","action":"vpn"},{"match":"cidr","value":"129.134.150.0/24","action":"vpn"},{"match":"cidr","value":"129.134.154.0/23","action":"vpn"},{"match":"cidr","value":"129.134.156.0/22","action":"vpn"},{"match":"cidr","value":"129.134.160.0/22","action":"vpn"},{"match":"cidr","value":"129.134.164.0/23","action":"vpn"},{"match":"cidr","value":"129.134.168.0/21","action":"vpn"},{"match":"cidr","value":"129.134.176.0/20","action":"vpn"},{"match":"cidr","value":"129.134.194.0/23","action":"vpn"},{"match":"cidr","value":"129.134.196.0/24","action":"vpn"},{"match":"cidr","value":"157.240.0.0/17","action":"vpn"},{"match":"cidr","value":"157.240.128.0/23","action":"vpn"},{"match":"cidr","value":"157.240.131.0/24","action":"vpn"},{"match":"cidr","value":"157.240.132.0/24","action":"vpn"},{"match":"cidr","value":"157.240.134.0/24","action":"vpn"},{"match":"cidr","value":"157.240.136.0/23","action":"vpn"},{"match":"cidr","value":"157.240.139.0/24","action":"vpn"},{"match":"cidr","value":"157.240.140.0/24","action":"vpn"},{"match":"cidr","value":"157.240.156.0/22","action":"vpn"},{"match":"cidr","value":"157.240.169.0/24","action":"vpn"},{"match":"cidr","value":"157.240.170.0/24","action":"vpn"},{"match":"cidr","value":"157.240.175.0/24","action":"vpn"},{"match":"cidr","value":"157.240.177.0/24","action":"vpn"},{"match":"cidr","value":"157.240.179.0/24","action":"vpn"},{"match":"cidr","value":"157.240.181.0/24","action":"vpn"},{"match":"cidr","value":"157.240.182.0/23","action":"vpn"},{"match":"cidr","value":"157.240.184.0/21","action":"vpn"},{"match":"cidr","value":"157.240.192.0/18","action":"vpn"},{"match":"cidr","value":"163.70.128.0/17","action":"vpn"},{"match":"cidr","value":"163.77.132.0/23","action":"vpn"},{"match":"cidr","value":"163.77.136.0/23","action":"vpn"},{"match":"cidr","value":"163.114.128.0/20","action":"vpn"},{"match":"cidr","value":"173.252.64.0/18","action":"vpn"},{"match":"cidr","value":"179.60.192.0/22","action":"vpn"},{"match":"cidr","value":"185.60.216.0/22","action":"vpn"},{"match":"cidr","value":"185.89.216.0/22","action":"vpn"},{"match":"cidr","value":"199.201.64.0/22","action":"vpn"},{"match":"cidr","value":"204.15.20.0/22","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "B8153482-BB50-4B70-81FA-000000000002"}}, {{uuidLiteral "2CA4D7D6-DC8C-51BB-A43A-334CDBA35C59"}}, 'happ', 'blocked-tg', 'Telegram', 'Subscription with a routing profile', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "CD717E64-31C4-5418-94FA-0185E32093CC"}}, {{uuidLiteral "5DB3958F-9F8F-5E8E-85B0-512144489737"}}, 'sing-box', 'all', 'All', 'All internet traffic through VPN; local networks directly', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"}],"default":"vpn"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "D5D6024D-43FE-5E70-BC6A-DC7A6AFC63A2"}}, {{uuidLiteral "9ED00321-0467-50BB-90B4-C0942FB1866A"}}, 'sing-box', 'blocked-social-ai', 'Social AI', 'Telegram, Facebook, Instagram, WhatsApp, Pinterest, YouTube, ChatGPT, Codex, LinkedIn', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"domain_suffix","value":"aboutfacebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.net","action":"vpn"},{"match":"domain_suffix","value":"fb.com","action":"vpn"},{"match":"domain_suffix","value":"fb.me","action":"vpn"},{"match":"domain_suffix","value":"fb.watch","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.com","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.net","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.com","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.net","action":"vpn"},{"match":"domain_suffix","value":"messenger.com","action":"vpn"},{"match":"domain_suffix","value":"meta.com","action":"vpn"},{"match":"domain_suffix","value":"wa.me","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.com","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.net","action":"vpn"},{"match":"domain_suffix","value":"cdninstagram.com","action":"vpn"},{"match":"domain_suffix","value":"ig.me","action":"vpn"},{"match":"domain_suffix","value":"igcdn.com","action":"vpn"},{"match":"domain_suffix","value":"igtv.com","action":"vpn"},{"match":"domain_suffix","value":"instagram.com","action":"vpn"},{"match":"domain_suffix","value":"instagrampartners.com","action":"vpn"},{"match":"domain_suffix","value":"chat.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatic.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatsig.com","action":"vpn"},{"match":"domain_suffix","value":"oaiusercontent.com","action":"vpn"},{"match":"domain_suffix","value":"openai.com","action":"vpn"},{"match":"domain_suffix","value":"sora.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"host.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"turn.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"openai.com.cdn.cloudflare.net","action":"vpn"},{"match":"domain_suffix","value":"openaiapi-site.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"openaicom.imgix.net","action":"vpn"},{"match":"domain_suffix","value":"production-openaicom-storage.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"bizographics.com","action":"vpn"},{"match":"domain_suffix","value":"licdn.com","action":"vpn"},{"match":"domain_suffix","value":"linkedin.at","action":"vpn"},{"match":"domain_suffix","value":"linkedin.com","action":"vpn"},{"match":"domain_suffix","value":"lnkd.in","action":"vpn"},{"match":"domain_suffix","value":"l-0005.dc-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"l-0005.l-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"pin.it","action":"vpn"},{"match":"domain_suffix","value":"pinimg.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.ru","action":"vpn"},{"match":"domain_suffix","value":"pinterestmail.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.map.fastly.net","action":"vpn"},{"match":"domain_suffix","value":"ggpht.com","action":"vpn"},{"match":"domain_suffix","value":"googlevideo.com","action":"vpn"},{"match":"domain_suffix","value":"withyoutube.com","action":"vpn"},{"match":"domain_suffix","value":"youtu.be","action":"vpn"},{"match":"domain_suffix","value":"youtube.com","action":"vpn"},{"match":"domain_suffix","value":"youtube.ru","action":"vpn"},{"match":"domain_suffix","value":"youtube.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtube-nocookie.com","action":"vpn"},{"match":"domain_suffix","value":"youtubei.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtubekids.com","action":"vpn"},{"match":"domain_suffix","value":"yt.be","action":"vpn"},{"match":"domain_suffix","value":"ytimg.com","action":"vpn"},{"match":"domain","value":"yt3.googleusercontent.com","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"},{"match":"cidr","value":"31.13.24.0/21","action":"vpn"},{"match":"cidr","value":"31.13.64.0/18","action":"vpn"},{"match":"cidr","value":"45.64.40.0/22","action":"vpn"},{"match":"cidr","value":"57.141.0.0/20","action":"vpn"},{"match":"cidr","value":"57.141.16.0/22","action":"vpn"},{"match":"cidr","value":"57.141.20.0/23","action":"vpn"},{"match":"cidr","value":"57.144.0.0/14","action":"vpn"},{"match":"cidr","value":"66.220.144.0/20","action":"vpn"},{"match":"cidr","value":"69.63.176.0/20","action":"vpn"},{"match":"cidr","value":"69.171.224.0/19","action":"vpn"},{"match":"cidr","value":"74.119.76.0/22","action":"vpn"},{"match":"cidr","value":"102.132.96.0/20","action":"vpn"},{"match":"cidr","value":"102.132.112.0/24","action":"vpn"},{"match":"cidr","value":"102.132.115.0/24","action":"vpn"},{"match":"cidr","value":"102.132.116.0/23","action":"vpn"},{"match":"cidr","value":"102.132.119.0/24","action":"vpn"},{"match":"cidr","value":"102.132.120.0/23","action":"vpn"},{"match":"cidr","value":"102.132.123.0/24","action":"vpn"},{"match":"cidr","value":"102.132.125.0/24","action":"vpn"},{"match":"cidr","value":"102.132.126.0/24","action":"vpn"},{"match":"cidr","value":"102.221.188.0/22","action":"vpn"},{"match":"cidr","value":"103.4.96.0/22","action":"vpn"},{"match":"cidr","value":"129.134.0.0/17","action":"vpn"},{"match":"cidr","value":"129.134.130.0/24","action":"vpn"},{"match":"cidr","value":"129.134.132.0/24","action":"vpn"},{"match":"cidr","value":"129.134.135.0/24","action":"vpn"},{"match":"cidr","value":"129.134.136.0/22","action":"vpn"},{"match":"cidr","value":"129.134.140.0/24","action":"vpn"},{"match":"cidr","value":"129.134.143.0/24","action":"vpn"},{"match":"cidr","value":"129.134.144.0/24","action":"vpn"},{"match":"cidr","value":"129.134.148.0/23","action":"vpn"},{"match":"cidr","value":"129.134.150.0/24","action":"vpn"},{"match":"cidr","value":"129.134.154.0/23","action":"vpn"},{"match":"cidr","value":"129.134.156.0/22","action":"vpn"},{"match":"cidr","value":"129.134.160.0/22","action":"vpn"},{"match":"cidr","value":"129.134.164.0/23","action":"vpn"},{"match":"cidr","value":"129.134.168.0/21","action":"vpn"},{"match":"cidr","value":"129.134.176.0/20","action":"vpn"},{"match":"cidr","value":"129.134.194.0/23","action":"vpn"},{"match":"cidr","value":"129.134.196.0/24","action":"vpn"},{"match":"cidr","value":"157.240.0.0/17","action":"vpn"},{"match":"cidr","value":"157.240.128.0/23","action":"vpn"},{"match":"cidr","value":"157.240.131.0/24","action":"vpn"},{"match":"cidr","value":"157.240.132.0/24","action":"vpn"},{"match":"cidr","value":"157.240.134.0/24","action":"vpn"},{"match":"cidr","value":"157.240.136.0/23","action":"vpn"},{"match":"cidr","value":"157.240.139.0/24","action":"vpn"},{"match":"cidr","value":"157.240.140.0/24","action":"vpn"},{"match":"cidr","value":"157.240.156.0/22","action":"vpn"},{"match":"cidr","value":"157.240.169.0/24","action":"vpn"},{"match":"cidr","value":"157.240.170.0/24","action":"vpn"},{"match":"cidr","value":"157.240.175.0/24","action":"vpn"},{"match":"cidr","value":"157.240.177.0/24","action":"vpn"},{"match":"cidr","value":"157.240.179.0/24","action":"vpn"},{"match":"cidr","value":"157.240.181.0/24","action":"vpn"},{"match":"cidr","value":"157.240.182.0/23","action":"vpn"},{"match":"cidr","value":"157.240.184.0/21","action":"vpn"},{"match":"cidr","value":"157.240.192.0/18","action":"vpn"},{"match":"cidr","value":"163.70.128.0/17","action":"vpn"},{"match":"cidr","value":"163.77.132.0/23","action":"vpn"},{"match":"cidr","value":"163.77.136.0/23","action":"vpn"},{"match":"cidr","value":"163.114.128.0/20","action":"vpn"},{"match":"cidr","value":"173.252.64.0/18","action":"vpn"},{"match":"cidr","value":"179.60.192.0/22","action":"vpn"},{"match":"cidr","value":"185.60.216.0/22","action":"vpn"},{"match":"cidr","value":"185.89.216.0/22","action":"vpn"},{"match":"cidr","value":"199.201.64.0/22","action":"vpn"},{"match":"cidr","value":"204.15.20.0/22","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "4E6035FC-C0B4-5433-BB49-77E07250E277"}}, {{uuidLiteral "2CA4D7D6-DC8C-51BB-A43A-334CDBA35C59"}}, 'sing-box', 'blocked-tg', 'Telegram', 'Subscription with a routing profile', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "AEB34314-E8B3-5A54-868F-90D88D1FF83E"}}, {{uuidLiteral "5DB3958F-9F8F-5E8E-85B0-512144489737"}}, 'v2box', 'all', 'All', 'All internet traffic through VPN; local networks directly', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"}],"default":"vpn"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "2C421820-7C8C-54FA-8B4D-F7D7EFA3E2B5"}}, {{uuidLiteral "9ED00321-0467-50BB-90B4-C0942FB1866A"}}, 'v2box', 'blocked-social-ai', 'Social AI', 'Telegram, Facebook, Instagram, WhatsApp, Pinterest, YouTube, ChatGPT, Codex, LinkedIn', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"domain_suffix","value":"aboutfacebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.net","action":"vpn"},{"match":"domain_suffix","value":"fb.com","action":"vpn"},{"match":"domain_suffix","value":"fb.me","action":"vpn"},{"match":"domain_suffix","value":"fb.watch","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.com","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.net","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.com","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.net","action":"vpn"},{"match":"domain_suffix","value":"messenger.com","action":"vpn"},{"match":"domain_suffix","value":"meta.com","action":"vpn"},{"match":"domain_suffix","value":"wa.me","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.com","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.net","action":"vpn"},{"match":"domain_suffix","value":"cdninstagram.com","action":"vpn"},{"match":"domain_suffix","value":"ig.me","action":"vpn"},{"match":"domain_suffix","value":"igcdn.com","action":"vpn"},{"match":"domain_suffix","value":"igtv.com","action":"vpn"},{"match":"domain_suffix","value":"instagram.com","action":"vpn"},{"match":"domain_suffix","value":"instagrampartners.com","action":"vpn"},{"match":"domain_suffix","value":"chat.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatic.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatsig.com","action":"vpn"},{"match":"domain_suffix","value":"oaiusercontent.com","action":"vpn"},{"match":"domain_suffix","value":"openai.com","action":"vpn"},{"match":"domain_suffix","value":"sora.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"host.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"turn.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"openai.com.cdn.cloudflare.net","action":"vpn"},{"match":"domain_suffix","value":"openaiapi-site.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"openaicom.imgix.net","action":"vpn"},{"match":"domain_suffix","value":"production-openaicom-storage.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"bizographics.com","action":"vpn"},{"match":"domain_suffix","value":"licdn.com","action":"vpn"},{"match":"domain_suffix","value":"linkedin.at","action":"vpn"},{"match":"domain_suffix","value":"linkedin.com","action":"vpn"},{"match":"domain_suffix","value":"lnkd.in","action":"vpn"},{"match":"domain_suffix","value":"l-0005.dc-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"l-0005.l-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"pin.it","action":"vpn"},{"match":"domain_suffix","value":"pinimg.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.ru","action":"vpn"},{"match":"domain_suffix","value":"pinterestmail.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.map.fastly.net","action":"vpn"},{"match":"domain_suffix","value":"ggpht.com","action":"vpn"},{"match":"domain_suffix","value":"googlevideo.com","action":"vpn"},{"match":"domain_suffix","value":"withyoutube.com","action":"vpn"},{"match":"domain_suffix","value":"youtu.be","action":"vpn"},{"match":"domain_suffix","value":"youtube.com","action":"vpn"},{"match":"domain_suffix","value":"youtube.ru","action":"vpn"},{"match":"domain_suffix","value":"youtube.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtube-nocookie.com","action":"vpn"},{"match":"domain_suffix","value":"youtubei.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtubekids.com","action":"vpn"},{"match":"domain_suffix","value":"yt.be","action":"vpn"},{"match":"domain_suffix","value":"ytimg.com","action":"vpn"},{"match":"domain","value":"yt3.googleusercontent.com","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"},{"match":"cidr","value":"31.13.24.0/21","action":"vpn"},{"match":"cidr","value":"31.13.64.0/18","action":"vpn"},{"match":"cidr","value":"45.64.40.0/22","action":"vpn"},{"match":"cidr","value":"57.141.0.0/20","action":"vpn"},{"match":"cidr","value":"57.141.16.0/22","action":"vpn"},{"match":"cidr","value":"57.141.20.0/23","action":"vpn"},{"match":"cidr","value":"57.144.0.0/14","action":"vpn"},{"match":"cidr","value":"66.220.144.0/20","action":"vpn"},{"match":"cidr","value":"69.63.176.0/20","action":"vpn"},{"match":"cidr","value":"69.171.224.0/19","action":"vpn"},{"match":"cidr","value":"74.119.76.0/22","action":"vpn"},{"match":"cidr","value":"102.132.96.0/20","action":"vpn"},{"match":"cidr","value":"102.132.112.0/24","action":"vpn"},{"match":"cidr","value":"102.132.115.0/24","action":"vpn"},{"match":"cidr","value":"102.132.116.0/23","action":"vpn"},{"match":"cidr","value":"102.132.119.0/24","action":"vpn"},{"match":"cidr","value":"102.132.120.0/23","action":"vpn"},{"match":"cidr","value":"102.132.123.0/24","action":"vpn"},{"match":"cidr","value":"102.132.125.0/24","action":"vpn"},{"match":"cidr","value":"102.132.126.0/24","action":"vpn"},{"match":"cidr","value":"102.221.188.0/22","action":"vpn"},{"match":"cidr","value":"103.4.96.0/22","action":"vpn"},{"match":"cidr","value":"129.134.0.0/17","action":"vpn"},{"match":"cidr","value":"129.134.130.0/24","action":"vpn"},{"match":"cidr","value":"129.134.132.0/24","action":"vpn"},{"match":"cidr","value":"129.134.135.0/24","action":"vpn"},{"match":"cidr","value":"129.134.136.0/22","action":"vpn"},{"match":"cidr","value":"129.134.140.0/24","action":"vpn"},{"match":"cidr","value":"129.134.143.0/24","action":"vpn"},{"match":"cidr","value":"129.134.144.0/24","action":"vpn"},{"match":"cidr","value":"129.134.148.0/23","action":"vpn"},{"match":"cidr","value":"129.134.150.0/24","action":"vpn"},{"match":"cidr","value":"129.134.154.0/23","action":"vpn"},{"match":"cidr","value":"129.134.156.0/22","action":"vpn"},{"match":"cidr","value":"129.134.160.0/22","action":"vpn"},{"match":"cidr","value":"129.134.164.0/23","action":"vpn"},{"match":"cidr","value":"129.134.168.0/21","action":"vpn"},{"match":"cidr","value":"129.134.176.0/20","action":"vpn"},{"match":"cidr","value":"129.134.194.0/23","action":"vpn"},{"match":"cidr","value":"129.134.196.0/24","action":"vpn"},{"match":"cidr","value":"157.240.0.0/17","action":"vpn"},{"match":"cidr","value":"157.240.128.0/23","action":"vpn"},{"match":"cidr","value":"157.240.131.0/24","action":"vpn"},{"match":"cidr","value":"157.240.132.0/24","action":"vpn"},{"match":"cidr","value":"157.240.134.0/24","action":"vpn"},{"match":"cidr","value":"157.240.136.0/23","action":"vpn"},{"match":"cidr","value":"157.240.139.0/24","action":"vpn"},{"match":"cidr","value":"157.240.140.0/24","action":"vpn"},{"match":"cidr","value":"157.240.156.0/22","action":"vpn"},{"match":"cidr","value":"157.240.169.0/24","action":"vpn"},{"match":"cidr","value":"157.240.170.0/24","action":"vpn"},{"match":"cidr","value":"157.240.175.0/24","action":"vpn"},{"match":"cidr","value":"157.240.177.0/24","action":"vpn"},{"match":"cidr","value":"157.240.179.0/24","action":"vpn"},{"match":"cidr","value":"157.240.181.0/24","action":"vpn"},{"match":"cidr","value":"157.240.182.0/23","action":"vpn"},{"match":"cidr","value":"157.240.184.0/21","action":"vpn"},{"match":"cidr","value":"157.240.192.0/18","action":"vpn"},{"match":"cidr","value":"163.70.128.0/17","action":"vpn"},{"match":"cidr","value":"163.77.132.0/23","action":"vpn"},{"match":"cidr","value":"163.77.136.0/23","action":"vpn"},{"match":"cidr","value":"163.114.128.0/20","action":"vpn"},{"match":"cidr","value":"173.252.64.0/18","action":"vpn"},{"match":"cidr","value":"179.60.192.0/22","action":"vpn"},{"match":"cidr","value":"185.60.216.0/22","action":"vpn"},{"match":"cidr","value":"185.89.216.0/22","action":"vpn"},{"match":"cidr","value":"199.201.64.0/22","action":"vpn"},{"match":"cidr","value":"204.15.20.0/22","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "C025AF8B-15C9-5FD6-B071-8790E0CCA8C8"}}, {{uuidLiteral "2CA4D7D6-DC8C-51BB-A43A-334CDBA35C59"}}, 'v2box', 'blocked-tg', 'Telegram', 'Subscription with a routing profile', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "4213A466-96E0-550A-B222-6396745D2A48"}}, {{uuidLiteral "5DB3958F-9F8F-5E8E-85B0-512144489737"}}, 'clash-mi', 'all', 'All', 'All internet traffic through VPN; local networks directly', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"}],"default":"vpn"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "28A8BA6E-919E-5116-B85E-5701FF194A15"}}, {{uuidLiteral "9ED00321-0467-50BB-90B4-C0942FB1866A"}}, 'clash-mi', 'blocked-social-ai', 'Social AI', 'Telegram, Facebook, Instagram, WhatsApp, Pinterest, YouTube, ChatGPT, Codex, LinkedIn', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"domain_suffix","value":"aboutfacebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.net","action":"vpn"},{"match":"domain_suffix","value":"fb.com","action":"vpn"},{"match":"domain_suffix","value":"fb.me","action":"vpn"},{"match":"domain_suffix","value":"fb.watch","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.com","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.net","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.com","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.net","action":"vpn"},{"match":"domain_suffix","value":"messenger.com","action":"vpn"},{"match":"domain_suffix","value":"meta.com","action":"vpn"},{"match":"domain_suffix","value":"wa.me","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.com","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.net","action":"vpn"},{"match":"domain_suffix","value":"cdninstagram.com","action":"vpn"},{"match":"domain_suffix","value":"ig.me","action":"vpn"},{"match":"domain_suffix","value":"igcdn.com","action":"vpn"},{"match":"domain_suffix","value":"igtv.com","action":"vpn"},{"match":"domain_suffix","value":"instagram.com","action":"vpn"},{"match":"domain_suffix","value":"instagrampartners.com","action":"vpn"},{"match":"domain_suffix","value":"chat.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatic.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatsig.com","action":"vpn"},{"match":"domain_suffix","value":"oaiusercontent.com","action":"vpn"},{"match":"domain_suffix","value":"openai.com","action":"vpn"},{"match":"domain_suffix","value":"sora.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"host.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"turn.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"openai.com.cdn.cloudflare.net","action":"vpn"},{"match":"domain_suffix","value":"openaiapi-site.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"openaicom.imgix.net","action":"vpn"},{"match":"domain_suffix","value":"production-openaicom-storage.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"bizographics.com","action":"vpn"},{"match":"domain_suffix","value":"licdn.com","action":"vpn"},{"match":"domain_suffix","value":"linkedin.at","action":"vpn"},{"match":"domain_suffix","value":"linkedin.com","action":"vpn"},{"match":"domain_suffix","value":"lnkd.in","action":"vpn"},{"match":"domain_suffix","value":"l-0005.dc-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"l-0005.l-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"pin.it","action":"vpn"},{"match":"domain_suffix","value":"pinimg.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.ru","action":"vpn"},{"match":"domain_suffix","value":"pinterestmail.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.map.fastly.net","action":"vpn"},{"match":"domain_suffix","value":"ggpht.com","action":"vpn"},{"match":"domain_suffix","value":"googlevideo.com","action":"vpn"},{"match":"domain_suffix","value":"withyoutube.com","action":"vpn"},{"match":"domain_suffix","value":"youtu.be","action":"vpn"},{"match":"domain_suffix","value":"youtube.com","action":"vpn"},{"match":"domain_suffix","value":"youtube.ru","action":"vpn"},{"match":"domain_suffix","value":"youtube.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtube-nocookie.com","action":"vpn"},{"match":"domain_suffix","value":"youtubei.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtubekids.com","action":"vpn"},{"match":"domain_suffix","value":"yt.be","action":"vpn"},{"match":"domain_suffix","value":"ytimg.com","action":"vpn"},{"match":"domain","value":"yt3.googleusercontent.com","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"},{"match":"cidr","value":"31.13.24.0/21","action":"vpn"},{"match":"cidr","value":"31.13.64.0/18","action":"vpn"},{"match":"cidr","value":"45.64.40.0/22","action":"vpn"},{"match":"cidr","value":"57.141.0.0/20","action":"vpn"},{"match":"cidr","value":"57.141.16.0/22","action":"vpn"},{"match":"cidr","value":"57.141.20.0/23","action":"vpn"},{"match":"cidr","value":"57.144.0.0/14","action":"vpn"},{"match":"cidr","value":"66.220.144.0/20","action":"vpn"},{"match":"cidr","value":"69.63.176.0/20","action":"vpn"},{"match":"cidr","value":"69.171.224.0/19","action":"vpn"},{"match":"cidr","value":"74.119.76.0/22","action":"vpn"},{"match":"cidr","value":"102.132.96.0/20","action":"vpn"},{"match":"cidr","value":"102.132.112.0/24","action":"vpn"},{"match":"cidr","value":"102.132.115.0/24","action":"vpn"},{"match":"cidr","value":"102.132.116.0/23","action":"vpn"},{"match":"cidr","value":"102.132.119.0/24","action":"vpn"},{"match":"cidr","value":"102.132.120.0/23","action":"vpn"},{"match":"cidr","value":"102.132.123.0/24","action":"vpn"},{"match":"cidr","value":"102.132.125.0/24","action":"vpn"},{"match":"cidr","value":"102.132.126.0/24","action":"vpn"},{"match":"cidr","value":"102.221.188.0/22","action":"vpn"},{"match":"cidr","value":"103.4.96.0/22","action":"vpn"},{"match":"cidr","value":"129.134.0.0/17","action":"vpn"},{"match":"cidr","value":"129.134.130.0/24","action":"vpn"},{"match":"cidr","value":"129.134.132.0/24","action":"vpn"},{"match":"cidr","value":"129.134.135.0/24","action":"vpn"},{"match":"cidr","value":"129.134.136.0/22","action":"vpn"},{"match":"cidr","value":"129.134.140.0/24","action":"vpn"},{"match":"cidr","value":"129.134.143.0/24","action":"vpn"},{"match":"cidr","value":"129.134.144.0/24","action":"vpn"},{"match":"cidr","value":"129.134.148.0/23","action":"vpn"},{"match":"cidr","value":"129.134.150.0/24","action":"vpn"},{"match":"cidr","value":"129.134.154.0/23","action":"vpn"},{"match":"cidr","value":"129.134.156.0/22","action":"vpn"},{"match":"cidr","value":"129.134.160.0/22","action":"vpn"},{"match":"cidr","value":"129.134.164.0/23","action":"vpn"},{"match":"cidr","value":"129.134.168.0/21","action":"vpn"},{"match":"cidr","value":"129.134.176.0/20","action":"vpn"},{"match":"cidr","value":"129.134.194.0/23","action":"vpn"},{"match":"cidr","value":"129.134.196.0/24","action":"vpn"},{"match":"cidr","value":"157.240.0.0/17","action":"vpn"},{"match":"cidr","value":"157.240.128.0/23","action":"vpn"},{"match":"cidr","value":"157.240.131.0/24","action":"vpn"},{"match":"cidr","value":"157.240.132.0/24","action":"vpn"},{"match":"cidr","value":"157.240.134.0/24","action":"vpn"},{"match":"cidr","value":"157.240.136.0/23","action":"vpn"},{"match":"cidr","value":"157.240.139.0/24","action":"vpn"},{"match":"cidr","value":"157.240.140.0/24","action":"vpn"},{"match":"cidr","value":"157.240.156.0/22","action":"vpn"},{"match":"cidr","value":"157.240.169.0/24","action":"vpn"},{"match":"cidr","value":"157.240.170.0/24","action":"vpn"},{"match":"cidr","value":"157.240.175.0/24","action":"vpn"},{"match":"cidr","value":"157.240.177.0/24","action":"vpn"},{"match":"cidr","value":"157.240.179.0/24","action":"vpn"},{"match":"cidr","value":"157.240.181.0/24","action":"vpn"},{"match":"cidr","value":"157.240.182.0/23","action":"vpn"},{"match":"cidr","value":"157.240.184.0/21","action":"vpn"},{"match":"cidr","value":"157.240.192.0/18","action":"vpn"},{"match":"cidr","value":"163.70.128.0/17","action":"vpn"},{"match":"cidr","value":"163.77.132.0/23","action":"vpn"},{"match":"cidr","value":"163.77.136.0/23","action":"vpn"},{"match":"cidr","value":"163.114.128.0/20","action":"vpn"},{"match":"cidr","value":"173.252.64.0/18","action":"vpn"},{"match":"cidr","value":"179.60.192.0/22","action":"vpn"},{"match":"cidr","value":"185.60.216.0/22","action":"vpn"},{"match":"cidr","value":"185.89.216.0/22","action":"vpn"},{"match":"cidr","value":"199.201.64.0/22","action":"vpn"},{"match":"cidr","value":"204.15.20.0/22","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "7E6554F1-6495-5885-9F5C-583B8CE8C272"}}, {{uuidLiteral "2CA4D7D6-DC8C-51BB-A43A-334CDBA35C59"}}, 'clash-mi', 'blocked-tg', 'Telegram', 'Subscription with a routing profile', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "E907A048-6F39-5797-B884-220DB155AC56"}}, {{uuidLiteral "5DB3958F-9F8F-5E8E-85B0-512144489737"}}, 'karing', 'all', 'All', 'All internet traffic through VPN; local networks directly', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"}],"default":"vpn"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "5398D737-B4C6-5F01-A7C1-2046B1374B59"}}, {{uuidLiteral "9ED00321-0467-50BB-90B4-C0942FB1866A"}}, 'karing', 'blocked-social-ai', 'Social AI', 'Telegram, Facebook, Instagram, WhatsApp, Pinterest, YouTube, ChatGPT, Codex, LinkedIn', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"domain_suffix","value":"aboutfacebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.net","action":"vpn"},{"match":"domain_suffix","value":"fb.com","action":"vpn"},{"match":"domain_suffix","value":"fb.me","action":"vpn"},{"match":"domain_suffix","value":"fb.watch","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.com","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.net","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.com","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.net","action":"vpn"},{"match":"domain_suffix","value":"messenger.com","action":"vpn"},{"match":"domain_suffix","value":"meta.com","action":"vpn"},{"match":"domain_suffix","value":"wa.me","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.com","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.net","action":"vpn"},{"match":"domain_suffix","value":"cdninstagram.com","action":"vpn"},{"match":"domain_suffix","value":"ig.me","action":"vpn"},{"match":"domain_suffix","value":"igcdn.com","action":"vpn"},{"match":"domain_suffix","value":"igtv.com","action":"vpn"},{"match":"domain_suffix","value":"instagram.com","action":"vpn"},{"match":"domain_suffix","value":"instagrampartners.com","action":"vpn"},{"match":"domain_suffix","value":"chat.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatic.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatsig.com","action":"vpn"},{"match":"domain_suffix","value":"oaiusercontent.com","action":"vpn"},{"match":"domain_suffix","value":"openai.com","action":"vpn"},{"match":"domain_suffix","value":"sora.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"host.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"turn.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"openai.com.cdn.cloudflare.net","action":"vpn"},{"match":"domain_suffix","value":"openaiapi-site.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"openaicom.imgix.net","action":"vpn"},{"match":"domain_suffix","value":"production-openaicom-storage.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"bizographics.com","action":"vpn"},{"match":"domain_suffix","value":"licdn.com","action":"vpn"},{"match":"domain_suffix","value":"linkedin.at","action":"vpn"},{"match":"domain_suffix","value":"linkedin.com","action":"vpn"},{"match":"domain_suffix","value":"lnkd.in","action":"vpn"},{"match":"domain_suffix","value":"l-0005.dc-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"l-0005.l-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"pin.it","action":"vpn"},{"match":"domain_suffix","value":"pinimg.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.ru","action":"vpn"},{"match":"domain_suffix","value":"pinterestmail.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.map.fastly.net","action":"vpn"},{"match":"domain_suffix","value":"ggpht.com","action":"vpn"},{"match":"domain_suffix","value":"googlevideo.com","action":"vpn"},{"match":"domain_suffix","value":"withyoutube.com","action":"vpn"},{"match":"domain_suffix","value":"youtu.be","action":"vpn"},{"match":"domain_suffix","value":"youtube.com","action":"vpn"},{"match":"domain_suffix","value":"youtube.ru","action":"vpn"},{"match":"domain_suffix","value":"youtube.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtube-nocookie.com","action":"vpn"},{"match":"domain_suffix","value":"youtubei.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtubekids.com","action":"vpn"},{"match":"domain_suffix","value":"yt.be","action":"vpn"},{"match":"domain_suffix","value":"ytimg.com","action":"vpn"},{"match":"domain","value":"yt3.googleusercontent.com","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"},{"match":"cidr","value":"31.13.24.0/21","action":"vpn"},{"match":"cidr","value":"31.13.64.0/18","action":"vpn"},{"match":"cidr","value":"45.64.40.0/22","action":"vpn"},{"match":"cidr","value":"57.141.0.0/20","action":"vpn"},{"match":"cidr","value":"57.141.16.0/22","action":"vpn"},{"match":"cidr","value":"57.141.20.0/23","action":"vpn"},{"match":"cidr","value":"57.144.0.0/14","action":"vpn"},{"match":"cidr","value":"66.220.144.0/20","action":"vpn"},{"match":"cidr","value":"69.63.176.0/20","action":"vpn"},{"match":"cidr","value":"69.171.224.0/19","action":"vpn"},{"match":"cidr","value":"74.119.76.0/22","action":"vpn"},{"match":"cidr","value":"102.132.96.0/20","action":"vpn"},{"match":"cidr","value":"102.132.112.0/24","action":"vpn"},{"match":"cidr","value":"102.132.115.0/24","action":"vpn"},{"match":"cidr","value":"102.132.116.0/23","action":"vpn"},{"match":"cidr","value":"102.132.119.0/24","action":"vpn"},{"match":"cidr","value":"102.132.120.0/23","action":"vpn"},{"match":"cidr","value":"102.132.123.0/24","action":"vpn"},{"match":"cidr","value":"102.132.125.0/24","action":"vpn"},{"match":"cidr","value":"102.132.126.0/24","action":"vpn"},{"match":"cidr","value":"102.221.188.0/22","action":"vpn"},{"match":"cidr","value":"103.4.96.0/22","action":"vpn"},{"match":"cidr","value":"129.134.0.0/17","action":"vpn"},{"match":"cidr","value":"129.134.130.0/24","action":"vpn"},{"match":"cidr","value":"129.134.132.0/24","action":"vpn"},{"match":"cidr","value":"129.134.135.0/24","action":"vpn"},{"match":"cidr","value":"129.134.136.0/22","action":"vpn"},{"match":"cidr","value":"129.134.140.0/24","action":"vpn"},{"match":"cidr","value":"129.134.143.0/24","action":"vpn"},{"match":"cidr","value":"129.134.144.0/24","action":"vpn"},{"match":"cidr","value":"129.134.148.0/23","action":"vpn"},{"match":"cidr","value":"129.134.150.0/24","action":"vpn"},{"match":"cidr","value":"129.134.154.0/23","action":"vpn"},{"match":"cidr","value":"129.134.156.0/22","action":"vpn"},{"match":"cidr","value":"129.134.160.0/22","action":"vpn"},{"match":"cidr","value":"129.134.164.0/23","action":"vpn"},{"match":"cidr","value":"129.134.168.0/21","action":"vpn"},{"match":"cidr","value":"129.134.176.0/20","action":"vpn"},{"match":"cidr","value":"129.134.194.0/23","action":"vpn"},{"match":"cidr","value":"129.134.196.0/24","action":"vpn"},{"match":"cidr","value":"157.240.0.0/17","action":"vpn"},{"match":"cidr","value":"157.240.128.0/23","action":"vpn"},{"match":"cidr","value":"157.240.131.0/24","action":"vpn"},{"match":"cidr","value":"157.240.132.0/24","action":"vpn"},{"match":"cidr","value":"157.240.134.0/24","action":"vpn"},{"match":"cidr","value":"157.240.136.0/23","action":"vpn"},{"match":"cidr","value":"157.240.139.0/24","action":"vpn"},{"match":"cidr","value":"157.240.140.0/24","action":"vpn"},{"match":"cidr","value":"157.240.156.0/22","action":"vpn"},{"match":"cidr","value":"157.240.169.0/24","action":"vpn"},{"match":"cidr","value":"157.240.170.0/24","action":"vpn"},{"match":"cidr","value":"157.240.175.0/24","action":"vpn"},{"match":"cidr","value":"157.240.177.0/24","action":"vpn"},{"match":"cidr","value":"157.240.179.0/24","action":"vpn"},{"match":"cidr","value":"157.240.181.0/24","action":"vpn"},{"match":"cidr","value":"157.240.182.0/23","action":"vpn"},{"match":"cidr","value":"157.240.184.0/21","action":"vpn"},{"match":"cidr","value":"157.240.192.0/18","action":"vpn"},{"match":"cidr","value":"163.70.128.0/17","action":"vpn"},{"match":"cidr","value":"163.77.132.0/23","action":"vpn"},{"match":"cidr","value":"163.77.136.0/23","action":"vpn"},{"match":"cidr","value":"163.114.128.0/20","action":"vpn"},{"match":"cidr","value":"173.252.64.0/18","action":"vpn"},{"match":"cidr","value":"179.60.192.0/22","action":"vpn"},{"match":"cidr","value":"185.60.216.0/22","action":"vpn"},{"match":"cidr","value":"185.89.216.0/22","action":"vpn"},{"match":"cidr","value":"199.201.64.0/22","action":"vpn"},{"match":"cidr","value":"204.15.20.0/22","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "F4AE4B6F-8893-5C4F-A74F-201D015CE735"}}, {{uuidLiteral "2CA4D7D6-DC8C-51BB-A43A-334CDBA35C59"}}, 'karing', 'blocked-tg', 'Telegram', 'Subscription with a routing profile', 'active', '{"version":1,"rules":[{"match":"cidr","value":"10.0.0.0/8","action":"direct"},{"match":"cidr","value":"172.16.0.0/12","action":"direct"},{"match":"cidr","value":"192.168.0.0/16","action":"direct"},{"match":"cidr","value":"127.0.0.0/8","action":"direct"},{"match":"cidr","value":"::1/128","action":"direct"},{"match":"cidr","value":"fc00::/7","action":"direct"},{"match":"cidr","value":"fe80::/10","action":"direct"},{"match":"cidr","value":"169.254.0.0/16","action":"direct"},{"match":"cidr","value":"224.0.0.0/4","action":"direct"},{"match":"ip","value":"255.255.255.255","action":"direct"},{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"cidr","value":"91.105.192.0/23","action":"vpn"},{"match":"cidr","value":"91.108.4.0/22","action":"vpn"},{"match":"cidr","value":"91.108.8.0/21","action":"vpn"},{"match":"cidr","value":"91.108.16.0/21","action":"vpn"},{"match":"cidr","value":"91.108.56.0/22","action":"vpn"},{"match":"cidr","value":"95.161.64.0/20","action":"vpn"},{"match":"cidr","value":"149.154.160.0/20","action":"vpn"},{"match":"cidr","value":"185.76.151.0/24","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "B339EC50-775A-5757-B574-84E5A94835C4"}}, {{uuidLiteral "5DB3958F-9F8F-5E8E-85B0-512144489737"}}, 'apple-relay', 'all', 'All', 'Supported connections through the server; local domain names directly', 'active', '{"version":1,"rules":[{"match":"domain_suffix","value":"home.arpa","action":"direct"},{"match":"domain_suffix","value":"local","action":"direct"},{"match":"domain_suffix","value":"localhost","action":"direct"}],"default":"vpn"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "B555027D-0287-502C-8C8C-27672EB5FC9D"}}, {{uuidLiteral "9ED00321-0467-50BB-90B4-C0942FB1866A"}}, 'apple-relay', 'blocked-social-ai', 'Social AI', 'Selected domains through the server; other connections directly', 'active', '{"version":1,"rules":[{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"},{"match":"domain_suffix","value":"aboutfacebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.com","action":"vpn"},{"match":"domain_suffix","value":"facebook.net","action":"vpn"},{"match":"domain_suffix","value":"fb.com","action":"vpn"},{"match":"domain_suffix","value":"fb.me","action":"vpn"},{"match":"domain_suffix","value":"fb.watch","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.com","action":"vpn"},{"match":"domain_suffix","value":"fbcdn.net","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.com","action":"vpn"},{"match":"domain_suffix","value":"fbsbx.net","action":"vpn"},{"match":"domain_suffix","value":"messenger.com","action":"vpn"},{"match":"domain_suffix","value":"meta.com","action":"vpn"},{"match":"domain_suffix","value":"wa.me","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.com","action":"vpn"},{"match":"domain_suffix","value":"whatsapp.net","action":"vpn"},{"match":"domain_suffix","value":"cdninstagram.com","action":"vpn"},{"match":"domain_suffix","value":"ig.me","action":"vpn"},{"match":"domain_suffix","value":"igcdn.com","action":"vpn"},{"match":"domain_suffix","value":"igtv.com","action":"vpn"},{"match":"domain_suffix","value":"instagram.com","action":"vpn"},{"match":"domain_suffix","value":"instagrampartners.com","action":"vpn"},{"match":"domain_suffix","value":"chat.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatic.com","action":"vpn"},{"match":"domain_suffix","value":"oaistatsig.com","action":"vpn"},{"match":"domain_suffix","value":"oaiusercontent.com","action":"vpn"},{"match":"domain_suffix","value":"openai.com","action":"vpn"},{"match":"domain_suffix","value":"sora.com","action":"vpn"},{"match":"domain_suffix","value":"chatgpt.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"host.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"turn.livekit.cloud","action":"vpn"},{"match":"domain_suffix","value":"openai.com.cdn.cloudflare.net","action":"vpn"},{"match":"domain_suffix","value":"openaiapi-site.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"openaicom.imgix.net","action":"vpn"},{"match":"domain_suffix","value":"production-openaicom-storage.azureedge.net","action":"vpn"},{"match":"domain_suffix","value":"bizographics.com","action":"vpn"},{"match":"domain_suffix","value":"licdn.com","action":"vpn"},{"match":"domain_suffix","value":"linkedin.at","action":"vpn"},{"match":"domain_suffix","value":"linkedin.com","action":"vpn"},{"match":"domain_suffix","value":"lnkd.in","action":"vpn"},{"match":"domain_suffix","value":"l-0005.dc-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"l-0005.l-msedge.net","action":"vpn"},{"match":"domain_suffix","value":"pin.it","action":"vpn"},{"match":"domain_suffix","value":"pinimg.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.ru","action":"vpn"},{"match":"domain_suffix","value":"pinterestmail.com","action":"vpn"},{"match":"domain_suffix","value":"pinterest.map.fastly.net","action":"vpn"},{"match":"domain_suffix","value":"ggpht.com","action":"vpn"},{"match":"domain_suffix","value":"googlevideo.com","action":"vpn"},{"match":"domain_suffix","value":"withyoutube.com","action":"vpn"},{"match":"domain_suffix","value":"youtu.be","action":"vpn"},{"match":"domain_suffix","value":"youtube.com","action":"vpn"},{"match":"domain_suffix","value":"youtube.ru","action":"vpn"},{"match":"domain_suffix","value":"youtube.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtube-nocookie.com","action":"vpn"},{"match":"domain_suffix","value":"youtubei.googleapis.com","action":"vpn"},{"match":"domain_suffix","value":"youtubekids.com","action":"vpn"},{"match":"domain_suffix","value":"yt.be","action":"vpn"},{"match":"domain_suffix","value":"ytimg.com","action":"vpn"},{"match":"domain","value":"yt3.googleusercontent.com","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
INSERT INTO "client_profiles" ("id", "group_id", "client", "slug", "name", "description", "status", "config_json", "created_at", "updated_at") VALUES ({{uuidLiteral "6F0DAED6-9D6D-5A32-91D1-D890B58F39C8"}}, {{uuidLiteral "2CA4D7D6-DC8C-51BB-A43A-334CDBA35C59"}}, 'apple-relay', 'blocked-tg', 'Telegram', 'Selected domains through the server; other connections directly', 'active', '{"version":1,"rules":[{"match":"domain_suffix","value":"cdn-telegram.org","action":"vpn"},{"match":"domain_suffix","value":"comments.app","action":"vpn"},{"match":"domain_suffix","value":"contest.com","action":"vpn"},{"match":"domain_suffix","value":"fragment.com","action":"vpn"},{"match":"domain_suffix","value":"graph.org","action":"vpn"},{"match":"domain_suffix","value":"quiz.directory","action":"vpn"},{"match":"domain_suffix","value":"t.me","action":"vpn"},{"match":"domain_suffix","value":"tdesktop.com","action":"vpn"},{"match":"domain_suffix","value":"telega.one","action":"vpn"},{"match":"domain_suffix","value":"telegra.ph","action":"vpn"},{"match":"domain_suffix","value":"telegram-cdn.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.dog","action":"vpn"},{"match":"domain_suffix","value":"telegram.me","action":"vpn"},{"match":"domain_suffix","value":"telegram.org","action":"vpn"},{"match":"domain_suffix","value":"telegram.space","action":"vpn"},{"match":"domain_suffix","value":"telesco.pe","action":"vpn"},{"match":"domain_suffix","value":"tg.dev","action":"vpn"},{"match":"domain_suffix","value":"ton.org","action":"vpn"},{"match":"domain_suffix","value":"toncenter.com","action":"vpn"},{"match":"domain_suffix","value":"tx.me","action":"vpn"},{"match":"domain_suffix","value":"usercontent.dev","action":"vpn"}],"default":"direct"}', '1970-01-01T00:00:00Z', '1970-01-01T00:00:00Z');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE "connection_group_tokens";
DROP TABLE "connection_group_members";
DROP TABLE "connection_groups";
DROP TABLE "client_profiles";
DROP TABLE "profile_groups";
DROP TABLE "connection_representation_data";
DROP TABLE "cascades";
DROP TABLE "cascade_links";
DROP TABLE "cascade_hosts";
DROP TABLE "cascade_host_identities";
DROP TABLE "masque_node_configs";
DROP TABLE "masque_connection_materials";
DROP TABLE "node_network_settings";
DROP TABLE "ddns_hosts";
DROP TABLE "ddns_default";
DROP TABLE "ddns_entries";
DROP TABLE "ssh_host_keys";
DROP TABLE "agent_settings_delivery";
DROP TABLE "vpn_state_intervals";
DROP TABLE "usage_records";
DROP TABLE "traffic_monthly";
DROP TABLE "traffic_daily";
DROP TABLE "traffic_hourly";
DROP TABLE "telemetry_settings";
DROP TABLE "application_settings";
DROP TABLE "user_activity";
DROP TABLE "node_status_intervals";
DROP TABLE "node_runtime";
DROP TABLE "node_online_connections";
DROP TABLE "hysteria2_node_configs";
DROP TABLE "hysteria_masquerade_filesets";
DROP TABLE "hysteria2_connection_materials";
DROP TABLE "connection_usage_totals";
DROP TABLE "connection_subscription_tokens";
DROP TABLE "audit_logs";
DROP TABLE "amneziawg_node_configs";
DROP TABLE "amneziawg_connection_materials";
DROP TABLE "amnezia_api_node_configs";
DROP TABLE "amnezia_api_connection_refs";
DROP TABLE "connections";
DROP TABLE "agent_installations";
DROP TABLE "node_instances";
DROP TABLE "nodes";
DROP TABLE "user_portal_tokens";
DROP TABLE "user_policy_tags";
DROP TABLE "users";
DROP TABLE "policy_tags";
-- +goose StatementEnd
