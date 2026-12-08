package country

import (
	_ "embed"
	"encoding/json"
	"slices"
)

// ISO 3166-1 alpha-2 assignments from iso-codes v4.19.0:
// https://salsa.debian.org/iso-codes-team/iso-codes/-/blob/v4.19.0/data/iso_3166-1.json
//
//go:embed codes.json
var catalog []byte

var codes = func() []string {
	var values []string
	if err := json.Unmarshal(catalog, &values); err != nil {
		panic(err)
	}
	return values
}()

func Codes() []string { return slices.Clone(codes) }

func Valid(code string) bool {
	_, ok := slices.BinarySearch(codes, code)
	return ok
}
