package util

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
)

// UUID is an internal identifier. The zero value denotes an absent identifier.
type UUID [16]byte

func New() UUID { return UUID(uuid.New()) }

// Derive returns a stable identifier within an existing entity's namespace.
// Queue steps use it to keep the same idempotency key across retries.
func (id UUID) Derive(name string) UUID {
	return UUID(uuid.NewSHA1(uuid.UUID(id), []byte(name)))
}

func Parse(value string) (UUID, error) {
	if len(value) != 36 {
		return UUID{}, fmt.Errorf("UUID must have canonical 36-character form")
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return UUID{}, fmt.Errorf("invalid UUID: %w", err)
	}
	if id == uuid.Nil {
		return UUID{}, fmt.Errorf("UUID must not be zero")
	}
	return UUID(id), nil
}

func MustParse(value string) UUID {
	id, err := Parse(value)
	if err != nil {
		panic(err)
	}
	return id
}

func FromBytes(value []byte) (UUID, error) {
	if len(value) != 16 {
		return UUID{}, fmt.Errorf("UUID must contain exactly 16 bytes")
	}
	id := UUID(value)
	if id.IsZero() {
		return UUID{}, fmt.Errorf("UUID must not be zero")
	}
	return id, nil
}

func (id UUID) IsZero() bool   { return id == UUID{} }
func (id UUID) String() string { return uuid.UUID(id).String() }
func (id UUID) Bytes() []byte  { return append([]byte(nil), id[:]...) }

func (id UUID) MarshalText() ([]byte, error) { return []byte(id.String()), nil }
func (id *UUID) UnmarshalText(value []byte) error {
	parsed, err := Parse(string(value))
	if err != nil {
		return err
	}
	*id = parsed
	return nil
}
func (id UUID) MarshalJSON() ([]byte, error) {
	if id.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(id.String())
}
func (id *UUID) UnmarshalJSON(value []byte) error {
	if string(value) == "null" {
		*id = UUID{}
		return nil
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		return err
	}
	return id.UnmarshalText([]byte(text))
}

// Value binds binary UUIDs in SQLite. PostgreSQL binding belongs to its storage adapter.
func (id UUID) Value() (driver.Value, error) {
	if id.IsZero() {
		return nil, nil
	}
	return id.Bytes(), nil
}
func (id *UUID) Scan(value any) error {
	var parsed UUID
	var err error
	switch value := value.(type) {
	case nil:
	case []byte:
		parsed, err = FromBytes(value)
	case string:
		parsed, err = Parse(value)
	case [16]byte:
		parsed, err = FromBytes(value[:])
	default:
		err = fmt.Errorf("cannot scan %T as UUID", value)
	}
	if err != nil {
		return err
	}
	*id = parsed
	return nil
}
