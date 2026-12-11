package store

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

func streamSession(session model.AuthSession) sessionstreams.Session {
	return sessionstreams.Session{ID: session.ID, IdentityID: session.IdentityID, UserID: session.UserID, ExpiresAt: session.SessionExpiresAt(), AccessExpiresAt: session.ExpiresAt, TokenHash: session.TokenHash}
}

// restoreStreamSessions is called only before serving requests at startup.
func (s *SQLStore) restoreStreamSessions() error {
	s.sessionStreams.Expire = func(id util.UUID) error { return s.revokeSessionsTx([]util.UUID{id}, nil) }
	if s.authDB == nil {
		return nil
	}
	rows, err := s.authQuery(authSessionSelectSQL+` where status=?`, model.StatusActive)
	if err != nil {
		return err
	}

	defer rows.Close()
	var expired []util.UUID
	for rows.Next() {
		session, err := scanAuthSession(rows)
		if err != nil {
			return err
		}
		if s.sessionStreams.AddSession(streamSession(session)) == nil {
			expired = append(expired, session.ID)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(expired) > 0 {
		return s.revokeSessionsTx(expired, nil)
	}
	return nil
}
