package web

import (
	"errors"
	"laz/internal/server/common/storageerrors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type exportSummaryStore struct {
	Store
	config model.IssuedConfig
	owner  util.UUID
}

func TestQRCodeRejectsMalformedAndWrongKindIDsBeforeStorage(t *testing.T) {
	app := New(Config{})
	for _, ref := range []qrReference{
		{Kind: qrKindConfig, ID: "invalid"},
		{Kind: qrKindConfig, ID: (accesstoken.Token{1}).String()},
		{Kind: qrKindConfig, ID: "00000000-0000-0000-0000-000000000000"},
		{Kind: qrKindConfig, ID: " " + util.New().String()},
		{Kind: qrKindHPLink, ID: util.New().String()},
		{Kind: qrKindHPLink, ID: (accesstoken.Token{1}).String() + "="},
		{Kind: qrKindHPLink, ID: strings.Repeat("A", 43)},
		{Kind: "unknown", ID: util.New().String()},
	} {
		w := httptest.NewRecorder()
		app.writeReferencedQRCode(w, ref, util.New())
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%+v: status %d", ref, w.Code)
		}
	}
}

type qrLinkStore struct {
	Store
	link       model.ShortLink
	token      model.ConnectionSubscriptionToken
	connection model.Connection
}

func (s qrLinkStore) GetShortLink(id accesstoken.Token) (model.ShortLink, error) {
	if id != s.link.ID {
		return model.ShortLink{}, storageerrors.ErrNotFound
	}
	return s.link, nil
}
func (s qrLinkStore) GetConnectionSubscriptionToken(id util.UUID) (model.ConnectionSubscriptionToken, error) {
	if id != s.token.ID {
		return model.ConnectionSubscriptionToken{}, storageerrors.ErrNotFound
	}
	return s.token, nil
}
func (s qrLinkStore) GetConnection(id util.UUID) (model.Connection, error) {
	if id != s.connection.ID {
		return model.Connection{}, storageerrors.ErrNotFound
	}
	return s.connection, nil
}

func TestHPQRCodeUsesTokenIDAndChecksOwner(t *testing.T) {
	owner := util.New()
	connection := model.Connection{ID: util.New(), UserID: owner}
	token := model.ConnectionSubscriptionToken{ID: util.New(), ConnectionID: connection.ID, Status: model.StatusActive}
	link := model.ShortLink{ID: accesstoken.Token{1}, SubscriptionTokenID: token.ID, Status: model.StatusActive, EncryptedURL: "happ://test"}
	app := New(Config{Store: qrLinkStore{link: link, token: token, connection: connection}})
	ref := qrReference{Kind: qrKindHPLink, ID: link.ID.String()}
	value, err := app.resolveQRCodeValue(ref, owner)
	if err != nil || value != link.EncryptedURL {
		t.Fatalf("HP QR round trip: %q %v", value, err)
	}
	if _, err := app.resolveQRCodeValue(ref, util.New()); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatalf("other owner: %v", err)
	}
}

func (s exportSummaryStore) Summary(userID util.UUID) (model.UserSummary, error) {
	if userID != s.owner {
		return model.UserSummary{}, storageerrors.ErrNotFound
	}
	return model.UserSummary{Configs: []model.IssuedConfig{s.config}}, nil
}

func TestExistingAmneziaConfigExportsVPNURLAndKeepsOriginal(t *testing.T) {
	conf := "[Interface]\nPrivateKey = private\nAddress = 10.8.1.2/32\nDNS = 1.1.1.1\nMTU = 1280\nJc = 4\n[Peer]\nPublicKey = public\nPresharedKey = psk\nEndpoint = awg.example:51820\nAllowedIPs = 0.0.0.0/0\n"
	owner := util.New()
	config := model.IssuedConfig{ID: util.New(), ConnectionID: util.New(), Name: "Phone", Kind: model.ConfigAmneziaConf, Config: conf, Status: model.StatusActive}
	app := New(Config{Store: exportSummaryStore{config: config, owner: owner}})
	view := IssuedConfigItem(config)
	if view.Config != conf || !strings.HasPrefix(view.ImportURL, "vpn://") {
		t.Fatal("original configuration or import representation missing")
	}
	ref := qrReference{Kind: qrKindConfig, ID: config.ID.String()}
	value, err := app.resolveQRCodeValue(ref, owner)
	if err != nil || value != conf {
		t.Fatalf("raw representation changed: %v", err)
	}
	if _, err := app.resolveQRCodeValue(ref, util.New()); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatalf("another user's config must not be exportable: %v", err)
	}
	response := httptest.NewRecorder()
	app.writeReferencedQRCode(response, ref, owner)
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/png" {
		t.Fatal("expected unchanged raw configuration QR")
	}
}
