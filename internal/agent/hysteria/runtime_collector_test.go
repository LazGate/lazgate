package hysteria

import (
	"context"
	"errors"
	"laz/internal/agent/hysteria/native"
	"testing"
)

func TestRuntimeCollectorReportsServiceStatus(t *testing.T) {
	collector := NewRuntimeCollector(nil)
	collector.status = func(_ context.Context) (string, error) {
		return "active", nil
	}

	report, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect returned error: %v", err)
	}
	if report.Value.Status != "active" || len(report.Issues) != 0 {
		t.Fatalf("unexpected runtime report: %+v", report)
	}
}

func TestRuntimeCollectorReportsStatusFailure(t *testing.T) {
	collector := NewRuntimeCollector(nil)
	collector.status = func(context.Context) (string, error) {
		return "", errors.New("systemd unavailable")
	}

	report, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect returned error: %v", err)
	}
	if report.Value.Status != "unknown" || len(report.Issues) != 1 || report.Issues[0].Code != "status_unavailable" {
		t.Fatalf("unexpected runtime report: %+v", report)
	}
}

func TestRuntimeCollectorPreservesEmptyStatusIssue(t *testing.T) {
	client := native.New(native.Options{BaseURL: "", Secret: "", Run: func(context.Context, string, ...string) ([]byte, error) { return []byte(" \n"), nil }})
	report, err := NewRuntimeCollector(client.Status).Collect(context.Background())
	if err != nil || report.Value.Status != "unknown" || len(report.Issues) != 1 || report.Issues[0].Code != "status_empty" {
		t.Fatalf("%+v %v", report, err)
	}
}
