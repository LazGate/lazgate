package ddns

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"strings"
)

type EditableHostStore interface {
	HostStore
	GetDDNSHost(context.Context, string) (*Host, error)
	UpdateDDNSHost(context.Context, Host) error
	DeleteDDNSHost(context.Context, Host) error
}

// Current returns only a binding owned by this VPN server, never foreign DNS data.
func (s *Service) Current(ctx context.Context, node util.UUID, endpoint string) (*Installation, error) {
	hs, ok := s.store.(EditableHostStore)
	if !ok {
		return nil, errors.New("DDNS: хранилище адресов недоступно")
	}
	h, err := hs.GetDDNSHost(ctx, endpoint)
	if err != nil || h == nil {
		return nil, err
	}
	if h.NodeID != node {
		return nil, nil
	}
	e, err := s.store.GetDDNS(ctx, h.EntryID)
	if err != nil {
		return nil, err
	}
	suffix := "." + e.Zone()
	if !strings.HasSuffix(h.Name, suffix) {
		return nil, ErrOccupied
	}
	mode := "dual"
	if h.IPv6 == "" {
		mode = "v4"
	} else if h.IPv4 == "" {
		mode = "v6"
	}
	return &Installation{EntryID: h.EntryID, Subdomain: strings.TrimSuffix(h.Name, suffix), IPMode: mode, IPv4: h.IPv4, IPv6: h.IPv6}, nil
}
func desiredRecords(in *Installation) []Record {
	if in == nil {
		return nil
	}
	var r []Record
	if in.IPv4 != "" {
		r = append(r, Record{"A", in.IPv4})
	}
	if in.IPv6 != "" {
		r = append(r, Record{"AAAA", in.IPv6})
	}
	return r
}
func recordIn(r Record, list []Record) bool {
	for _, v := range list {
		if v.Type == r.Type && equalIP(v.Value, r.Value) {
			return true
		}
	}
	return false
}

// Reconcile supports replay after any provider call. Only the operation's previous
// and desired addresses may be present; unrelated records are never overwritten.
func (s *Service) Reconcile(ctx context.Context, node util.UUID, want, previous *Installation) error {
	if want == nil {
		return nil
	}
	name, err := s.InstallationName(ctx, want)
	if err != nil {
		return err
	}
	if want.IPv4 == "auto" || want.IPv6 == "auto" {
		return errors.New("DDNS: публичные адреса ещё не определены")
	}
	hs, ok := s.store.(EditableHostStore)
	if !ok {
		return errors.New("DDNS: хранилище адресов недоступно")
	}
	h, err := hs.GetDDNSHost(ctx, name)
	if err != nil {
		return err
	}
	if h == nil {
		return s.Publish(ctx, node, want)
	}
	if h.NodeID != node || h.EntryID != want.EntryID {
		return ErrOccupied
	}
	if !h.Ready {
		return s.Publish(ctx, node, want)
	}
	allowed := desiredRecords(want)
	if previous != nil {
		oldName, e := s.InstallationName(ctx, previous)
		if e != nil {
			return e
		}
		if oldName == name && previous.EntryID == want.EntryID {
			allowed = append(allowed, desiredRecords(previous)...)
		}
	}
	// Ownership must match this operation, including a resumed partial update.
	if h.IPv4 != "" && !recordIn(Record{"A", h.IPv4}, allowed) || h.IPv6 != "" && !recordIn(Record{"AAAA", h.IPv6}, allowed) {
		return ErrOccupied
	}
	e, err := s.store.GetDDNS(ctx, want.EntryID)
	if err != nil {
		return err
	}
	provider, ok := s.providers[e.Provider].(RecordEditor)
	if !ok {
		return errors.New("DDNS: провайдер не поддерживает изменение записей")
	}
	actual, err := provider.Records(ctx, e, want.Subdomain)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range actual {
		key := r.Type + ":" + r.Value
		if !recordIn(r, allowed) || seen[key] {
			return ErrOccupied
		}
		seen[key] = true
	}
	desired := desiredRecords(want)
	for _, r := range actual {
		if !recordIn(r, desired) {
			if err = provider.DeleteRecord(ctx, e, want.Subdomain, r); err != nil {
				return err
			}
		}
	}
	for _, r := range desired {
		if !recordIn(r, actual) {
			if err = provider.CreateRecord(ctx, e, want.Subdomain, r); err != nil {
				return err
			}
		}
	}
	actual, err = provider.Records(ctx, e, want.Subdomain)
	if err != nil {
		return err
	}
	if len(actual) != len(desired) {
		return ErrOccupied
	}
	for _, r := range actual {
		if !recordIn(r, desired) {
			return ErrOccupied
		}
	}
	return hs.UpdateDDNSHost(ctx, Host{Name: name, NodeID: node, EntryID: want.EntryID, IPv4: want.IPv4, IPv6: want.IPv6, Ready: true})
}

// Remove deletes only our own exact records. Missing records are safe on replay.
func (s *Service) Remove(ctx context.Context, node util.UUID, in *Installation) error {
	if in == nil {
		return nil
	}
	name, err := s.InstallationName(ctx, in)
	if err != nil {
		return err
	}
	hs, ok := s.store.(EditableHostStore)
	if !ok {
		return errors.New("DDNS: хранилище адресов недоступно")
	}
	h, err := hs.GetDDNSHost(ctx, name)
	if err != nil || h == nil {
		return err
	}
	if h.NodeID != node || h.EntryID != in.EntryID || h.IPv4 != in.IPv4 || h.IPv6 != in.IPv6 {
		return ErrOccupied
	}
	// A reservation that never passed the empty-name check does not own remote records.
	if !h.Ready {
		return hs.DeleteDDNSHost(ctx, *h)
	}
	e, err := s.store.GetDDNS(ctx, in.EntryID)
	if err != nil {
		return err
	}
	provider, ok := s.providers[e.Provider].(RecordEditor)
	if !ok {
		return errors.New("DDNS: провайдер не поддерживает изменение записей")
	}
	records, err := provider.Records(ctx, e, in.Subdomain)
	if err != nil {
		return err
	}
	for _, r := range records {
		if !recordIn(r, desiredRecords(in)) {
			return ErrOccupied
		}
	}
	for _, r := range records {
		if err = provider.DeleteRecord(ctx, e, in.Subdomain, r); err != nil {
			return err
		}
	}
	return hs.DeleteDDNSHost(ctx, *h)
}
