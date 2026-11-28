package web

import (
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"testing"
)

type failingSummaryStore struct {
	Store
	stage   string
	failure error
}

func (s failingSummaryStore) ConnectionGroups(util.UUID) ([]model.ConnectionGroup, error) {
	if s.stage == "groups" {
		return nil, s.failure
	}
	return nil, nil
}
func (s failingSummaryStore) ListClientProfiles(string) ([]model.ClientProfile, error) {
	if s.stage == "profiles" {
		return nil, s.failure
	}
	return nil, nil
}
func (s failingSummaryStore) GetRepresentationSettings(util.UUID) (model.RepresentationSettings, error) {
	return model.RepresentationSettings{}, s.failure
}
func TestPageSummaryPropagatesStorageErrors(t *testing.T) {
	failure := errors.New("database unavailable")
	for _, stage := range []string{"groups", "profiles", "catalog"} {
		t.Run(stage, func(t *testing.T) {
			app := &App{store: failingSummaryStore{stage: stage, failure: failure}}
			summary := model.UserSummary{}
			if stage == "catalog" {
				summary.Connections = append(summary.Connections, model.ConnectionSummary{Connection: model.Connection{DesiredStatus: model.ConnectionStatusActive}})
			}
			payload, err := app.pageSummary(summary)
			if !errors.Is(err, failure) || payload != nil {
				t.Fatalf("partial success: %v, %v", payload, err)
			}
		})
	}
}
