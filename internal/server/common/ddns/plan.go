package ddns

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"laz/internal/common/util"
)

// All Service instances share this lock: installers construct short-lived services.
// LazGate supports one control-plane process, not active-active writers.
var mutations sync.Mutex
var ErrPlanChanged = errors.New("DDNS: состояние или параметры плана изменились; обновите план и подтвердите его")

type Action struct {
	Before []Record `json:"before"`
	After  []Record `json:"after"`
}

type Capabilities struct {
	MutationUnit     string `json:"mutation_unit"`
	InPlaceUpdate    bool   `json:"in_place_update"`
	ConditionalWrite bool   `json:"conditional_write"`
}

// Plan never contains credentials or contents of unrelated records.
type PlanRevision struct {
	ObservedAt time.Time `json:"observed_at"`
	Initial    []Record  `json:"initial"`
	Actions    []Action  `json:"actions"`
	Next       int       `json:"next"`
	Pending    bool      `json:"pending"`
}
type Plan struct {
	OperationID       util.UUID      `json:"operation_id,omitempty"`
	RecoveryRevision  int            `json:"recovery_revision,omitempty"`
	ReplacesID        util.UUID      `json:"replaces_id,omitempty"`
	Revisions         []PlanRevision `json:"revisions,omitempty"`
	NeedsConfirmation bool           `json:"needs_confirmation,omitempty"`
	Capabilities      Capabilities   `json:"capabilities"`
	Target            string         `json:"target,omitempty"`
	ID                util.UUID      `json:"id"`
	NodeID            util.UUID      `json:"node_id"`
	EntryID           util.UUID      `json:"entry_id"`
	Provider          Provider       `json:"provider"`
	Zone              string         `json:"zone"`
	Name              string         `json:"name"`
	Subdomain         string         `json:"subdomain"`
	ObservedAt        time.Time      `json:"observed_at"`
	Initial           []Record       `json:"initial"`
	Desired           []Record       `json:"desired"`
	PreservedTypes    []string       `json:"preserved_types"`
	Actions           []Action       `json:"actions"`
	Next              int            `json:"next"`
	Pending           bool           `json:"pending"`
	Accepted          bool           `json:"accepted"`
	Started           bool           `json:"started"`
	Done              bool           `json:"done"`
	Remove            bool           `json:"remove"`
}
type PlanStore interface {
	SaveDDNSPlan(context.Context, Plan) error
	GetDDNSPlan(context.Context, util.UUID) (Plan, error)
	ActiveDDNSPlan(context.Context, string, util.UUID) (*Plan, error)
}
type RecordUpdater interface {
	UpdateRecord(context.Context, Entry, string, Record, Record) error
}
type RRSetUpdater interface {
	ReplaceRRSet(context.Context, Entry, string, []Record, []Record) error
}

func addressRecords(records []Record) ([]Record, []string, error) {
	addresses := []Record{}
	preserved := []string{}
	seen := map[string]bool{}
	for _, r := range records {
		switch r.Type {
		case "A", "AAAA":
			if recordIn(r, addresses) {
				return nil, nil, errors.New("DDNS: одинаковые адреса представлены несколькими записями; устраните дубликаты у провайдера и обновите план")
			}
			addresses = append(addresses, r)
		case "CNAME", "DNAME", "NS":
			return nil, nil, fmt.Errorf("DDNS: имя содержит %s; устраните конфликт и обновите план", r.Type)
		default:
			if !seen[r.Type] {
				preserved = append(preserved, r.Type)
				seen[r.Type] = true
			}
		}
	}
	return addresses, preserved, nil
}
func familyRecords(records []Record, kind string) []Record {
	out := []Record{}
	for _, r := range records {
		if r.Type == kind {
			out = append(out, r)
		}
	}
	return out
}
func buildActions(provider Registrar, before, after []Record) []Action {
	actions := []Action{}
	if _, ok := provider.(RRSetUpdater); ok {
		for _, kind := range []string{"A", "AAAA"} {
			a, b := familyRecords(before, kind), familyRecords(after, kind)
			if !sameRecords(a, b) {
				actions = append(actions, Action{a, b})
			}
		}
		return actions
	}
	for _, kind := range []string{"A", "AAAA"} {
		a, b := familyRecords(before, kind), familyRecords(after, kind)
		missing := []Record{}
		obsolete := []Record{}
		for _, r := range b {
			if !recordIn(r, a) {
				missing = append(missing, r)
			}
		}
		for _, r := range a {
			if !recordIn(r, b) {
				obsolete = append(obsolete, r)
			}
		}
		if _, ok := provider.(RecordUpdater); ok && len(obsolete) > 0 && len(missing) > 0 {
			actions = append(actions, Action{obsolete[:1], missing[:1]})
			obsolete = obsolete[1:]
			missing = missing[1:]
		}
		// Add before deleting when an adapter cannot update in place.
		for _, r := range missing {
			actions = append(actions, Action{nil, []Record{r}})
		}
		for _, r := range obsolete {
			actions = append(actions, Action{[]Record{r}, nil})
		}
	}
	return actions
}
func stateAfter(state []Record, action Action) []Record {
	out := append([]Record{}, state...)
	for _, r := range action.Before {
		for i, v := range out {
			if sameRecords([]Record{r}, []Record{v}) {
				out = append(out[:i], out[i+1:]...)
				break
			}
		}
	}
	return append(out, action.After...)
}

