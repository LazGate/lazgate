package hysteria

import (
	"slices"
	"testing"
)

func TestEffectiveWebChangesStagesAutomaticSharedHTTPS(t *testing.T) {
	for _, tc := range []struct {
		shared bool
		want   []string
	}{
		{shared: true, want: []string{":443"}},
		{shared: false, want: []string{":80", ":443"}},
	} {
		retired, staged := effectiveWebChanges(tc.shared, nil, []string{"auto"})
		if len(retired) != 0 || !slices.Equal(staged, tc.want) {
			t.Fatalf("shared %t, retired %v, staged %v", tc.shared, retired, staged)
		}
		retired, staged = effectiveWebChanges(tc.shared, []string{"auto"}, []string{"192.0.2.5:443"})
		if !slices.Equal(retired, tc.want) || !slices.Equal(staged, []string{"192.0.2.5:443"}) {
			t.Fatalf("move away from auto: retired %v, staged %v", retired, staged)
		}
	}
}
