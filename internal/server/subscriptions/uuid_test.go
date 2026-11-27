package subscriptions

import "laz/internal/common/util"

func testUUID(label string) util.UUID {
	return util.MustParse("76e21bc1-6e09-46ad-9b6e-dba8fe2e15d9").Derive(label)
}
