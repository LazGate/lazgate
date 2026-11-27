package hysteria

import (
	"context"
	"errors"
	"laz/internal/agent/hysteria/native"

	agentcommon "laz/internal/agent/common"
)

type RuntimeCollector struct {
	status func(context.Context) (string, error)
}

func NewRuntimeCollector(status func(context.Context) (string, error)) *RuntimeCollector {
	return &RuntimeCollector{status: status}
}

func (c *RuntimeCollector) Collect(ctx context.Context) (agentcommon.CollectionResult[agentcommon.RuntimeSnapshot], error) {
	if c == nil {
		return agentcommon.CollectionResult[agentcommon.RuntimeSnapshot]{
			Value:  agentcommon.RuntimeSnapshot{Status: "unknown"},
			Issues: []agentcommon.CollectionIssue{{Code: "collector_unavailable", Message: "Hysteria runtime collector is nil"}},
		}, nil
	}
	report := agentcommon.CollectionResult[agentcommon.RuntimeSnapshot]{Value: agentcommon.RuntimeSnapshot{Status: "unknown"}}
	status, err := c.status(ctx)
	if errors.Is(err, native.ErrEmptyStatus) {
		report.Issues = append(report.Issues, agentcommon.CollectionIssue{Code: "status_empty", Message: err.Error()})
		return report, nil
	}
	if err != nil {
		report.Issues = append(report.Issues, agentcommon.CollectionIssue{Code: "status_unavailable", Message: agentcommon.SanitizeMessage(err.Error())})
		return report, nil
	}
	report.Value.Status = status
	return report, nil
}
