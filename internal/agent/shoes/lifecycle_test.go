package shoes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/proto"

	cp "laz/generated/nodeproto/agentcommon"
	pb "laz/generated/nodeproto/shoes"
	common "laz/internal/agent/common"
	"laz/internal/agent/common/localauth"
	"laz/internal/agent/shoes/native"
	store "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type manifest struct{ response *pb.AuthManifestResponse }

func (m manifest) AuthManifest(context.Context, protocol.Request) (*pb.AuthManifestResponse, error) {
	return m.response, nil
}

func TestOfflineChangeAndRevocation(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "state.db")
	db, err := store.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	id := util.New()
	password := func(value string) *pb.Credential {
		h, err := bcrypt.GenerateFromPassword([]byte(value), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		return &pb.Credential{PasswordHash: string(h)}
	}
	record := &pb.CredentialChange{ConnectionId: protocol.ToProtoUUID(id), Payload: password("old"), Op: cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT}
	m := manifest{&pb.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.New()), Full: true, Changes: []*pb.CredentialChange{record}}}
	var calls int
	apply := func(fail bool) error {
		m.response.ManifestStartedAt++
		sync := newCredentialSync(db, m, func(ctx context.Context, ids []util.UUID) error {
			calls++
			if len(ids) != 1 || ids[0] != id {
				t.Fatal("incorrect kick set")
			}
			if _, err := localauth.Verify(ctx, db, id.String(), "old"); err == nil {
				t.Fatal("old credential accepted before kick")
			}
			if fail {
				return errors.New("offline")
			}
			return nil
		})
		_, err := sync.Sync(ctx, true)
		return err
	}
	if err = apply(false); err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
	db.Close()
	db, err = store.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = localauth.Verify(ctx, db, id.String(), "old"); err != nil {
		t.Fatal(err)
	}
	record.Payload = password("new")
	if err = apply(false); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	if _, err = localauth.Verify(ctx, db, id.String(), "new"); err != nil {
		t.Fatal(err)
	}
	m.response.Changes = nil
	if err = apply(true); err == nil || calls != 2 {
		t.Fatal(err, calls)
	}
	if _, err = localauth.Verify(ctx, db, id.String(), "new"); err == nil {
		t.Fatal("revoked credential accepted")
	}
	db.Close()
	db, err = store.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = apply(false); err != nil || calls != 3 {
		t.Fatal(err, calls)
	}
	if err = apply(false); err != nil || calls != 3 {
		t.Fatal(err, calls)
	}
}
func TestCounterEpochAndCorruption(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "sh-stats")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "stats.sock")
	file := filepath.Join(dir, "state.db")
	db, err := store.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	uid, first, second := util.New(), util.New(), util.New()
	var step atomic.Int32
	mock := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stats" {
			t.Error("unexpected request")
		}
		n := step.Add(1)
		if n == 2 {
			fmt.Fprint(w, `{"instance_id":`)
			return
		}
		epoch := first
		if n >= 5 {
			epoch = second
		}
		rx, online := 150, 0
		if n == 1 {
			rx, online = 100, 2
		}
		fmt.Fprintf(w, `{"instance_id":%q,"certificate_expires_at":1800000000,"users":[{"id":%q,"tx":0,"rx":%d,"connections":%d}]}`, epoch, uid, rx, online)
	})
	err = common.RunLocalUnixHTTP(t.Context(), path, mock, func(ctx context.Context) error {
		client := native.New(path)
		defer client.Close()
		src := &telemetrySource{client: client}
		collector := common.NewTelemetryCollector(src, common.UUIDAuthLookup{})
		for n := 1; n <= 5; n++ {
			snap := collector.Collect(ctx)
			if n == 2 {
				if snap.TrafficError == nil || snap.Online != nil || !src.certificate.Load().CollectionFailed {
					return errors.New("corrupt snapshot accepted")
				}
				continue
			}
			if snap.OnlineError != nil || snap.TrafficError != nil || snap.Online == nil || src.certificate.Load().GetExpiresAtUnix() != 1800000000 {
				return errors.New("missing valid snapshot")
			}
			if n == 1 && (len(snap.Online.Connections) != 1 || snap.Online.Connections[0].Count != 2) || n > 1 && len(snap.Online.Connections) != 0 {
				return errors.New("invalid online report")
			}
			if err := db.ObserveTraffic(ctx, snap.Traffic); err != nil {
				return err
			}
			if n == 3 {
				db.Close()
				db, err = store.Open(file)
				if err != nil {
					return err
				}
			}
		}
		reports, err := db.ListTelemetryReports(ctx, time.Now().UnixMilli(), 10)
		if err != nil {
			return err
		}
		var total int64
		for _, r := range reports {
			var b cp.UsageBatch
			if err = proto.Unmarshal(r.Payload, &b); err != nil {
				return err
			}
			for _, u := range b.Records {
				total += u.RxBytes
			}
		}
		if total != 300 || len(reports) != 3 {
			return fmt.Errorf("reports %d bytes %d", len(reports), total)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
