-- +goose Up
UPDATE config_profiles
SET config_template = '{"type":"happ_subscription_profile","title":"laz All","description":"Весь интернет через VPN, локальная сеть напрямую","announce":"All internet traffic through VPN; local networks directly.","routing":{"name":"All","global_proxy":true,"proxy_sites":[],"proxy_ip":[]}}'
WHERE id = {{uuidLiteral "b8153482-bb50-4b70-81fa-000000000001"}}
  AND config_template = '{"type":"happ_subscription_profile","title":"laz All","description":"Подписка без фильтрации","announce":"Unlocked: all traffic through VPN.","routing":null}';

-- +goose Down
UPDATE config_profiles
SET config_template = '{"type":"happ_subscription_profile","title":"laz All","description":"Подписка без фильтрации","announce":"Unlocked: all traffic through VPN.","routing":null}'
WHERE id = {{uuidLiteral "b8153482-bb50-4b70-81fa-000000000001"}}
  AND config_template = '{"type":"happ_subscription_profile","title":"laz All","description":"Весь интернет через VPN, локальная сеть напрямую","announce":"All internet traffic through VPN; local networks directly.","routing":{"name":"All","global_proxy":true,"proxy_sites":[],"proxy_ip":[]}}';
