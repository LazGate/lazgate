package operations

import "laz/internal/common/util"

func testID(name string) util.UUID {
	return util.MustParse("4ee0eb58-13da-4360-992d-5292f595b0a7").Derive(name)
}
