package updates

import "testing"

func TestAgentBaseAfterPanelUpgrade(t *testing.T) {
	const mirror = "https://mirror.example.org:8443/path/releases"
	for _, tc := range []struct{ base, version, want string }{
		{OfficialBase + "/download/v0.1.19", "v0.1.20", OfficialBase + "/download/v0.1.20"},
		{mirror + "/download/v0.1.19/", "0.1.20", mirror + "/download/v0.1.20"},
		{mirror + "/download/v0.1.20", "v0.1.20", mirror + "/download/v0.1.20"},
		{mirror + "/download/v0.1.19", "dev", mirror + "/download/v0.1.19"},
		{mirror + "/latest/download", "v0.1.20", mirror + "/latest/download"},
		{mirror + "/download/custom", "v0.1.20", mirror + "/download/custom"},
		{mirror + "/download/v0.1.19/assets", "v0.1.20", mirror + "/download/v0.1.19/assets"},
		{mirror, "v0.1.20", mirror},
	} {
		if got := (Source{Base: tc.base}).AgentBase(tc.version); got != tc.want {
			t.Errorf("%s %s: got %q, want %q", tc.base, tc.version, got, tc.want)
		}
	}
}
