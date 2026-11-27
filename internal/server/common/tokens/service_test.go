package tokens

import (
	"testing"
	"time"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

type tokenStore struct {
	portals       []model.UserPortalToken
	subscriptions []model.ConnectionSubscriptionToken
}

func (s *tokenStore) ReusableUserPortalToken(id util.UUID, at time.Time) (model.UserPortalToken, error) {
	for _, v := range s.portals {
		if v.UserID == id && reusable(v.Status, v.Token, v.ExpiresAt, at) {
			return v, nil
		}
	}
	return model.UserPortalToken{}, storageerrors.ErrNotFound
}
func (s *tokenStore) ReusableConnectionSubscriptionToken(id util.UUID, at time.Time) (model.ConnectionSubscriptionToken, error) {
	for _, v := range s.subscriptions {
		if v.ConnectionID == id && reusable(v.Status, v.Token, v.ExpiresAt, at) {
			return v, nil
		}
	}
	return model.ConnectionSubscriptionToken{}, storageerrors.ErrNotFound
}
func (s *tokenStore) CreateUserPortalToken(v model.UserPortalToken) (model.UserPortalToken, error) {
	v.ID, v.Status = util.New(), model.StatusActive
	s.portals = append(s.portals, v)
	return v, nil
}
func (s *tokenStore) CreateConnectionSubscriptionToken(v model.ConnectionSubscriptionToken) (model.ConnectionSubscriptionToken, error) {
	v.ID, v.Status = util.New(), model.StatusActive
	s.subscriptions = append(s.subscriptions, v)
	return v, nil
}

func TestPortalAndSubscriptionTokens(t *testing.T) {
	st := &tokenStore{}
	s := New(st)
	id := util.MustParse("662c7d1d-d2af-407b-b582-a97c71523ac9")
	portal, record, err := s.GetOrCreatePortal(id, time.Time{})
	if err != nil || portal.IsZero() || record.UserID != id || record.Token != portal || record.TokenHash != portal.Hash() {
		t.Fatalf("portal creation: %+v %v", record, err)
	}
	again, _, err := s.GetOrCreatePortal(id, time.Time{})
	if err != nil || again != portal {
		t.Fatal("portal token was not reused")
	}
	sub, subRecord, err := s.GetOrCreateSubscription(id, time.Time{})
	if err != nil || sub.IsZero() || subRecord.ConnectionID != id || subRecord.Token != sub || subRecord.TokenHash != sub.Hash() {
		t.Fatalf("subscription creation: %+v %v", subRecord, err)
	}
	again, _, err = s.GetOrCreateSubscription(id, time.Time{})
	if err != nil || again != sub {
		t.Fatal("subscription token was not reused")
	}
	if portal == sub {
		t.Fatal("separate grants shared a token")
	}
}

func TestOnlyActiveNonzeroUnexpiredTokensReusable(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		status model.Status
		token  accesstoken.Token
		expiry time.Time
		want   bool
	}{
		{model.StatusActive, accesstoken.Token{1}, time.Time{}, true},
		{model.StatusActive, accesstoken.Token{1}, now.Add(time.Hour), true},
		{model.StatusActive, accesstoken.Token{}, time.Time{}, false},
		{model.StatusDeleted, accesstoken.Token{1}, time.Time{}, false},
		{model.StatusActive, accesstoken.Token{1}, now.Add(-time.Hour), false},
	} {
		if got := reusable(tc.status, tc.token, tc.expiry, now); got != tc.want {
			t.Fatalf("reusable=%v want=%v", got, tc.want)
		}
	}
}
