package admin

import (
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
)

type AuditPage struct {
	Items   []model.AuditLog
	HasMore bool
}

func ReadAudit(st AuditStore, query model.AuditQuery) (AuditPage, error) {
	if (!query.From.IsZero() && !query.To.IsZero() && query.From.After(query.To)) || query.BeforeTime.IsZero() != query.BeforeID.IsZero() {
		return AuditPage{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "Некорректный период или курсор аудита"}
	}
	items, err := st.QueryAuditLogs(query)
	if err != nil {
		return AuditPage{}, err
	}
	more := len(items) > 50
	if more {
		items = items[:50]
	}
	for i := range items {
		items[i].Details = ""
	}
	return AuditPage{Items: items, HasMore: more}, nil
}
