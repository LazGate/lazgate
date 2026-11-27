-- +goose Up
-- Preserve existing command deadlines. Telemetry uses the original observation
-- time, independent of the retention setting in effect when it was enqueued.
update transport_outbox_messages set expires_at_ms = case
 when type in ('traffic_batch','vpn_state') then created_at_ms
 when type like 'awg.install.%' then expires_at_ms - 5700000
 when type like 'hysteria.install.%' or type='hysteria.uninstall.cleanup' then expires_at_ms - 1800000
 when type like 'settings.%' or type='agent.settings.apply' then expires_at_ms - 172800000
 when type='node.auth.refresh' then expires_at_ms - 900000
 when type='node.restart' then expires_at_ms - 3600000
 else created_at_ms end;
update transport_inbox_messages set expires_at_ms=created_at_ms;
alter table transport_outbox_messages rename column expires_at_ms to expiration_base_ms;
alter table transport_inbox_messages rename column expires_at_ms to expiration_base_ms;
create index idx_transport_outbox_actor_expiration_base on transport_outbox_messages(actor_id,status,type,expiration_base_ms);
create index idx_transport_outbox_actor_type_available on transport_outbox_messages(actor_id,status,type,available_at_ms);

-- +goose Down
alter table transport_outbox_messages rename column expiration_base_ms to expires_at_ms;
alter table transport_inbox_messages rename column expiration_base_ms to expires_at_ms;
update transport_outbox_messages set expires_at_ms=expires_at_ms + case
 when type in ('traffic_batch','vpn_state') then 1209600000
 when type like 'awg.install.%' then 5700000
 when type like 'hysteria.install.%' or type='hysteria.uninstall.cleanup' then 1800000
 when type like 'settings.%' or type='agent.settings.apply' then 172800000
 when type='node.auth.refresh' then 900000
 else 3600000 end;
update transport_inbox_messages set expires_at_ms=expires_at_ms+1209600000;
drop index idx_transport_outbox_actor_expiration_base;
drop index idx_transport_outbox_actor_type_available;
