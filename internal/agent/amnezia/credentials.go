package amnezia

import (
	"context"
	"fmt"
	"laz/internal/agent/amnezia/native"
	"net"
	"sort"
	"strings"

	amneziaproto "laz/generated/nodeproto/amnezia"
	agentcommon "laz/internal/agent/common"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/util"

	"laz/internal/common/protocol"
)

type ManifestClient interface {
	AuthManifest(context.Context, protocol.Request) (*amneziaproto.AuthManifestResponse, error)
}

type DesiredPeers interface {
	PrunePeers(context.Context, map[string]bool) error
}

func newCredentialSync(st agentcommon.AuthStore, reconciler *Reconciler, client ManifestClient, desired ...DesiredPeers) agentcommon.CredentialSync[*amneziaproto.CredentialChange] {
	var snapshot DesiredPeers
	if len(desired) > 0 {
		snapshot = desired[0]
	}
	return agentcommon.CredentialSync[*amneziaproto.CredentialChange]{Store: st, Source: agentcommon.ManifestSource[*amneziaproto.CredentialChange, *amneziaproto.AuthManifestResponse]{Fetch: client.AuthManifest}, Runtime: amneziaRuntime{reconciler, snapshot}}
}

type amneziaRuntime struct {
	reconciler *Reconciler
	desired    DesiredPeers
}

func (r amneziaRuntime) ApplyCredential(ctx context.Context, c *amneziaproto.CredentialChange) (agentstore.AuthUser, error) {
	id, err := protocol.FromProtoUUID(c.GetConnectionId())
	if err != nil {
		return agentstore.AuthUser{}, err
	}
	if err := r.reconciler.UpsertPeer(ctx, c.GetPayload()); err != nil {
		return agentstore.AuthUser{}, err
	}
	return agentstore.AuthUser{ConnectionID: id, NativeAuthID: c.GetPayload().GetPublicKey(), NativeMeta: []byte(`{}`)}, nil
}
func (r amneziaRuntime) RemoveCredential(ctx context.Context, u agentstore.AuthUser) error {
	return r.reconciler.RemovePeer(ctx, u.NativeAuthID)
}
func (r amneziaRuntime) ReconcileCredentials(ctx context.Context, keep map[util.UUID]string) error {
	keys := make(map[string]bool, len(keep))
	for _, u := range keep {
		keys[u] = true
	}
	if r.desired != nil {
		if err := r.desired.PrunePeers(ctx, keys); err != nil {
			return err
		}
	}
	return r.reconciler.PruneRuntimePeers(ctx, keys)
}

func (f *localVPN) SetPeer(ctx context.Context, publicKey string, opts native.PeerOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	plan, err := f.PreparePeer(publicKey, opts)
	if err != nil {
		return err
	}
	if err := f.PersistPeer(publicKey, opts, false); err != nil {
		return err
	}
	if err := f.Client.SetPeer(ctx, plan); err != nil {
		return err
	}
	return f.SaveBootConfiguration(ctx)
}
func (f *localVPN) RemovePeer(ctx context.Context, publicKey string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.TrimSpace(publicKey) == "" {
		return fmt.Errorf("public key is required")
	}
	if err := f.PersistPeer(publicKey, native.PeerOptions{}, true); err != nil {
		return err
	}
	if err := f.Client.RemovePeer(ctx, publicKey); err != nil {
		return err
	}
	return f.SaveBootConfiguration(ctx)
}
func (f *localVPN) PrunePeers(ctx context.Context, keep map[string]bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Client.PrunePeers(ctx, keep)
}

func (r *Reconciler) UpsertPeer(ctx context.Context, credential *amneziaproto.Credential) error {
	if r == nil || r.tools == nil {
		return fmt.Errorf("AmneziaWG tools are not configured")
	}
	publicKey := strings.TrimSpace(credential.GetPublicKey())
	if publicKey == "" {
		return fmt.Errorf("peer public key is required")
	}
	allowed := SentinelAllowedIP
	if isActive(credential.GetDesiredStatus()) {
		if err := validateAssignedIPv4(credential.GetAssignedIpv4()); err != nil {
			return err
		}
		allowed = strings.TrimSpace(credential.GetAssignedIpv4()) + "/32"
		if err := validateAllowedIPv4List(allowed); err != nil {
			return err
		}
	}
	allowedIPs := []string{allowed}
	if isActive(credential.GetDesiredStatus()) && credential.GetAssignedIpv6() != "" {
		ip := net.ParseIP(credential.GetAssignedIpv6())
		if ip == nil || ip.To4() != nil || !ip.IsPrivate() {
			return fmt.Errorf("assigned IPv6 must be a private IPv6 address")
		}
		allowedIPs = append(allowedIPs, ip.String()+"/128")
	}
	if err := r.tools.SetPeer(ctx, publicKey, native.PeerOptions{AllowedIPs: allowedIPs, PresharedKey: strings.TrimSpace(credential.GetPresharedKey()), PersistentKeepalive: int(credential.GetPersistentKeepalive())}); err != nil {
		return fmt.Errorf("set peer: %s", sanitize(err))
	}
	return nil
}

func (r *Reconciler) RemovePeer(ctx context.Context, publicKey string) error {
	if r == nil || r.tools == nil {
		return fmt.Errorf("AmneziaWG tools are not configured")
	}
	publicKey = strings.TrimSpace(publicKey)
	if publicKey == "" {
		return fmt.Errorf("peer public key is required")
	}
	if err := r.tools.RemovePeer(ctx, publicKey); err != nil {
		return fmt.Errorf("remove peer: %s", sanitize(err))
	}
	return nil
}

func (r *Reconciler) PruneRuntimePeers(ctx context.Context, desired map[string]bool) error {
	if r == nil || r.tools == nil {
		return fmt.Errorf("AmneziaWG tools are not configured")
	}
	dump, err := r.tools.ShowDump(ctx)
	if err != nil {
		return err
	}
	for _, publicKey := range sortedKeys(mapRuntimePeers(dump)) {
		if !desired[publicKey] {
			if err := r.tools.RemovePeer(ctx, publicKey); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateAssignedIPv4(value string) error {
	ip := net.ParseIP(strings.TrimSpace(value))
	if ip == nil || ip.To4() == nil {
		return fmt.Errorf("value must be an IPv4 address")
	}
	return nil
}

func validateAllowedIPv4List(value string) error {
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("allowed IP entry must not be empty")
		}
		ip, _, err := net.ParseCIDR(part)
		if err != nil {
			return fmt.Errorf("allowed IP must be IPv4 CIDR")
		}
		if ip.To4() == nil {
			return fmt.Errorf("allowed IP must be IPv4 CIDR")
		}
	}
	return nil
}

func isActive(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "active")
}

func mapRuntimePeers(dump native.InterfaceState) map[string]native.PeerState {
	out := make(map[string]native.PeerState, len(dump.Peers))
	for _, p := range dump.Peers {
		out[p.PublicKey] = p
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
