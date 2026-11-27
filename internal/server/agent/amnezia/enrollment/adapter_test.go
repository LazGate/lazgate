package enrollment

import (
	"laz/internal/server/common/model"
	"testing"
)

func TestAvailableIPv4(t *testing.T) {
	c := model.AmneziaWGNodeConfig{ServerIPv4: "10.8.0.1", FirstClientIPv4: "10.8.0.1", LastClientIPv4: "10.8.0.3"}
	for _, tc := range []struct {
		name string
		used []string
		want string
	}{
		{"server reserved", nil, "10.8.0.2"},
		{"skip assigned", []string{"10.8.0.2"}, "10.8.0.3"},
		{"exhausted", []string{"10.8.0.2", "10.8.0.3"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := nextAvailableIPv4(c, tc.used)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatal(got, err)
			}
		})
	}
}