var ErrInstallationNameReserved = errors.New("DDNS: имя уже зарезервировано в LazGate")

// InstallationPreview checks local ownership before offering a new installation plan.
func (s *Service) InstallationPreview(ctx context.Context, in *Installation) (Plan, error) {
	return s.previewForOwner(ctx, in, util.UUID{})
}

func (s *Service) previewForOwner(ctx context.Context, in *Installation, owner util.UUID) (Plan, error) {
	name, err := s.InstallationName(ctx, in)
	if err != nil {
		return Plan{}, err
	}
	if hs, ok := s.store.(EditableHostStore); ok {
		host, err := hs.GetDDNSHost(ctx, name)
		if err != nil {
			return Plan{}, err
		}
		if host != nil && (owner.IsZero() || host.NodeID != owner || host.EntryID != in.EntryID || !host.Ready) {
			return Plan{}, fmt.Errorf("%w: %s", ErrInstallationNameReserved, name)
		}
	}
	return s.Preview(ctx, in)
}

func (s *Service) Preview(ctx context.Context, in *Installation) (Plan, error) {
	name, err := s.InstallationName(ctx, in)
	if err != nil {
		return Plan{}, err
	}
	if in == nil {
		return Plan{}, ErrNotFound
	}
	if in.IPv4 == "auto" || in.IPv6 == "auto" {
		return Plan{}, errors.New("DDNS: сначала определите публичные адреса сервера или укажите их вручную")
	}
	e, err := s.store.GetDDNS(ctx, in.EntryID)
	if err != nil {
		return Plan{}, err
	}
	rp, ok := s.providers[e.Provider].(RecordProvider)
	if !ok {
		return Plan{}, ErrNotFound
	}
	rows, err := rp.Records(ctx, e, in.Subdomain)
	if err != nil {
		return Plan{}, err
	}
	before, kept, err := addressRecords(rows)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{ID: util.New(), EntryID: in.EntryID, Provider: e.Provider, Zone: e.Zone(), Name: name, Subdomain: in.Subdomain, ObservedAt: time.Now(), Initial: before, Desired: desiredRecords(in), PreservedTypes: kept}
	p.Capabilities.MutationUnit = "record"
	if _, ok := s.providers[e.Provider].(RRSetUpdater); ok {
		p.Capabilities.MutationUnit = "rrset"
		p.Capabilities.InPlaceUpdate = true
	}
	if _, ok := s.providers[e.Provider].(RecordUpdater); ok {
		p.Capabilities.InPlaceUpdate = true
	}
	p.Actions = buildActions(s.providers[e.Provider], before, p.Desired)
	ps, ok := s.store.(PlanStore)
	if !ok {
		return Plan{}, errors.New("DDNS: хранилище планов недоступно")
	}
	return p, ps.SaveDDNSPlan(ctx, p)
}
func (s *Service) applyPlan(ctx context.Context, p *Plan, e Entry) error {
	ps := s.store.(PlanStore)
	rp := s.providers[e.Provider].(RecordProvider)
	wrote := false
	state := p.Initial
	for i := 0; i < p.Next; i++ {
		state = stateAfter(state, p.Actions[i])
	}
	for {
		rows, err := rp.Records(ctx, e, p.Subdomain)
		if err != nil {
			return err
		}
		actual, _, err := addressRecords(rows)
		if err != nil {
			return err
		}
		if observe, ok := ctx.Value(planObserverKey{}).(func(PlanObservation)); ok {
			observe(PlanObservation{PlanID: p.ID, EntryID: e.ID, EntryName: e.Name, Name: p.Name, Desired: p.Desired, Observed: actual})
		}
		if p.Pending && p.Next < len(p.Actions) && sameRecords(actual, stateAfter(state, p.Actions[p.Next])) {
			state = stateAfter(state, p.Actions[p.Next])
			p.Next++
			p.Pending = false
			if err = ps.SaveDDNSPlan(ctx, *p); err != nil {
				return err
			}
		}
		if !sameRecords(actual, state) {
			return ErrPlanChanged
		}
		if wrote && p.Pending {
			return errors.New("DDNS: API ещё не подтвердил изменение; повторите чтение для продолжения")
		}
		if p.Next == len(p.Actions) {
			if !sameRecords(actual, p.Desired) {
				return ErrPlanChanged
			}
			return nil
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		a := p.Actions[p.Next]
		p.Pending = true
		if err = ps.SaveDDNSPlan(ctx, *p); err != nil {
			return err
		}
		if sets, ok := s.providers[e.Provider].(RRSetUpdater); ok {
			err = sets.ReplaceRRSet(ctx, e, p.Subdomain, a.Before, a.After)
		} else if len(a.Before) > 0 && len(a.After) > 0 {
			err = s.providers[e.Provider].(RecordUpdater).UpdateRecord(ctx, e, p.Subdomain, a.Before[0], a.After[0])
		} else if len(a.After) > 0 {
			err = rp.CreateRecord(ctx, e, p.Subdomain, a.After[0])
		} else if editor, ok := rp.(RecordEditor); ok {
			err = editor.DeleteRecord(ctx, e, p.Subdomain, a.Before[0])
		} else {
			err = errors.New("DDNS: провайдер не поддерживает удаление записей")
		}
		wrote = true
		// Even an acknowledged write is verified on the next read. An unknown
		// outcome remains pending across restart, never blindly retried.
		if err != nil {
			return err
		}
	}
}

func (s *Service) change(ctx context.Context, node util.UUID, in, previous *Installation, remove bool) error {
	if in == nil {
		return nil
	}
	if node.IsZero() {
		return errors.New("DDNS: не указан сервер для DNS-записей")
	}
	name, err := s.InstallationName(ctx, in)
	if err != nil {
		return err
	}
	if in.IPv4 == "auto" || in.IPv6 == "auto" {
		return errors.New("DDNS: публичные адреса ещё не определены")
	}
	mutations.Lock()
	defer mutations.Unlock()
	hs, ok := s.store.(EditableHostStore)
	if !ok {
		return errors.New("DDNS: хранилище адресов недоступно")
	}
	ps, ok := s.store.(PlanStore)
	if !ok {
		return errors.New("DDNS: хранилище планов недоступно")
	}
	h, err := hs.GetDDNSHost(ctx, name)
	if err != nil {
		return err
	}
	if h != nil && (h.NodeID != node || h.EntryID != in.EntryID) {
		return ErrOccupied
	}
	if remove && h == nil {
		p, err := ps.ActiveDDNSPlan(ctx, name, node)
		if err != nil {
			return err
		}
		if p != nil {
			if p.Next != len(p.Actions) || p.Pending {
				return ErrPlanChanged
			}
			p.Done = true
			return ps.SaveDDNSPlan(ctx, *p)
		}
		return nil
	}
	e, err := s.store.GetDDNS(ctx, in.EntryID)
	if err != nil {
		return err
	}
	wanted := desiredRecords(in)
	if remove {
		wanted = nil
	}
	p, err := ps.ActiveDDNSPlan(ctx, name, node)
	if err != nil {
		return err
	}
	if p != nil && !p.OperationID.IsZero() && !operationID(ctx).IsZero() && p.OperationID != operationID(ctx) {
		return errors.New("DDNS: имя занято другой незавершённой операцией")
	}
	if p != nil && (p.Remove != remove || !sameRecords(p.Desired, wanted) || p.EntryID != in.EntryID) {
		return errors.New("DDNS: сначала продолжите незавершённый план этого имени")
	}
	if p == nil && h != nil && h.Ready && !in.PlanID.IsZero() {
		prior, e2 := ps.GetDDNSPlan(ctx, in.PlanID)
		if e2 == nil && prior.Done && prior.NodeID == node && h.IPv4 == in.IPv4 && h.IPv6 == in.IPv6 {
			copy := *in
			copy.PlanID = util.UUID{}
			in = &copy
		}
	}
	if p == nil {
		if remove && !h.Ready {
			return hs.DeleteDDNSHost(ctx, *h)
		}
		if !in.PlanID.IsZero() && !remove && in.AdoptExisting {
			v, e2 := ps.GetDDNSPlan(ctx, in.PlanID)
			if e2 != nil {
				return e2
			}
			p = &v
			if !p.NodeID.IsZero() && p.NodeID != node {
				return ErrOccupied
			}
			if (p.Started && !(p.Done && p.Next == 0 && !p.Pending && p.NodeID == node)) || (!p.Accepted && time.Since(p.ObservedAt) > 180*time.Second) || p.Name != name || p.EntryID != in.EntryID || !sameRecords(p.Desired, wanted) || !in.AdoptExisting {
				return ErrPlanChanged
			}
		} else {
			v, e2 := s.Preview(ctx, in)
			if e2 != nil {
				return e2
			}
			p = &v
			if h == nil || !h.Ready {
				// Existing remote addresses always require a server-issued preview.
				if len(p.Initial) > 0 {
					p.OperationID = operationID(ctx)
					p.NodeID = node
					p.Started = true
					p.NeedsConfirmation = true
					if err = ps.SaveDDNSPlan(ctx, *p); err != nil {
						return err
					}
					return ErrOccupied
				}
			} else {
				owned := []Record{}
				if h.IPv4 != "" {
					owned = append(owned, Record{"A", h.IPv4})
				}
				if h.IPv6 != "" {
					owned = append(owned, Record{"AAAA", h.IPv6})
				}
				if previous != nil {
					oldName, e2 := s.InstallationName(ctx, previous)
					if e2 != nil {
						return e2
					}
					if (oldName == name && !sameRecords(owned, desiredRecords(previous)) && !sameRecords(owned, wanted)) || (oldName != name && !sameRecords(owned, wanted)) {
						return ErrOccupied
					}
				}
				if remove && !sameRecords(owned, desiredRecords(in)) {
					return ErrOccupied
				}
				for _, r := range p.Initial {
					if !recordIn(r, owned) {
						if !remove {
							p.OperationID = operationID(ctx)
							p.NodeID = node
							p.Started = true
							p.NeedsConfirmation = true
							if err = ps.SaveDDNSPlan(ctx, *p); err != nil {
								return err
							}
						}
						return ErrPlanChanged
					}
				}
			}
			p.Desired = wanted
			p.Actions = buildActions(s.providers[e.Provider], p.Initial, wanted)
		}
		p.OperationID = operationID(ctx)
		p.NodeID = node
		p.Done = false
		p.Started = true
		p.Remove = remove
		if err = ps.SaveDDNSPlan(ctx, *p); err != nil {
			return err
		}
		// Re-read before reserving ownership; preview never reserves a name.
		rows, e2 := s.providers[e.Provider].(RecordProvider).Records(ctx, e, in.Subdomain)
		if e2 != nil {
			return e2
		}
		actual, _, e2 := addressRecords(rows)
		if e2 != nil {
			return e2
		}
		if !sameRecords(actual, p.Initial) {
			return ErrPlanChanged
		}
	}
	if p.NeedsConfirmation {
		return ErrPlanChanged
	}
	if p.Provider != e.Provider || p.Zone != e.Zone() {
		return ErrPlanChanged
	}
	if h == nil {
		v, e2 := hs.ReserveDDNSHost(ctx, Host{Name: name, EntryID: in.EntryID, NodeID: node, IPv4: in.IPv4, IPv6: in.IPv6})
		if e2 != nil {
			return e2
		}
		h = &v
	}
	// Ready is write authorization, not API/DNS/certificate success.
	if !h.Ready {
		if err = hs.ReadyDDNSHost(ctx, *h); err != nil {
			return err
		}
	}
	if err = s.applyPlan(ctx, p, e); err != nil {
		return err
	}
	if remove {
		err = hs.DeleteDDNSHost(ctx, *h)
	} else {
		err = hs.UpdateDDNSHost(ctx, Host{Name: name, EntryID: in.EntryID, NodeID: node, IPv4: in.IPv4, IPv6: in.IPv6, Ready: true})
	}
	if err != nil {
		return err
	}
	p.Done = true
	return ps.SaveDDNSPlan(ctx, *p)
}

// AcceptPreview pins a confirmed preview at installation admission. The general
// installation check binds the complete request to the principal for 180 seconds.
func (s *Service) AcceptPreview(ctx context.Context, in *Installation, target string) error {
	return s.acceptPreview(ctx, in, target, util.UUID{})
}

// AcceptEditPreview permits reuse of a ready binding only for its current node.
// The owner comes from the authenticated settings route, never the DNS form.
func (s *Service) AcceptEditPreview(ctx context.Context, in *Installation, node util.UUID) error {
	if node.IsZero() {
		return ErrOccupied
	}
	if _, ok := s.store.(EditableHostStore); !ok {
		return ErrOccupied
	}
	return s.acceptPreview(ctx, in, "", node)
}

func (s *Service) acceptPreview(ctx context.Context, in *Installation, target string, owner util.UUID) error {
	if in == nil || in.PlanID.IsZero() {
		return nil
	}
	mutations.Lock()
	defer mutations.Unlock()
	ps, ok := s.store.(PlanStore)
	if !ok {
		return ErrPlanChanged
	}
	p, err := s.refreshPreview(ctx, in, target, owner)
	if err != nil {
		return err
	}
	p.Accepted = true
	p.NodeID = owner
	return ps.SaveDDNSPlan(ctx, p)
}

// Cancel leaves remote data untouched. Before the first write it also releases
// the reservation. After a partial write the durable plan remains resumable.
func (s *Service) Cancel(ctx context.Context, node util.UUID, in *Installation) error {
	if in == nil {
		return nil
	}
	name, err := s.InstallationName(ctx, in)
	if err != nil {
		return err
	}
	mutations.Lock()
	defer mutations.Unlock()
	ps, ok := s.store.(PlanStore)
	if !ok {
		return nil
	}
	p, err := ps.ActiveDDNSPlan(ctx, name, node)
	if err != nil {
		return err
	}
	if p != nil && (p.Pending || p.Next > 0) {
		return nil
	}
	if p != nil {
		p.Done = true
		if err = ps.SaveDDNSPlan(ctx, *p); err != nil {
			return err
		}
	}
	hs, ok := s.store.(EditableHostStore)
	if !ok {
		return nil
	}
	h, err := hs.GetDDNSHost(ctx, name)
	if err != nil || h == nil {
		return err
	}
	if h.NodeID != node {
		return ErrOccupied
	}
	if p != nil || !h.Ready {
		return hs.DeleteDDNSHost(ctx, *h)
	}
	return nil
}

// CheckPreview is read-only at the provider. It does not reserve the name or
// grant permission from client-supplied ExpectedRecords.
func (s *Service) CheckPreview(ctx context.Context, in *Installation, target string) error {
	if in == nil {
		return nil
	}
	mutations.Lock()
	defer mutations.Unlock()
	_, err := s.refreshPreview(ctx, in, target, util.UUID{})
	return err
}

// refreshPreview re-observes the provider without replacing the user's consent.
// Callers hold mutations so a started plan cannot be overwritten by a refresh.
func (s *Service) refreshPreview(ctx context.Context, in *Installation, target string, owner util.UUID) (Plan, error) {
	ps, ok := s.store.(PlanStore)
	if !ok {
		return Plan{}, errors.New("DDNS: хранилище планов недоступно")
	}
	var old Plan
	if !in.PlanID.IsZero() {
		var err error
		old, err = ps.GetDDNSPlan(ctx, in.PlanID)
		if err != nil {
			return Plan{}, err
		}
		if !old.NodeID.IsZero() && old.NodeID != owner {
			return Plan{}, ErrOccupied
		}
		if old.Started || old.Done || old.Pending || old.Next != 0 {
			return Plan{}, fmt.Errorf("%w: план уже начат или завершён", ErrPlanChanged)
		}
		if !in.AdoptExisting {
			return Plan{}, errors.New("DDNS: подтвердите план принятия существующего имени")
		}
		if old.Target != target {
			return Plan{}, fmt.Errorf("%w: изменился целевой сервер", ErrPlanChanged)
		}
	}
	current, err := s.previewForOwner(ctx, in, owner)
	if err != nil {
		return Plan{}, err
	}
	if in.PlanID.IsZero() {
		if len(current.Initial) > 0 {
			return Plan{}, errors.New("DDNS: просмотрите и подтвердите план принятия существующего имени")
		}
		return current, nil
	}
	if old.Name != current.Name || old.Subdomain != current.Subdomain || old.EntryID != current.EntryID || old.Provider != current.Provider || old.Zone != current.Zone {
		return Plan{}, fmt.Errorf("%w: изменились имя, зона или провайдер", ErrPlanChanged)
	}
	if !sameRecords(old.Desired, current.Desired) {
		return Plan{}, fmt.Errorf("%w: изменились желаемые адреса", ErrPlanChanged)
	}
	if !sameRecords(old.Initial, current.Initial) {
		return Plan{}, fmt.Errorf("%w: изменились адресные записи у провайдера", ErrPlanChanged)
	}
	if old.Capabilities != current.Capabilities {
		return Plan{}, fmt.Errorf("%w: изменился способ изменения записей у провайдера", ErrPlanChanged)
	}
	// Keep the original action ordering: provider record ordering is irrelevant
	// when the initial/desired sets and mutation capabilities are unchanged.
	old.ObservedAt = current.ObservedAt
	old.PreservedTypes = current.PreservedTypes
	return old, ps.SaveDDNSPlan(ctx, old)
}
