package ddns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/util"
	"strings"
	"testing"
	"time"
)

type interruptibleRecords struct {
	recordsMemory
	failAt, calls int
	beforeWrite   bool
}

func (r *interruptibleRecords) change(f func()) error {
	r.calls++
	if r.calls == r.failAt && r.beforeWrite {
		return errors.New("request not sent")
	}
	f()
	if r.calls == r.failAt {
		return errors.New("unknown result")
	}
	return nil
}
func (r *interruptibleRecords) CreateRecord(_ context.Context, _ Entry, _ string, v Record) error {
	return r.change(func() { r.rows = append(r.rows, v) })
}
func (r *interruptibleRecords) UpdateRecord(_ context.Context, _ Entry, _ string, b, a Record) error {
	return r.change(func() {
		for i, v := range r.rows {
			if v == b {
				r.rows[i] = a
				return
			}
		}
	})
}
func (r *interruptibleRecords) DeleteRecord(_ context.Context, _ Entry, _ string, b Record) error {
	return r.change(func() {
		for i, v := range r.rows {
			if v == b {
				r.rows = append(r.rows[:i], r.rows[i+1:]...)
				return
			}
		}
	})
}
func planFixture() (*Service, *hostMemory, *interruptibleRecords, *Installation) {
	e := Entry{ID: util.New(), Provider: Dynv6, Domain: "owned.example", Token: "fixture-credential"}
	st := &hostMemory{memoryStore: &memoryStore{entries: map[util.UUID]Entry{e.ID: e}}}
	s := New(st)
	r := &interruptibleRecords{}
	s.providers[Dynv6] = r
	in := &Installation{EntryID: e.ID, Subdomain: "vpn", IPMode: "dual", IPv4: "8.8.8.8", IPv6: "2001:4860::1"}
	return s, st, r, in
}
func confirm(t *testing.T, s *Service, in *Installation) Plan {
	t.Helper()
	p, err := s.Preview(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	in.PlanID = p.ID
	in.AdoptExisting = true
	return p
}
func TestPlanRecoveryEveryMutation(t *testing.T) {
	for _, before := range []bool{false, true} {
		for fail := 1; fail <= 3; fail++ {
			t.Run(time.Duration(fail).String()+map[bool]string{true: "before", false: "after"}[before], func(t *testing.T) {
				ctx := context.Background()
				s, st, r, in := planFixture()
				node := util.New()
				r.rows = []Record{{"A", "1.1.1.1"}, {"A", "9.9.9.9"}, {"TXT", "unrelated-private-data"}, {"MX", "mail.example"}}
				p := confirm(t, s, in)
				if len(p.Actions) != 3 {
					t.Fatal(p.Actions)
				}
				raw, _ := json.Marshal(p)
				if strings.Contains(string(raw), "fixture-credential") || strings.Contains(string(raw), "unrelated-private-data") {
					t.Fatal("secret in plan")
				}
				r.failAt, r.beforeWrite = fail, before
				if err := s.Publish(ctx, node, in); err == nil {
					t.Fatal("failure not injected")
				}
				// Reconstruct service and plans from JSON as after a process restart.
				for id, p := range st.plans {
					raw, _ := json.Marshal(p)
					var restored Plan
					json.Unmarshal(raw, &restored)
					st.plans[id] = restored
				}
				resumed := New(st)
				resumed.providers[Dynv6] = r
				if err := resumed.Publish(ctx, node, in); err != nil {
					t.Fatal(err)
				}
				actual, _, err := addressRecords(r.rows)
				if err != nil || !sameRecords(actual, desiredRecords(in)) {
					t.Fatal(r.rows, err)
				}
				if len(r.rows) != 4 {
					t.Fatal("unrelated data changed", r.rows)
				}
				writes := r.calls
				if err := resumed.Publish(ctx, node, in); err != nil || r.calls != writes {
					t.Fatal("replay wrote", err)
				}
			})
		}
	}
}
func TestPlanInvalidationAndOwnership(t *testing.T) {
	for _, mode := range []string{"external", "addresses", "entry", "expired", "node", "forged"} {
		t.Run(mode, func(t *testing.T) {
			s, st, r, in := planFixture()
			r.rows = []Record{{"A", "1.1.1.1"}}
			p := confirm(t, s, in)
			node := util.New()
			switch mode {
			case "external":
				r.rows = []Record{{"A", "9.9.9.9"}}
			case "addresses":
				in.IPv4 = "9.9.9.9"
			case "entry":
				in.EntryID = util.New()
			case "expired":
				p.ObservedAt = time.Now().Add(-181 * time.Second)
				st.plans[p.ID] = p
			case "node":
				st.host = &Host{Name: p.Name, EntryID: in.EntryID, NodeID: util.New(), IPv4: in.IPv4, IPv6: in.IPv6, Ready: true}
			case "forged":
				in.PlanID = util.New()
			}
			if err := s.Publish(context.Background(), node, in); err == nil || r.calls != 0 {
				t.Fatal("invalid plan applied", err)
			}
		})
	}
}
func TestPlanCompatibleRecordsAndConflict(t *testing.T) {
	for _, kind := range []string{"TXT", "MX", "CAA", "CNAME", "NS", "DNAME"} {
		t.Run(kind, func(t *testing.T) {
			s, _, r, in := planFixture()
			r.rows = []Record{{kind, "external"}, {"A", in.IPv4}, {"AAAA", "2001:4860:0:0:0:0:0:1"}}
			p, err := s.Preview(context.Background(), in)
			if kind == "CNAME" || kind == "NS" || kind == "DNAME" {
				if err == nil {
					t.Fatal("conflict permitted")
				}
				return
			}
			if err != nil || len(p.Actions) != 0 {
				t.Fatal(p, err)
			}
			in.PlanID = p.ID
			in.AdoptExisting = true
			node := util.New()
			if err = s.Publish(context.Background(), node, in); err != nil || r.calls != 0 {
				t.Fatal(err)
			}
			if err = s.Remove(context.Background(), node, in); err != nil || len(r.rows) != 1 || r.rows[0].Type != kind {
				t.Fatal(r.rows, err)
			}
		})
	}
}
func TestPlanCancellationDoesNotUndoExternalData(t *testing.T) {
	s, st, r, in := planFixture()
	node := util.New()
	ctx := context.Background()
	confirm(t, s, in)
	if err := s.Cancel(ctx, node, in); err != nil || st.host != nil || r.calls != 0 {
		t.Fatal(err)
	}
	r.failAt = 1
	if err := s.Publish(ctx, node, in); err == nil {
		t.Fatal("expected interruption")
	}
	if err := s.Cancel(ctx, node, in); err != nil {
		t.Fatal(err)
	}
	if len(r.rows) != 1 {
		t.Fatal("cancellation removed partial data")
	}
	if err := s.Publish(ctx, node, in); err != nil {
		t.Fatal(err)
	}
}
func TestPlanAdmissionPreservesLongInstallation(t *testing.T) {
	s, st, r, in := planFixture()
	r.rows = []Record{{"A", "1.1.1.1"}}
	p := confirm(t, s, in)
	if err := s.AcceptPreview(context.Background(), in, ""); err != nil {
		t.Fatal(err)
	}
	p = st.plans[p.ID]
	p.ObservedAt = time.Now().Add(-time.Hour)
	st.plans[p.ID] = p
	if err := s.Publish(context.Background(), util.New(), in); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentServicesCannotAssignSameName(t *testing.T) {
	s, st, r, in := planFixture()
	other := New(st)
	other.providers[Dynv6] = r
	results := make(chan error, 2)
	for _, service := range []*Service{s, other} {
		go func(s *Service) { copy := *in; results <- s.Publish(context.Background(), util.New(), &copy) }(service)
	}
	a, b := <-results, <-results
	if (a == nil) == (b == nil) {
		t.Fatal(a, b)
	}
	if len(r.rows) != 2 {
		t.Fatal("duplicate writes", r.rows)
	}
}
func TestCancelledBeforeWriteCanResumeWithSamePlan(t *testing.T) {
	s, st, r, in := planFixture()
	node := util.New()
	ctx := context.Background()
	p := confirm(t, s, in)
	p.Accepted, p.Started = true, true
	p.NodeID = node
	st.plans[p.ID] = p
	st.host = &Host{Name: p.Name, EntryID: in.EntryID, NodeID: node, IPv4: in.IPv4, IPv6: in.IPv6}
	if err := s.Cancel(ctx, node, in); err != nil || st.host != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, node, in); err != nil || len(r.rows) != 2 {
		t.Fatal(err, r.rows)
	}
}

type failingPlanStore struct {
	*hostMemory
	failAt, calls int
}

func (s *failingPlanStore) SaveDDNSPlan(ctx context.Context, p Plan) error {
	s.calls++
	if s.calls == s.failAt {
		return errors.New("plan storage unavailable")
	}
	return s.hostMemory.SaveDDNSPlan(ctx, p)
}
func TestPlanRecoveryAfterPersistenceFailure(t *testing.T) {
	for failure := 1; failure <= 6; failure++ {
		t.Run(time.Duration(failure).String(), func(t *testing.T) {
			_, memory, r, in := planFixture()
			st := &failingPlanStore{hostMemory: memory}
			s := New(st)
			s.providers[Dynv6] = r
			node := util.New()
			ctx := context.Background()
			confirm(t, s, in)
			st.failAt = st.calls + failure
			if err := s.Publish(ctx, node, in); err == nil {
				t.Fatal("expected persistence failure")
			}
			resumed := New(st)
			resumed.providers[Dynv6] = r
			if err := resumed.Publish(ctx, node, in); err != nil {
				t.Fatal(err)
			}
			if r.calls != 2 || len(r.rows) != 2 {
				t.Fatal("duplicate provider mutation", r.calls, r.rows)
			}
		})
	}
}

func (s *memoryStore) NodeDDNSPlan(_ context.Context, node util.UUID) (*Plan, error) {
	for _, p := range s.plans {
		if p.Started && !p.Done && p.NodeID == node {
			return &p, nil
		}
	}
	return nil, nil
}
func TestRecoveryPlanAfterExternalChange(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(map[bool]string{true: "partial", false: "before-first-write"}[partial], func(t *testing.T) {
			op := util.New()
			ctx := WithOperation(context.Background(), op)
			s, st, r, in := planFixture()
			node := util.New()
			original := confirm(t, s, in)
			if partial {
				r.failAt = 1
				if err := s.Publish(ctx, node, in); err == nil {
					t.Fatal("expected interruption")
				}
			}
			r.rows = append(r.rows, Record{"A", "1.1.1.1"})
			if err := s.Publish(ctx, node, in); !errors.Is(err, ErrPlanChanged) {
				t.Fatal(err)
			}
			writes := r.calls
			preview, err := s.RecoveryPreview(ctx, node, op)
			if err != nil {
				t.Fatal(err)
			}
			if preview.ReplacesID != original.ID || r.calls != writes {
				t.Fatal("preview mutated DNS", preview)
			}
			if err = s.ConfirmRecovery(ctx, util.New(), op, preview.ID); err == nil {
				t.Fatal("foreign node authorized")
			}
			if err = s.ConfirmRecovery(ctx, node, op, preview.ID); err != nil || r.calls != writes {
				t.Fatal(err)
			}
			if err = s.ConfirmRecovery(ctx, node, op, preview.ID); err == nil {
				t.Fatal("replayed confirmation")
			}
			if err = s.Publish(ctx, node, in); err != nil {
				t.Fatal(err)
			}
			if !sameRecords(r.rows, desiredRecords(in)) {
				t.Fatal(r.rows)
			}
			restored := st.plans[original.ID]
			if len(restored.Revisions) != 1 || !restored.Done {
				t.Fatal("lost history", restored)
			}
		})
	}
}
func TestRecoveryRequiresFreshSnapshotAndExplicitApproval(t *testing.T) {
	op := util.New()
	ctx := WithOperation(context.Background(), op)
	s, _, r, in := planFixture()
	node := util.New()
	r.rows = []Record{{"A", "1.1.1.1"}}
	if err := s.Publish(ctx, node, in); !errors.Is(err, ErrOccupied) {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, node, in); !errors.Is(err, ErrPlanChanged) || r.calls != 0 {
		t.Fatal("implicit recovery", err)
	}
	p, err := s.RecoveryPreview(ctx, node, op)
	if err != nil {
		t.Fatal(err)
	}
	r.rows = []Record{{"A", "9.9.9.9"}}
	if err = s.ConfirmRecovery(ctx, node, op, p.ID); !errors.Is(err, ErrPlanChanged) {
		t.Fatal("stale recovery", err)
	}
	p, err = s.RecoveryPreview(ctx, node, op)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfirmRecovery(ctx, node, op, p.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.Publish(ctx, node, in); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewRefreshPreservesConsentAcrossAgeAndRecordOrder(t *testing.T) {
	for _, admission := range []bool{false, true} {
		t.Run(fmt.Sprint(admission), func(t *testing.T) {
			s, st, r, in := planFixture()
			r.rows = []Record{{"A", "1.1.1.1"}, {"AAAA", "2001:4860::2"}}
			p := confirm(t, s, in)
			p.Target = "fixture-server"
			p.ObservedAt = time.Now().Add(-24 * time.Hour)
			if err := st.SaveDDNSPlan(context.Background(), p); err != nil {
				t.Fatal(err)
			}
			r.rows = []Record{r.rows[1], r.rows[0]}
			check := s.CheckPreview
			if admission {
				check = s.AcceptPreview
			}
			if err := check(context.Background(), in, p.Target); err != nil {
				t.Fatal(err)
			}
			updated, err := st.GetDDNSPlan(context.Background(), p.ID)
			if err != nil || !updated.ObservedAt.After(p.ObservedAt) || updated.Accepted != admission {
				t.Fatalf("refresh failed: %+v %v", updated, err)
			}
			// A later provider change must not inherit the earlier confirmation.
			r.rows = []Record{{"A", "9.9.9.9"}}
			if err := check(context.Background(), in, p.Target); !errors.Is(err, ErrPlanChanged) {
				t.Fatalf("changed records accepted: %v", err)
			}
			after, _ := st.GetDDNSPlan(context.Background(), p.ID)
			if !after.ObservedAt.Equal(updated.ObservedAt) {
				t.Fatal("failed observation refreshed freshness")
			}
		})
	}
}

func TestPreviewRefreshRejectsChangedIdentityAndStartedPlans(t *testing.T) {
	for _, change := range []string{"target", "desired", "provider", "started", "confirmation"} {
		t.Run(change, func(t *testing.T) {
			s, st, _, in := planFixture()
			p := confirm(t, s, in)
			target := ""
			switch change {
			case "target":
				target = "another-server"
			case "desired":
				in.IPv4 = "9.9.9.9"
			case "provider":
				p.Provider = Provider("different")
			case "started":
				p.Started = true
			case "confirmation":
				in.AdoptExisting = false
			}
			st.SaveDDNSPlan(context.Background(), p)
			if err := s.AcceptPreview(context.Background(), in, target); err == nil {
				t.Fatal("changed or unconfirmed plan accepted")
			}
		})
	}
}

func TestInstallationPreviewRejectsReservedNameBeforeAndAfterConfirmation(t *testing.T) {
	s, st, _, in := planFixture()
	ctx := context.Background()
	p := confirm(t, s, in)
	st.host = &Host{Name: p.Name, EntryID: in.EntryID, NodeID: util.New()}
	if _, err := s.InstallationPreview(ctx, in); !errors.Is(err, ErrInstallationNameReserved) {
		t.Fatalf("preview of reserved name: %v", err)
	}
	if err := s.CheckPreview(ctx, in, p.Target); !errors.Is(err, ErrInstallationNameReserved) {
		t.Fatalf("check after confirmation: %v", err)
	}
}

func TestAcceptedEditStaysWithNode(t *testing.T) {
	ctx := t.Context()
	s, st, r, in := planFixture()
	confirm(t, s, in)
	owner, other := util.New(), util.New()
	if err := s.AcceptEditPreview(ctx, in, owner); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptEditPreview(ctx, in, owner); err != nil {
		t.Fatal("owner cannot repeat preview", err)
	}
	if err := s.AcceptEditPreview(ctx, in, other); !errors.Is(err, ErrOccupied) {
		t.Fatal("accepted for another node", err)
	}
	if err := s.Publish(ctx, other, in); !errors.Is(err, ErrOccupied) {
		t.Fatal("published for another node", err)
	}
	if st.host != nil || r.calls != 0 {
		t.Fatal("foreign edit reserved or changed the name")
	}
	if err := s.Publish(ctx, owner, in); err != nil {
		t.Fatal(err)
	}
	if st.host == nil || st.host.NodeID != owner || r.calls != 2 {
		t.Fatal("wrong owner or record count")
	}
}
