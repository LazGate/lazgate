package model

import (
	"testing"

	"laz/internal/common/util"
)

func TestMergeConnectionPolicies(t *testing.T) {
	tags := []PolicyTag{{Status: StatusActive, AllowedNodeIDs: []util.UUID{util.New()}, ConnectionLimit: 2}, {Status: StatusActive, AllowedNodeIDs: []util.UUID{util.New()}, ConnectionLimit: 3}, {Status: StatusDeleted, AllowedNodeIDs: []util.UUID{util.New()}, ConnectionLimit: -1}}
	result := MergeConnectionPolicies(tags)
	if result.ConnectionLimit != 3 || len(result.AllowedNodeIDs) != 2 {
		t.Fatalf("%+v", result)
	}
	tags = append(tags, PolicyTag{Status: StatusActive, ConnectionLimit: -1})
	if MergeConnectionPolicies(tags).ConnectionLimit != -1 {
		t.Fatal("unlimited must win")
	}
	if MergeConnectionPolicies(nil).ConnectionLimit != 0 {
		t.Fatal("no policies must deny creation")
	}
}
