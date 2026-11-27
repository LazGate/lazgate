package amnezia

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Run only inside a disposable network namespace/container with CAP_NET_ADMIN.
func TestKernel(t *testing.T) {
	if os.Getenv("LAZ_TEST_IPSET") != "1" {
		t.Skip("requires isolated Linux network namespace")
	}
	m, _, offline, executor := firewallFixture(t)
	ctx := context.Background()
	*executor = func(ctx context.Context, args []string, input []byte) error {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Stdin = bytes.NewReader(input)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %w: %s", args, err, output)
		}
		return nil
	}
	if err := m.applyFirewall(ctx, []string{"NL"}, false, false); err != nil {
		t.Fatal(err)
	}
	// Repeated application must not accumulate rules.
	if err := m.applyFirewall(ctx, []string{"NL"}, false, false); err != nil {
		t.Fatal(err)
	}
	for _, bin := range []string{"iptables", "ip6tables"} {
		output, err := exec.Command(bin, "-S", "FORWARD").CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %s", err, output)
		}
		if strings.Count(string(output), "lazgate-awg-geoip") != 1 {
			t.Fatalf("duplicate or missing rule: %s", output)
		}
		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		if !strings.Contains(lines[1], "-i awg0") || !strings.Contains(lines[1], "dst") {
			t.Fatalf("wrong rule: %s", output)
		}
		fields := strings.Fields(lines[1])
		var set string
		for i, v := range fields {
			if v == "--match-set" {
				set = fields[i+1]
			}
		}
		address := "203.0.113.1"
		if bin == "ip6tables" {
			address = "2001:db8::1"
		}
		if err := runKernel(ctx, []string{"ipset", "test", set, address}, nil); err != nil {
			t.Fatal(err)
		}
	}
	*offline = true
	if err := m.applyFirewall(ctx, []string{"NL"}, true, false); err != nil {
		t.Fatal(err)
	}
	for _, bin := range []string{"iptables", "ip6tables"} {
		output, err := exec.Command(bin, "-S", "FORWARD").CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		fields := strings.Fields(string(output))
		var set string
		for i, v := range fields {
			if v == "--match-set" {
				set = fields[i+1]
				break
			}
		}
		address := "169.254.169.254"
		if bin == "ip6tables" {
			address = "fd00:ec2::254"
		}
		if err := runKernel(ctx, []string{"ipset", "test", set, address}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.RestoreFirewall(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.applyFirewall(ctx, []string{"NL"}, false, false); err != nil {
		t.Fatal(err)
	}
	remaining, err := exec.Command("ipset", "save").CombinedOutput()
	if err != nil || strings.Contains(string(remaining), "169.254.0.0/16") || !strings.Contains(string(remaining), "203.0.113.0/24") {
		t.Fatalf("internal toggle must preserve countries: %v %s", err, remaining)
	}
	if err := m.applyFirewall(ctx, nil, false, false); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("ipset", "save").CombinedOutput()
	if err != nil || strings.Contains(string(output), "add ") {
		t.Fatalf("disable left entries: %v %s", err, output)
	}
}

func runKernel(ctx context.Context, args []string, input []byte) error {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin = bytes.NewReader(input)
	return cmd.Run()
}
