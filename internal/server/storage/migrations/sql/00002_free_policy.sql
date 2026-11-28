-- +goose Up
ALTER TABLE policy_tags ADD COLUMN all_nodes integer NOT NULL DEFAULT 0 CHECK (all_nodes IN (0,1));
INSERT INTO policy_tags(id,slug,name,allowed_node_ids,connection_limit,status,created_at,updated_at,all_nodes)
VALUES ({{uuidLiteral "f80b417e-fd62-4e03-9e41-a5c67881e4b2"}}, 'free', 'Free', '[]', -1, 'active', '2026-11-28T00:00:00Z', '2026-11-28T00:00:00Z', 1);

-- +goose Down
DELETE FROM user_policy_tags WHERE tag_id = {{uuidLiteral "f80b417e-fd62-4e03-9e41-a5c67881e4b2"}};
DELETE FROM policy_tags WHERE id = {{uuidLiteral "f80b417e-fd62-4e03-9e41-a5c67881e4b2"}};
ALTER TABLE policy_tags DROP COLUMN all_nodes;
