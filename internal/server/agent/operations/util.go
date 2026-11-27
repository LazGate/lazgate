package operations

import (
	"encoding/json"

	"laz/internal/common/util"
)

func NewMessageID(_ string) util.UUID {
	return util.New()
}

func MustJSON(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(raw)
}
