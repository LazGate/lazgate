package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"laz/internal/server/common/storageerrors"
	"net/http"
	"strings"
	"time"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/server/common/model"
)

func (a *App) getOrCreateShortLink(r *http.Request, token model.ConnectionSubscriptionToken, profile string) (model.ShortLink, error) {
	if a.subscriptions == nil {
		return model.ShortLink{}, storageerrors.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	return a.subscriptions.GetOrCreateHPShortLink(
		ctx,
		token,
		profile,
		func(id accesstoken.Token) string { return a.absoluteURL(r, "/c/"+id.String()) },
		accesstoken.New,
		HPLinkEncryptor,
	)
}

func encryptHPLink(ctx context.Context, rawURL string) (string, error) {
	body, err := json.Marshal(map[string]string{"url": rawURL})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://crypto.happ.su/api-v2.php", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("crypto link failed: HTTP %d", resp.StatusCode)
	}
	text := strings.TrimSpace(string(raw))
	var decoded map[string]any
	if json.Unmarshal(raw, &decoded) == nil {
		for _, key := range []string{"encrypted_link", "url", "link", "result", "encrypted"} {
			if value, ok := decoded[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value), nil
			}
		}
	}
	if strings.HasPrefix(text, "happ://") {
		return text, nil
	}
	return "", fmt.Errorf("crypto link response has unknown format")
}

var HPLinkEncryptor = encryptHPLink
