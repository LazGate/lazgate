package postgresuuid

import (
	"github.com/jackc/pgx/v5/pgtype"
	"laz/internal/common/util"
	"testing"
)

func TestPostgresUUIDCodec(t *testing.T) {
	id := util.New()
	types := pgtype.NewMap()
	for _, format := range []int16{pgtype.BinaryFormatCode, pgtype.TextFormatCode} {
		raw, err := types.Encode(pgtype.UUIDOID, format, Value(id), nil)
		if err != nil {
			t.Fatal(err)
		}
		var decoded util.UUID
		if err := types.Scan(pgtype.UUIDOID, format, raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded != id {
			t.Fatalf("roundtrip %v != %v", decoded, id)
		}
		if format == pgtype.BinaryFormatCode && len(raw) != 16 {
			t.Fatalf("size: %d", len(raw))
		}
	}
}

func TestAbsentUUIDUsesSQLNull(t *testing.T) {
	value := Value(util.UUID{})
	if value.Valid {
		t.Fatal("absent UUID must be NULL")
	}
	types := pgtype.NewMap()
	for _, format := range []int16{pgtype.BinaryFormatCode, pgtype.TextFormatCode} {
		raw, err := types.Encode(pgtype.UUIDOID, format, value, nil)
		if err != nil || raw != nil {
			t.Fatal(raw, err)
		}
		decoded := util.New()
		if err := types.Scan(pgtype.UUIDOID, format, nil, &decoded); err != nil || !decoded.IsZero() {
			t.Fatal(decoded, err)
		}
	}
}
