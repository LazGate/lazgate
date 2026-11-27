package ddns

import (
	"context"
	"errors"
	"testing"

	"laz/internal/common/util"
)

type memoryStore struct {
	Store
	entries map[util.UUID]Entry
	fail    bool
}

func (s *memoryStore) ListDDNS(context.Context) ([]Entry, util.UUID, error) {
	out := []Entry{}
	for _, e := range s.entries {
		out = append(out, e)
	}
	return out, util.UUID{}, nil
}
func (s *memoryStore) GetDDNS(_ context.Context, id util.UUID) (Entry, error) {
	e, ok := s.entries[id]
	if !ok {
		return e, ErrNotFound
	}
	return e, nil
}
func (s *memoryStore) SaveDDNS(_ context.Context, e Entry, _ bool) error {
	if s.fail {
		return errors.New("storage failure")
	}
	s.entries[e.ID] = e
	return nil
}

type registrarFunc func(context.Context, Entry, bool) (ZoneRef, error)

func (f registrarFunc) Connect(ctx context.Context, e Entry, create bool) (ZoneRef, error) {
	return f(ctx, e, create)
}

func TestServiceTokenReplacementAndRecovery(t *testing.T) {
	ctx := context.Background()
	st := &memoryStore{entries: map[util.UUID]Entry{}}
	s := New(st)
	calls := 0
	refuse := false
	s.providers[Dynv6] = registrarFunc(func(_ context.Context, e Entry, create bool) (ZoneRef, error) {
		calls++
		if refuse {
			return "", errors.New("provider unavailable")
		}
		if e.Token == "" {
			t.Fatal("lost token")
		}
		return "42", nil
	})
	in := Input{Name: "first", Provider: Dynv6, Domain: "v6.rocks", Subdomain: "mine", Token: "old-token"}
	st.fail = true
	if _, err := s.Save(ctx, util.UUID{}, in); err == nil {
		t.Fatal("ignored persistence error")
	}
	st.fail = false
	e, err := s.Save(ctx, util.UUID{}, in)
	if err != nil || e.Token != "" || e.CheckedMS <= 0 {
		t.Fatal(e, err)
	}
	in.Token = ""
	in.Name = "renamed"
	updated, err := s.Save(ctx, e.ID, in)
	if err != nil || updated.Name != "renamed" || st.entries[e.ID].Token != "old-token" {
		t.Fatal(updated, err)
	}
	in.Token = "replacement"
	refuse = true
	if _, err = s.Save(ctx, e.ID, in); err == nil || st.entries[e.ID].Token != "old-token" {
		t.Fatal("changed token after failed check")
	}
	refuse = false
	if _, err = s.Save(ctx, e.ID, in); err != nil || st.entries[e.ID].Token != "replacement" {
		t.Fatal(err)
	}
	before := calls
	in.Subdomain = "another"
	if _, err = s.Save(ctx, e.ID, in); err == nil || calls != before {
		t.Fatal("changed existing zone")
	}
	in.Subdomain = "mine"
	if _, err = s.Save(ctx, util.UUID{}, in); !errors.Is(err, ErrDuplicate) || calls != before {
		t.Fatal("duplicate reached provider", err)
	}
	if _, err = s.Check(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
}
