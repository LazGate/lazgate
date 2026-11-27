package cascade

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestPrepareReservesDiscoveredAliasBeforeBackup(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var ids []util.UUID
	for _, name := range []string{"source", "exit", "alias", "unrelated"} {
		n, err := st.CreateNode(model.Node{Name: name, Type: model.NodeTypeNativeAmneziaWG})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = st.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: name}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	host, exitHost := util.New(), util.New()
	machine := "012345678901234567890123456789ab"
	if err := st.SaveCascadeHost(ctx, ids[2], host, machine); err != nil {
		t.Fatal(err)
	}
	var reservations [][]util.UUID
	svc := Service{Store: st}
	svc.ReserveNodes = func(_ context.Context, _ util.UUID, nodes []util.UUID) error {
		reservations = append(reservations, slices.Clone(nodes))
		if slices.Contains(nodes, ids[3]) {
			t.Fatal("unrelated server reserved")
		}
		if slices.Contains(nodes, ids[2]) {
			return operations.ErrOperationBusy
		}
		return nil
	}
	svc.Execute = func(_ context.Context, id util.UUID, script string) (string, error) {
		if !strings.Contains(script, "cat /etc/machine-id") {
			t.Fatal("mutation/backup before full reservation", script)
		}
		switch id {
		case ids[0]:
			return host.String() + "\n" + machine, nil
		case ids[1]:
			return exitHost.String() + "\n" + machine, nil
		default:
			t.Fatal("unrelated host contacted", id)
		}
		return "", nil
	}
	request := NewRequest(ids[0], ids[1], util.New(), domain.Policy{Default: domain.Tunnel}, "apply")
	if err := svc.Prepare(ctx, &request); !errors.Is(err, operations.ErrOperationBusy) {
		t.Fatal(err)
	}
	if len(reservations) != 2 || len(reservations[0]) != 2 || len(reservations[1]) != 3 {
		t.Fatal(reservations)
	}
}

func TestReservationRechecksHostMapping(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, _ := st.CreateNode(model.Node{Name: "a", Type: model.NodeTypeNativeHy2})
	alias, _ := st.CreateNode(model.Node{Name: "alias", Type: model.NodeTypeNativeMasque})
	host := util.New()
	machine := "012345678901234567890123456789ab"
	st.SaveCascadeHost(ctx, a.ID, host, machine)
	state, err := st.CascadeState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	svc := Service{Store: st, ReserveNodes: func(_ context.Context, _ util.UUID, ids []util.UUID) error {
		calls++
		if calls == 1 {
			return st.SaveCascadeHost(ctx, alias.ID, host, machine)
		}
		if !slices.Contains(ids, alias.ID) {
			t.Fatal("new alias not reserved")
		}
		return nil
	}}
	if _, err := svc.reserveParticipants(ctx, &operations.CascadeUpdate{OperationID: util.New(), NodeID: a.ID}, state); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}
