package store

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func (s *SQLStore) SummaryMetadata(userID util.UUID) (model.UserSummary, error) {
	u, err := s.GetUser(userID)
	if err != nil {
		return model.UserSummary{}, err
	}
	connections, err := s.UserConnections(userID)
	if err != nil {
		return model.UserSummary{}, err
	}
	return model.UserSummary{User: u, Connections: connections, Generated: now()}, nil
}
func (s *SecureStore) SummaryMetadata(userID util.UUID) (model.UserSummary, error) {
	return s.inner.SummaryMetadata(userID)
}
