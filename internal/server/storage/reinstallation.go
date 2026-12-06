package store

import (
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// ReplaceAgentInstallation rotates the technical identity without deleting the
// node, host, connections or cascade memberships. The old stream is fenced in
// the same transaction that publishes the replacement certificate.
func (s *SQLStore) ReplaceAgentInstallation(previous util.UUID, next model.AgentInstallation) error {
	if previous.IsZero() || previous == next.ID {
		return errors.New("invalid replacement identity")
	}
	next = defaultAgentInstallation(next, next.NodeInstanceID)
	if err := validateAgentInstallation(next); err != nil {
		return err
	}
	return s.installationStreams.Disable([]util.UUID{previous}, func() error {
		return s.installationStreams.Activate(next.ID, func() error {
			tx, err := s.db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback()
			var instance util.UUID
			if err = tx.QueryRow(s.rebind(`select node_instance_id from agent_installations where id=? and status=?`), s.sqlArgs(previous, model.StatusActive)...).Scan(&instance); err != nil {
				return err
			}
			if instance != next.NodeInstanceID {
				return errors.New("replacement targets a different VPS installation")
			}
			if _, err = tx.Exec(s.rebind(`update agent_installations set status=?,updated_at=? where id=?`), s.sqlArgs(model.StatusDeleted, ts(now()), previous)...); err != nil {
				return err
			}
			if _, err = tx.Exec(s.rebind(`insert into agent_installations(id,node_instance_id,agent_type,status,certificate_fingerprint_sha256,certificate_serial,certificate_not_before,certificate_not_after,created_at,updated_at) values(?,?,?,?,?,?,?,?,?,?) on conflict(id) do nothing`), s.sqlArgs(next.ID, next.NodeInstanceID, next.AgentType, next.Status, next.CertificateFingerprintSHA256, next.CertificateSerial, tsOrNil(next.CertificateNotBefore), tsOrNil(next.CertificateNotAfter), ts(next.CreatedAt), ts(next.UpdatedAt))...); err != nil {
				return err
			}
			return tx.Commit()
		})
	})
}

func (s *SecureStore) ReplaceAgentInstallation(previous util.UUID, next model.AgentInstallation) error {
	return s.inner.ReplaceAgentInstallation(previous, next)
}
