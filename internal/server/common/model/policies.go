package model

import (
	"sort"

	"laz/internal/common/util"
)

// MergeConnectionPolicies combines grants; a zero limit never overrides a grant.
func MergeConnectionPolicies(tags []PolicyTag) EffectiveConnectionPolicy {
	result := EffectiveConnectionPolicy{AllowedNodeIDs: []util.UUID{}}
	allowed := map[util.UUID]bool{}
	for _, tag := range tags {
		if tag.Status != StatusActive {
			continue
		}
		for _, id := range tag.AllowedNodeIDs {
			if !id.IsZero() {
				allowed[id] = true
			}
		}
		if tag.ConnectionLimit == ConnectionLimitUnlimited {
			result.ConnectionLimit = ConnectionLimitUnlimited
		} else if result.ConnectionLimit != ConnectionLimitUnlimited {
			result.ConnectionLimit = max(result.ConnectionLimit, tag.ConnectionLimit)
		}
	}
	for id := range allowed {
		result.AllowedNodeIDs = append(result.AllowedNodeIDs, id)
	}
	sort.Slice(result.AllowedNodeIDs, func(i, j int) bool { return result.AllowedNodeIDs[i].String() < result.AllowedNodeIDs[j].String() })
	return result
}
