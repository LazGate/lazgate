package native

import (
	"context"
	"testing"
	"time"
)

func TestOptionsPreserveDefaultsAndDependencies(t *testing.T) {
	for _, options := range []Options{{}, {LogLines: -1}} {
		c := New(options)
		if c.options.LogLines != 80 || c.options.ServiceName != "" || c.run == nil || c.webPresent == nil || c.http.Timeout != 10*time.Second {
			t.Fatal("changed defaults")
		}
	}
	called := false
	c := New(Options{BaseURL: "http://localhost:9999///", Secret: " secret ", ConfigPath: " config ", ServiceName: " service ", LogLines: 7,
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			called = true
			if name != "systemctl" || args[1] != " service " {
				t.Fatalf("changed command: %s %v", name, args)
			}
			return []byte("active\n"), nil
		},
		WebPresent: func() (bool, error) { return true, nil },
	})
	if c.baseURL != "http://localhost:9999" || c.secret != " secret " || c.ConfigPath() != " config " || c.options.LogLines != 7 {
		t.Fatal("changed normalization")
	}
	if status, err := c.Status(context.Background()); err != nil || status != "active" || !called {
		t.Fatalf("runner: %s %v", status, err)
	}
	if present, err := c.ManagedWebPresent(); err != nil || !present {
		t.Fatal("web probe dependency not injected")
	}
}
