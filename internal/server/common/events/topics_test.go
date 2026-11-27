package events

import (
	"testing"

	"laz/internal/common/util"
)

func TestUUIDTopics(t *testing.T) {
	id := util.MustParse("ABCDEF01-2345-4678-9012-345678901234")
	if got := AdminTopic(id); got != "admin:abcdef01-2345-4678-9012-345678901234" {
		t.Fatal(got)
	}
	if got := ClientTopic(id); got != "client:abcdef01-2345-4678-9012-345678901234" {
		t.Fatal(got)
	}
}
