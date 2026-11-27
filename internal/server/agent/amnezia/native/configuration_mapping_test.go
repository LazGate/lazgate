package native

import (
	"context"
	"testing"
)

func TestConfigurationDecoding(t *testing.T) {
	raw := "[Interface]\nAddress=10.8.1.1/24\nListenPort=51820\nPrivateKey=server\nMTU=bad\nJc=1\nJmin=2\nJmax=3\nS1=4\nS2=5\nS3=6\nS4=7\n[Peer]\nPrivateKey=peer\n"
	client := New(Options{Execute: func(context.Context, string) (string, error) { return raw, nil }})
	cfg, err := client.ReadConfiguration(context.Background())
	if err != nil || !cfg.Matches("10.8.1.1/24", 51820) || cfg.Identity(1376).PrivateKey != "server" || cfg.Identity(1376).MTU != 0 || !cfg.CPSDisabled() {
		t.Fatalf("configuration: %+v %v", cfg, err)
	}
	p, err := cfg.Parameters()
	if err != nil || p.JC != 1 || p.S4 != 7 {
		t.Fatalf("parameters: %+v %v", p, err)
	}
	for _, bad := range []string{"broken", "[Peer]\nPrivateKey=x", "[Interface]\n[Interface]\n"} {
		if _, err := DecodeConfiguration(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
