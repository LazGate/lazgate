package store

import (
	"errors"

	accesstoken "laz/internal/common/security/token"
)

func (s *SQLStore) encryptToken(token accesstoken.Token) (string, error) {
	if s.tokenBox == nil {
		return "", errors.New("token persistence requires an encryption key")
	}
	if token.IsZero() {
		return "", errors.New("token must not be zero")
	}
	ciphertext, err := s.tokenBox.Encrypt(token[:])
	return string(ciphertext), err
}

func (s *SQLStore) decryptToken(ciphertext string) (accesstoken.Token, error) {
	if s.tokenBox == nil {
		return accesstoken.Token{}, errors.New("token persistence requires an encryption key")
	}
	plain, err := s.tokenBox.Decrypt([]byte(ciphertext))
	if err != nil {
		return accesstoken.Token{}, err
	}
	var token accesstoken.Token
	if err = token.Scan(plain); err != nil {
		return accesstoken.Token{}, err
	}
	if token.IsZero() {
		return accesstoken.Token{}, errors.New("stored token must not be zero")
	}
	return token, nil
}
