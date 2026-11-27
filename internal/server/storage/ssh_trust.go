package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/actor"
)

func (s *SQLStore) GetSSHHostKey(host string, port int) (provisioning.SSHHostKey, error) {
	host, port, err := provisioning.SSHEndpoint(host, port)
	if err != nil {
		return "", err
	}
	var raw string
	err = s.queryRow("select public_key from ssh_host_keys where host=? and port=?", host, port).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return provisioning.ParseSSHHostKey(raw)
}

// Trust changes and their audit record commit together. expected prevents stale confirmations.
func (s *SQLStore) ConfirmSSHHostKey(ctx context.Context, host string, port int, expected, key provisioning.SSHHostKey) error {
	host, port, err := provisioning.SSHEndpoint(host, port)
	if err != nil {
		return err
	}
	key, err = provisioning.ParseSSHHostKey(string(key))
	if err != nil {
		return err
	}
	if expected != "" {
		expected, err = provisioning.ParseSSHHostKey(string(expected))
		if err != nil {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := ts(now())
	var result sql.Result
	if expected == "" {
		result, err = tx.ExecContext(ctx, s.rebind("insert into ssh_host_keys(host,port,public_key,updated_at) values(?,?,?,?) on conflict(host,port) do nothing"), host, port, string(key), stamp)
	} else {
		result, err = tx.ExecContext(ctx, s.rebind("update ssh_host_keys set public_key=?,updated_at=? where host=? and port=? and public_key=?"), string(key), stamp, host, port, string(expected))
	}
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return provisioning.ErrSSHTrust
	}
	principal, _ := actor.FromContext(ctx)
	details, err := json.Marshal(map[string]any{"host": host, "port": port, "old_fingerprint": expected.Fingerprint(), "new_fingerprint": key.Fingerprint(), "actor": principal})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, s.rebind("insert into audit_logs(id,actor,action,entity_type,entity_id,details,created_at) values(?,?,?,?,?,?,?)"), s.sqlArgs(NewID("aud"), principal.Name, "nodes.ssh_key.confirm", "ssh_host", nil, string(details), stamp)...)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SecureStore) GetSSHHostKey(host string, port int) (provisioning.SSHHostKey, error) {
	return s.inner.GetSSHHostKey(host, port)
}
func (s *SecureStore) ConfirmSSHHostKey(ctx context.Context, host string, port int, expected, key provisioning.SSHHostKey) error {
	return s.inner.ConfirmSSHHostKey(ctx, host, port, expected, key)
}
