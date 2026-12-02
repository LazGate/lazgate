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

// Reconcile changes only a saved binding owned by this node.
func (s *Service) Reconcile(ctx context.Context, node util.UUID, want, previous *Installation) error {
	return s.change(ctx, node, want, previous, false)
}
func (s *Service) Remove(ctx context.Context, node util.UUID, in *Installation) error {
	return s.change(ctx, node, in, nil, true)
}
