package web

import (
	"crypto/sha256"
	"encoding/json"
	"laz/internal/server/agent/amnezia"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/masque"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/shoes"
	"net/http"
	"sync"
	"time"

	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	httpx "laz/internal/server/common/web"
)

const installationCheckTTL = 180 * time.Second

type installationAdmission struct {
	Fingerprint [32]byte
	Principal   util.UUID
	Expires     time.Time
	Report      preflight.Report
}

// Restart invalidates unaccepted checks. Accepted operations use their durable
// queue state and never consult this short-lived admission cache again.
type installationAdmissions struct {
	mu      sync.Mutex
	entries map[util.UUID]installationAdmission
}

func installationFingerprint(protocol string, input any) [32]byte {
	raw, _ := json.Marshal(input)
	return sha256.Sum256(append([]byte(protocol+"\x00"), raw...))
}
func installationReview(input any) (*operations.Configuration, error) {
	switch v := input.(type) {
	case hysteria.Hysteria2Request:
		return operations.InstallationConfiguration("hysteria2.install", v.NodeName, v.EffectiveInstallationRequest())
	case shoes.InstallRequest:
		return operations.InstallationConfiguration("shoes.install", v.NodeName, v)
	case masque.InstallRequest:
		return operations.InstallationConfiguration("masque.install", v.NodeName, v)
	case amnezia.AWGRequest:
		return operations.InstallationConfiguration("amneziawg.install", v.NodeName, v)
	default:
		return nil, nil
	}
}
func (a *App) saveInstallationCheck(w http.ResponseWriter, r *http.Request, report preflight.Report, input any) {
	response := struct {
		preflight.Report
		Configuration *operations.Configuration `json:"configuration,omitempty"`
		CheckID       util.UUID                 `json:"check_id,omitempty"`
		ExpiresAt     time.Time                 `json:"expires_at,omitempty"`
	}{Report: report}
	if report.OK {
		review, err := installationReview(input)
		if err != nil {
			httpx.PrivateError(w, 500, "Invalid installation configuration", err)
			return
		}
		if source, ok := a.store.(operations.ConfigurationStore); ok && review != nil {
			if err = review.ResolveReferences(r.Context(), source); err != nil {
				httpx.StoreError(w, err)
				return
			}
		}
		response.Configuration = review
		now := time.Now()
		principal, _ := adminauth.PrincipalFromContext(r.Context())
		cache := &a.installAdmissions
		cache.mu.Lock()
		if cache.entries == nil {
			cache.entries = make(map[util.UUID]installationAdmission)
		}
		for id, entry := range cache.entries {
			if !now.Before(entry.Expires) {
				delete(cache.entries, id)
			}
		}
		// Bounded server storage; eviction requires a fresh check, never bypasses it.
		if len(cache.entries) >= 1024 {
			for id := range cache.entries {
				delete(cache.entries, id)
				break
			}
		}
		response.CheckID, response.ExpiresAt = util.New(), now.Add(installationCheckTTL)
		cache.entries[response.CheckID] = installationAdmission{installationFingerprint(r.URL.Path, input), principal.IdentityID, response.ExpiresAt, report}
		cache.mu.Unlock()
	}
	httpx.JSON(w, http.StatusOK, response)
}
func (a *App) acceptInstallationCheck(w http.ResponseWriter, r *http.Request, input any) bool {
	var id util.UUID
	if err := id.UnmarshalText([]byte(r.Header.Get("X-Lazgate-Installation-Check"))); err != nil {
		httpx.Error(w, http.StatusConflict, "Run installation checks again (valid for 180 seconds)")
		return false
	}
	principal, _ := adminauth.PrincipalFromContext(r.Context())
	cache := &a.installAdmissions
	cache.mu.Lock()
	defer cache.mu.Unlock()
	entry, ok := cache.entries[id]
	if !ok || !time.Now().Before(entry.Expires) || entry.Principal != principal.IdentityID || entry.Fingerprint != installationFingerprint(r.URL.Path, input) {
		httpx.Error(w, http.StatusConflict, "Run installation checks again (valid for 180 seconds)")
		return false
	}
	var dnsInput struct {
		DDNS *ddns.Installation `json:"ddns"`
		Host string             `json:"ssh_host"`
	}
	raw, _ := json.Marshal(input)
	if err := json.Unmarshal(raw, &dnsInput); err != nil {
		httpx.Error(w, 400, "Invalid installation input")
		return false
	}
	if dnsInput.DDNS != nil && !dnsInput.DDNS.PlanID.IsZero() {
		if err := a.networkDNS().AcceptPreview(r.Context(), dnsInput.DDNS, dnsInput.Host); err != nil {
			ddnsError(w, err)
			return false
		}
	}
	delete(cache.entries, id)
	if entry.Report.Snapshot != nil {
		*r = *r.WithContext(provisioning.WithServerSnapshot(r.Context(), *entry.Report.Snapshot))
	}
	if entry.Report.PackagePlan != nil {
		*r = *r.WithContext(provisioning.WithAcceptedPackagePlan(r.Context(), *entry.Report.PackagePlan))
	}
	return true
}
