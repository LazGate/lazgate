package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/tokens"
	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

func (a *App) representation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		GroupID        util.UUID `json:"group_id"`
		Protocol       string    `json:"protocol"`
		ConnectionID   util.UUID `json:"connection_id"`
		Representation string    `json:"representation"`
		Profile        string    `json:"profile"`
	}
	if !httpx.DecodeStrict(w, r, &input) {
		return
	}
	var userID util.UUID
	if strings.HasPrefix(r.URL.Path, "/api/v1/session/") {
		ctx, ok := a.authenticateStrong(w, r, true)
		if !ok {
			return
		}
		userID = ctx.User.ID
	} else {
		hash, ok := a.authenticateLite(w, r)
		if !ok {
			return
		}
		portal, err := tokens.AuthenticatePortalHash(a.store, hash)
		if err != nil {
			httpx.Failure(w, err)
			return
		}
		userID = portal.UserID
	}
	exporter := subscriptions.NewExporter(a.store)
	var result subscriptions.Export
	var err error
	if !input.GroupID.IsZero() {
		if !input.ConnectionID.IsZero() {
			httpx.Error(w, 400, "select either a connection or a group")
			return
		}
		result, err = exporter.BuildGroup(userID, input.GroupID, input.Protocol, input.Representation, input.Profile)
	} else {
		result, err = exporter.Build(userID, input.ConnectionID, input.Representation, input.Profile)
	}
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, subscriptions.ExportErrorMessage(err))
		return
	}
	if result.Subscription {
		profile := strings.TrimSpace(input.Profile)
		if profile == "" && result.Routing {
			profile = "all"
		}

		var raw accesstoken.Token
		protocol := ""
		if input.GroupID.IsZero() {
			var grant model.ConnectionSubscriptionToken
			grant, err = a.store.ReusableConnectionSubscriptionToken(input.ConnectionID, time.Now())
			raw = grant.Token
		} else {
			raw, err = a.store.ConnectionGroupToken(input.GroupID)
			protocol = input.Protocol
		}
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		code, err := a.store.SubscriptionCode(raw)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		path, err := result.SubscriptionPath(code, protocol, profile)
		if err != nil {
			httpx.Error(w, 400, "invalid subscription parameters")
			return
		}
		result.SubscriptionURL = a.absoluteURL(r, path)
		if err = result.BindSubscriptionURL(result.SubscriptionURL); err != nil {
			httpx.Error(w, 500, "could not build subscription URLs")
			return
		}
		result.ImportURL = result.SubscriptionImportURL(result.SubscriptionURL)
	}
	if strings.HasSuffix(r.URL.Path, "/qr") {
		if !result.QR {
			httpx.Error(w, 400, "QR is unavailable for this representation")
			return
		}
		value := result.Body
		if result.SubscriptionURL != "" {
			value = result.SubscriptionURL
		}
		if result.ImportURL != "" {
			value = result.ImportURL
		}
		httpx.QRCodePNG(w, value)
		return
	}
	if !input.GroupID.IsZero() {
		result.Body = ""
	}
	httpx.JSON(w, http.StatusOK, result)
}

// Page responses contain catalog entries only. Secrets are requested separately.
func (a *App) pageSummary(summary model.UserSummary) (map[string]any, error) {
	payload := Summary(summary)
	groups, err := a.store.ConnectionGroups(summary.User.ID)
	if err != nil {
		return nil, err
	}
	payload["connection_groups"] = groups
	summary.Profiles, err = a.store.ListClientProfiles("")
	if err != nil {
		return nil, err
	}
	payload["profiles"] = ActiveProfiles(summary)
	catalog := map[util.UUID][]subscriptions.Representation{}
	reasons := map[util.UUID]string{}
	exporter := subscriptions.NewExporter(a.store)
	byNode := map[util.UUID][]subscriptions.Representation{}
	for _, item := range summary.Connections {
		if item.Connection.DesiredStatus != model.ConnectionStatusActive {
			continue
		}
		choices, loaded := byNode[item.Node.ID]
		if !loaded {
			choices, err = exporter.Catalog(item.Node.ID)
			if err != nil {
				var compatibility subscriptions.CompatibilityError
				if !errors.As(err, &compatibility) {
					return nil, err
				}
				reasons[item.Connection.ID] = subscriptions.ExportErrorMessage(err)
				continue
			}
			byNode[item.Node.ID] = choices
		}
		catalog[item.Connection.ID] = choices
	}
	payload["representations"] = catalog
	payload["representation_errors"] = reasons
	return payload, nil
}

func (a *App) representationDownload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	var userID util.UUID
	if strings.HasPrefix(r.URL.Path, "/api/v1/session/") {
		ctx, ok := a.authenticateStrong(w, r, false)
		if !ok {
			return
		}
		userID = ctx.User.ID
	} else {
		hash, ok := a.authenticateLiteCookie(w, r, false)
		if !ok {
			return
		}
		portal, err := tokens.AuthenticatePortalHash(a.store, hash)
		if err != nil {
			httpx.Failure(w, err)
			return
		}
		userID = portal.UserID
	}
	id, err := util.Parse(chi.URLParam(r, "connection"))
	if err != nil {
		httpx.Error(w, 400, "invalid connection id")
		return
	}
	result, err := subscriptions.NewExporter(a.store).Build(userID, id, chi.URLParam(r, "representation"), r.URL.Query().Get("profile"))
	if err != nil {
		httpx.Error(w, 400, subscriptions.ExportErrorMessage(err))
		return
	}
	if !result.Download {
		httpx.Error(w, 400, "download is unavailable")
		return
	}
	if result.Client == "karing" {
		grant, err := a.store.ReusableConnectionSubscriptionToken(id, time.Now())
		raw := grant.Token
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		profile := r.URL.Query().Get("profile")
		if profile == "" {
			profile = "all"
		}
		code, err := a.store.SubscriptionCode(raw)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		path, err := result.SubscriptionPath(code, "", profile)
		if err != nil {
			httpx.Error(w, 400, "invalid subscription parameters")
			return
		}
		subscription := a.absoluteURL(r, path)
		if err = result.BindSubscriptionURL(subscription); err != nil {
			httpx.Error(w, 500, "could not build subscription URLs")
			return
		}
	}
	extension := result.FileExtension()
	w.Header().Set("Content-Type", result.ContentType)
	w.Header().Set("Content-Disposition", `attachment; filename="vpn.`+extension+`"`)
	_, _ = w.Write([]byte(result.Body))
}
