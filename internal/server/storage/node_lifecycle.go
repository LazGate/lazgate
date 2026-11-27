package store

import (
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// Compare-and-set prevents a late operation result from overriding an administrator.
func (s *SQLStore) TransitionNodeStatus(id util.UUID, from, to model.Status) error {
	if !((from == model.StatusActive && to == model.StatusMaintenance) ||
		(from == model.StatusMaintenance && to == model.StatusResuming) ||
		(from == model.StatusResuming && (to == model.StatusActive || to == model.StatusMaintenance))) {
		return errors.New("invalid node lifecycle transition")
	}
	res, err := s.exec(`update nodes set status=?, updated_at=? where id=? and status=?`, to, ts(now()), id, from)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("node status changed; refresh the page")
	}
	return err
}

func (s *SecureStore) TransitionNodeStatus(id util.UUID, from, to model.Status) error {
	return s.inner.TransitionNodeStatus(id, from, to)
}
