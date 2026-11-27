package store

import (
	"crypto/sha256"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
)

// Fixture labels are deterministic only in tests; production IDs are random UUIDs.
func testUUID(label string) util.UUID {
	if label == "" {
		return util.UUID{}
	}
	sum := sha256.Sum256([]byte(label))
	var id util.UUID
	copy(id[:], sum[:16])
	id[6] = (id[6] & 15) | 64
	id[8] = (id[8] & 63) | 128
	return id
}

func testToken(label string) accesstoken.Token {
	return accesstoken.Token(sha256.Sum256([]byte(label)))
}
func testHash(label string) digest.SHA256 { return digest.Sum256([]byte(label)) }

func testSQLUUID(s *SQLStore) string {
	if s.dialect == "postgres" {
		return "gen_random_uuid()"
	}
	return "randomblob(16)"
}
