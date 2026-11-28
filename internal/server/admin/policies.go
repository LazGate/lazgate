package admin

import (
	"strings"
	"unicode/utf8"

	"laz/internal/common/util"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
)

type PolicyInput struct {
	AllNodes bool
	Name     string
	Nodes    []util.UUID
	Limit    int
	Users    []util.UUID
}

func SavePolicy(st PolicyStore, id util.UUID, input PolicyInput) (model.PolicyTag, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 80 || strings.ContainsAny(input.Name, "\r\n\x00") {
		return model.PolicyTag{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "Название должно содержать от 1 до 80 символов"}
	}
	if input.Limit < -1 || input.Limit > 10000 {
		return model.PolicyTag{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "Лимит подключений: от 0 до 10000 или без ограничения"}
	}
	if len(input.Users) > 10000 || len(input.Nodes) > 1000 {
		return model.PolicyTag{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "Слишком много пользователей или серверов"}
	}
	if input.AllNodes {
		input.Nodes = nil
	}
	input.Users = UniqueIDs(input.Users)
	input.Nodes = UniqueIDs(input.Nodes)
	nodes := map[util.UUID]bool{}
	for _, n := range st.ListNodes() {
		nodes[n.ID] = n.Status == model.StatusActive
	}
	for _, node := range input.Nodes {
		if !nodes[node] {
			return model.PolicyTag{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "Выбранный сервер недоступен или удалён"}
		}
	}
	for _, userID := range input.Users {
		u, err := st.GetUser(userID)
		if err != nil || u.Status == model.UserStatusDeleted {
			return model.PolicyTag{}, apperrors.Failure{Kind: apperrors.Invalid, Message: "Выбранный пользователь удалён или не найден"}
		}
	}
	return st.SaveAccessPolicy(model.PolicyTag{AllNodes: input.AllNodes, ID: id, Name: input.Name, AllowedNodeIDs: input.Nodes, ConnectionLimit: input.Limit}, input.Users)
}
func UniqueIDs(ids []util.UUID) []util.UUID {
	out := []util.UUID{}
	seen := map[util.UUID]bool{}
	for _, id := range ids {
		if !id.IsZero() && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
