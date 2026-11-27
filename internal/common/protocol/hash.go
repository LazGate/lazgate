package protocol

import (
	"fmt"
	digest "laz/internal/common/digest"

	commonproto "laz/generated/nodeproto/agentcommon"
)

func ToProtoHash(hash digest.SHA256) *commonproto.SHA256Hash {
	if hash.IsZero() {
		return nil
	}
	return &commonproto.SHA256Hash{Value: hash.Bytes()}
}

func FromProtoHash(hash *commonproto.SHA256Hash) (digest.SHA256, error) {
	if hash == nil {
		return digest.SHA256{}, fmt.Errorf("SHA-256 hash is required")
	}
	value, err := digest.FromBytes(hash.Value)
	if err != nil {
		return digest.SHA256{}, err
	}
	if value.IsZero() {
		return digest.SHA256{}, fmt.Errorf("SHA-256 hash must not be zero")
	}
	return value, nil
}

func OptionalFromProtoHash(hash *commonproto.SHA256Hash) (digest.SHA256, error) {
	if hash == nil {
		return digest.SHA256{}, nil
	}
	return FromProtoHash(hash)
}
