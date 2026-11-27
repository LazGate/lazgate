package subscriptions

import (
	"context"
	"errors"
	"laz/internal/server/common/storageerrors"
	"testing"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type shortLinkStore struct {
	link    model.ShortLink
	creates int
}

func (*shortLinkStore) ListConfigProfiles() []model.ConfigProfile {
	return []model.ConfigProfile{{Slug: "all", Status: model.StatusActive, Client: "happ", Kind: "hp_subscription", ConfigTemplate: `{"type":"happ_subscription_profile"}`}}
}

func (s *shortLinkStore) GetShortLinkByTokenProfile(id util.UUID, profile string) (model.ShortLink, error) {
	if s.link.SubscriptionTokenID == id && s.link.Profile == profile {
		return s.link, nil
	}
	return model.ShortLink{}, storageerrors.ErrNotFound
}

func (s *shortLinkStore) CreateShortLink(link model.ShortLink) (model.ShortLink, error) {
	s.creates++
	s.link = link
	return link, nil
}

func TestShortLinkUsesTokenAndUUIDSubscriptionReference(t *testing.T) {
	st := &shortLinkStore{}
	s := New(st)
	subscription := model.ConnectionSubscriptionToken{ID: testUUID("subscription")}
	token := accesstoken.Token{1, 2, 3}
	targetCalls, generatorCalls := 0, 0
	target := func(id accesstoken.Token) string {
		targetCalls++
		if id != token {
			t.Fatalf("target token=%v", id)
		}
		return "https://example.test/s/" + id.String()
	}
	generate := func() (accesstoken.Token, error) { generatorCalls++; return token, nil }
	encrypt := func(_ context.Context, raw string) (string, error) { return "encrypted:" + raw, nil }
	for i := 0; i < 2; i++ {
		link, err := s.GetOrCreateHPShortLink(context.Background(), subscription, "all", target, generate, encrypt)
		if err != nil {
			t.Fatal(err)
		}
		if link.ID != token || link.SubscriptionTokenID != subscription.ID || link.EncryptedURL != "encrypted:https://example.test/s/"+token.String() {
			t.Fatalf("link=%+v", link)
		}
	}
	if st.creates != 1 || generatorCalls != 1 || targetCalls != 1 {
		t.Fatalf("creates=%d generated=%d targets=%d", st.creates, generatorCalls, targetCalls)
	}
}

func TestShortLinkTokenGenerationFailureHasNoSideEffects(t *testing.T) {
	st := &shortLinkStore{}
	failure := errors.New("token generation failed")
	_, err := New(st).GetOrCreateHPShortLink(context.Background(), model.ConnectionSubscriptionToken{ID: testUUID("subscription")}, "all",
		func(accesstoken.Token) string { t.Fatal("unexpected target call"); return "" },
		func() (accesstoken.Token, error) { return accesstoken.Token{}, failure },
		func(context.Context, string) (string, error) { t.Fatal("unexpected encrypt call"); return "", nil })
	if !errors.Is(err, failure) || st.creates != 0 {
		t.Fatalf("creates=%d err=%v", st.creates, err)
	}
}
