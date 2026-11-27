package web

import (
	"errors"
	"laz/internal/server/common/storageerrors"
	"net/http"
	"strings"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"

	httpx "laz/internal/server/common/web"
)

const (
	qrKindConfig = "config"
	qrKindHPLink = "hp_link"
)

type qrReference struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

func (a *App) writeReferencedQRCode(w http.ResponseWriter, ref qrReference, userID util.UUID) {
	value, err := a.resolveQRCodeValue(ref, userID)
	if err != nil {
		if errors.Is(err, storageerrors.ErrNotFound) {
			httpx.Error(w, http.StatusNotFound, "qr reference not found")
			return
		}
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.QRCodePNG(w, value)
}

func (a *App) resolveQRCodeValue(ref qrReference, userID util.UUID) (string, error) {
	kind := strings.TrimSpace(ref.Kind)
	if kind == "" || ref.ID == "" {
		return "", errors.New("qr kind and id are required")
	}
	switch kind {
	case qrKindConfig:
		id, err := util.Parse(ref.ID)
		if err != nil {
			return "", errors.New("invalid config id")
		}
		summary, err := a.store.Summary(userID)
		if err != nil {
			return "", err
		}
		for _, cfg := range summary.Configs {
			if cfg.ID != id || cfg.Status != model.StatusActive || cfg.Kind == model.ConfigHy2URI {
				continue
			}
			if strings.TrimSpace(cfg.Config) == "" {
				return "", errors.New("qr config is empty")
			}
			return cfg.Config, nil
		}
		return "", storageerrors.ErrNotFound
	case qrKindHPLink:
		id, err := accesstoken.Parse(ref.ID)
		if err != nil {
			return "", errors.New("invalid hp link id")
		}
		shortLink, err := a.store.GetShortLink(id)
		if err != nil {
			return "", err
		}
		if shortLink.Status != model.StatusActive || strings.TrimSpace(shortLink.EncryptedURL) == "" {
			return "", storageerrors.ErrNotFound
		}
		token, err := a.store.GetConnectionSubscriptionToken(shortLink.SubscriptionTokenID)
		if err != nil {
			return "", err
		}
		if token.Status == model.StatusActive {
			connection, err := a.store.GetConnection(token.ConnectionID)
			if err == nil && connection.UserID == userID {
				return shortLink.EncryptedURL, nil
			}
		}
		return "", storageerrors.ErrNotFound
	default:
		return "", errors.New("unsupported qr kind")
	}
}
