package store

import (
	"database/sql"
	"errors"

	"laz/internal/common/digest"
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/subcode"
)

// The counter row serializes allocation on both PostgreSQL and SQLite.
func (s *SQLStore) allocateCode(tx *sql.Tx, key token.Token) (string, error) {
	var ordinal int64
	if err := tx.QueryRow("UPDATE subscription_code_counter SET issued=issued+1 WHERE singleton=1 RETURNING issued").Scan(&ordinal); err != nil {
		return "", err
	}
	for attempt := uint32(0); attempt < 8; attempt++ {
		code := subcode.Derive(key, ordinal, attempt)
		res, err := tx.Exec(s.rebind("INSERT INTO subscription_codes(token_hash,code_hash,ordinal,attempt) VALUES(?,?,?,?) ON CONFLICT(code_hash) DO NOTHING"), key.Hash(), digest.Sum256([]byte(code)), ordinal, attempt)
		if err != nil {
			return "", err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return "", err
		}
		if n == 1 {
			return code, nil
		}
	}
	return "", errors.New("subscription code allocation failed")
}

func (s *SQLStore) SubscriptionCode(key token.Token) (string, error) {
	if key.IsZero() {
		return "", errors.New("empty subscription token")
	}
	var ordinal int64
	var attempt uint32
	err := s.queryRow("SELECT ordinal,attempt FROM subscription_codes WHERE token_hash=?", key.Hash()).Scan(&ordinal, &attempt)
	if err != nil {
		return "", convertErr(err)
	}
	return subcode.Derive(key, ordinal, attempt), nil
}
func (s *SecureStore) SubscriptionCode(key token.Token) (string, error) {
	return s.inner.SubscriptionCode(key)
}
func (s *SQLStore) SubscriptionTokenHashByCode(hash digest.SHA256) (digest.SHA256, error) {
	var result digest.SHA256
	err := s.queryRow("SELECT token_hash FROM subscription_codes WHERE code_hash=?", hash).Scan(&result)
	return result, convertErr(err)
}
func (s *SecureStore) SubscriptionTokenHashByCode(hash digest.SHA256) (digest.SHA256, error) {
	return s.inner.SubscriptionTokenHashByCode(hash)
}

func (s *SQLStore) issueBundleCodes(tx *sql.Tx, groupID, connectionID util.UUID) error {
	if err := s.issueGroupCode(tx, groupID); err != nil {
		return err
	}
	return s.issueConnectionCode(tx, connectionID)
}

func (s *SQLStore) issueGroupCode(tx *sql.Tx, groupID util.UUID) error {
	key, err := token.New()
	if err != nil {
		return err
	}
	encrypted, err := s.tokenBox.Encrypt([]byte(key.String()))
	if err != nil {
		return err
	}
	res, err := tx.Exec(s.rebind("INSERT INTO connection_group_tokens(group_id,token_encrypted,token_hash) VALUES(?,?,?) ON CONFLICT(group_id) DO NOTHING"), s.sqlArgs(groupID, string(encrypted), key.Hash())...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	_, err = s.allocateCode(tx, key)
	return err
}

func (s *SQLStore) issueConnectionCode(tx *sql.Tx, connectionID util.UUID) error {
	key, err := token.New()
	if err != nil {
		return err
	}
	encrypted, err := s.encryptToken(key)
	if err != nil {
		return err
	}
	t := ts(now())
	r := connectionSubscriptionTokenRecord(model.ConnectionSubscriptionToken{ID: NewID("cst"), ConnectionID: connectionID, TokenHash: key.Hash(), Status: model.StatusActive})
	_, err = tx.Exec(s.rebind("INSERT INTO connection_subscription_tokens(id,connection_id,token_encrypted,token_hash,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?)"), s.sqlArgs(r.ID, r.ConnectionID, encrypted, r.TokenHash, r.Status, t, t)...)
	if err != nil {
		return err
	}
	_, err = s.allocateCode(tx, key)
	return err
}

// InitializeSubscriptionCodes runs after opening encrypted storage. Existing
// objects without codes are provisioned before serving requests. Never reissue
// credentials for revoked or expired grants.
func (s *SecureStore) InitializeSubscriptionCodes() error {
	if s.box == nil {
		return errors.New("subscription codes require encrypted storage")
	}
	db := s.inner
	tx, err := db.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT 'group',g.id,t.token_encrypted FROM connection_groups g
 JOIN users u ON u.id=g.user_id
 LEFT JOIN connection_group_tokens t ON t.group_id=g.id
 LEFT JOIN subscription_codes sc ON sc.token_hash=t.token_hash
 WHERE u.system_user=0 AND sc.token_hash IS NULL
 UNION ALL
 SELECT 'connection',c.id,t.token_encrypted FROM connections c
 JOIN users u ON u.id=c.user_id
 LEFT JOIN connection_subscription_tokens t ON t.connection_id=c.id
 LEFT JOIN subscription_codes sc ON sc.token_hash=t.token_hash
 WHERE u.system_user=0 AND c.desired_status!='deleted' AND sc.token_hash IS NULL
 AND (t.id IS NULL OR t.status='active')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type pending struct {
		scope     string
		id        util.UUID
		encrypted sql.NullString
	}
	var objects []pending
	for rows.Next() {
		var item pending
		if err = rows.Scan(&item.scope, &item.id, &item.encrypted); err != nil {
			return err
		}
		objects = append(objects, item)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, item := range objects {
		if !item.encrypted.Valid {
			if item.scope == "group" {
				err = db.issueGroupCode(tx, item.id)
			} else {
				err = db.issueConnectionCode(tx, item.id)
			}
		} else {
			var key token.Token
			if item.scope == "group" {
				key, err = s.decodeGroupToken(item.encrypted.String)
			} else {
				key, err = db.decryptToken(item.encrypted.String)
			}
			if err == nil {
				_, err = db.allocateCode(tx, key)
			}
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
