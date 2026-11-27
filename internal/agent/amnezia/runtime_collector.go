package amnezia

import (
	"context"

	agentcommon "laz/internal/agent/common"
)

type RuntimeCollector struct {
	tools interface {
		Status(context.Context) (string, error)
	}
}

func NewRuntimeCollector(tools interface {
	Status(context.Context) (string, error)
}) *RuntimeCollector {
	return &RuntimeCollector{tools: tools}
}

func (c *RuntimeCollector) Collect(ctx context.Context) (agentcommon.CollectionResult[agentcommon.RuntimeSnapshot], error) {
	if c == nil {
		return agentcommon.CollectionResult[agentcommon.RuntimeSnapshot]{
			Value:  agentcommon.RuntimeSnapshot{Status: "unknown"},
			Issues: []agentcommon.CollectionIssue{{Code: "collector_unavailable", Message: "AmneziaWG runtime collector is nil"}},
		}, nil
	}
	report := agentcommon.CollectionResult[agentcommon.RuntimeSnapshot]{Value: agentcommon.RuntimeSnapshot{Status: "unknown"}}
	if c.tools == nil {
		report.Issues = append(report.Issues, agentcommon.CollectionIssue{Code: "tools_unavailable", Message: "AmneziaWG tools are not configured"})
		return report, nil
	}
	if status, err := c.tools.Status(ctx); err != nil {
		report.Issues = append(report.Issues, agentcommon.CollectionIssue{Code: "status_unavailable", Message: agentcommon.SanitizeMessage(err.Error())})
	} else {
		report.Value.Status = agentcommon.SanitizeMessage(status)
	}
	return report, nil
}
