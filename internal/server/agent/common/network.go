package common

import (
	"context"
	"encoding/json"
	"errors"
	pb "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/networkprobe"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
	"time"
)

var ErrNetworkInspection = errors.New("Не удалось проверить сеть VPN-сервера")

type expectedInstallationKey struct{}

// VerifyManagementExchange sends a read-only request with a new command ID over
// the authenticated stream belonging to the installation discovered on the VPS.
func VerifyManagementExchange(ctx context.Context, requester RuntimeRequester, node, installation util.UUID) error {
	if installation.IsZero() {
		return ErrNetworkInspection
	}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, expectedInstallationKey{}, installation), 10*time.Second)
	defer cancel()
	for {
		_, err := InspectNetwork(ctx, requester, node, false)
		if !errors.Is(err, ErrAgentNodeNotConnected) && !errors.Is(err, ErrAgentSessionReplaced) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func InspectNetwork(ctx context.Context, requester RuntimeRequester, node util.UUID, checkIPv6 bool) (networkprobe.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	id := util.New()
	deadline, _ := ctx.Deadline()
	kind := protocol.InspectAddresses
	if checkIPv6 {
		kind = protocol.InspectNetwork
	}
	response, err := requester.RequestRuntime(ctx, node, id, protocol.RuntimeDiagnostic, &pb.RuntimeCommand{Id: protocol.ToProtoUUID(id), Type: kind, IssuedMs: time.Now().UnixMilli(), ExpiresMs: deadline.UnixMilli()})
	if err != nil {
		return networkprobe.Result{}, err
	}
	result := response.GetRuntimeCommandResult()
	if response.GetType() != protocol.RuntimeDiagnosticResult || protocol.UUIDValue(result.GetCommandId()) != id || result.GetStatus() != "ok" {
		return networkprobe.Result{}, ErrNetworkInspection
	}
	var snapshot networkprobe.Result
	err = json.Unmarshal([]byte(result.GetMessage()), &snapshot)
	if err != nil || !json.Valid(snapshot.Inventory) {
		return networkprobe.Result{}, ErrNetworkInspection
	}
	return snapshot, err
}
