package protocol

import (
	"bytes"
	"fmt"
	digest "laz/internal/common/digest"

	commonproto "laz/generated/nodeproto/agentcommon"

	"laz/internal/common/util"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func ToProtoUUID(id util.UUID) *commonproto.UUID {
	if id.IsZero() {
		return nil
	}
	return &commonproto.UUID{Value: id.Bytes()}
}

// FromProtoUUID requires a present, nonzero, exactly 16-byte wire UUID.
func FromProtoUUID(id *commonproto.UUID) (util.UUID, error) {
	if id == nil {
		return util.UUID{}, fmt.Errorf("UUID is required")
	}
	return util.FromBytes(id.Value)
}

func OptionalFromProtoUUID(id *commonproto.UUID) (util.UUID, error) {
	if id == nil {
		return util.UUID{}, nil
	}
	return FromProtoUUID(id)
}

// UUIDValue is for messages that have already passed ValidateUUIDs.
func UUIDValue(id *commonproto.UUID) util.UUID {
	v, err := OptionalFromProtoUUID(id)
	if err != nil {
		panic(err)
	}
	return v
}

func CompareUUID(a, b util.UUID) int { return bytes.Compare(a[:], b[:]) }

// ValidateUUIDs rejects malformed UUIDs and SHA-256 hashes before dispatch.
func ValidateUUIDs(message proto.Message) error {
	if message == nil {
		return nil
	}
	return validateUUIDMessage(message.ProtoReflect())
}

func validateUUIDMessage(message protoreflect.Message) error {
	if !message.IsValid() {
		return nil
	}
	if message.Descriptor().FullName() == "laz.nodeproto.agentcommon.SHA256Hash" {
		field := message.Descriptor().Fields().ByName("value")
		value, err := digest.FromBytes(message.Get(field).Bytes())
		if err != nil {
			return err
		}
		if value.IsZero() {
			return fmt.Errorf("SHA-256 hash must not be zero")
		}
		return nil
	}
	if message.Descriptor().FullName() == "laz.nodeproto.agentcommon.UUID" {
		field := message.Descriptor().Fields().ByName("value")
		_, err := util.FromBytes(message.Get(field).Bytes())
		return err
	}
	if err := validateRequiredIDs(message); err != nil {
		return err
	}
	var err error
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.IsMap() || field.Message() == nil {
			return true
		}
		if field.IsList() {
			list := value.List()
			for i := 0; i < list.Len(); i++ {
				if err = validateUUIDMessage(list.Get(i).Message()); err != nil {
					break
				}
			}
		} else {
			err = validateUUIDMessage(value.Message())
		}
		if err != nil {
			err = fmt.Errorf("%s: %w", field.FullName(), err)
		}
		return err == nil
	})
	return err
}

func validateRequiredIDs(message protoreflect.Message) error {
	fields := message.Descriptor().Fields()
	require := func(names ...protoreflect.Name) error {
		for _, name := range names {
			field := fields.ByName(name)
			if field == nil || !message.Has(field) {
				return fmt.Errorf("%s.%s is required", message.Descriptor().FullName(), name)
			}
		}
		return nil
	}
	switch message.Descriptor().Name() {
	case "AgentHello":
		return require("node_id", "installation_id")
	case "Heartbeat", "OnlineReport", "UsageBatch", "VPNState", "AuthManifestRequest", "EditServerConfig":
		return require("node_id")
	case "AuthManifestResponse":
		if message.Get(fields.ByName("error")).String() == "" {
			return require("node_id")
		}
	case "UsageRecord", "AcknowledgedUsage", "CredentialChange":
		return require("connection_id")
	case "OnlineConnection":
		if message.Get(fields.ByName("native_auth_id")).String() == "" {
			return require("connection_id")
		}
	case "RuntimeCommand":
		return require("id")
	case "RuntimeCommandResult":
		return require("command_id")
	case "AuthRefresh", "AuthRefreshResult":
		return require("node_id", "user_id")
	case "ServerConfigApplyResult":
		return require("node_id", "correlation_id")
	case "AgentMessage", "ServerMessage":
		typ := message.Get(fields.ByName("type")).String()
		payloads := map[string]protoreflect.Name{
			"apply_agent_settings": "apply_agent_settings", "agent_settings_result": "agent_settings_result",
			"hello": "hello", "heartbeat": "heartbeat", "online": "online_report",
			"usage_batch": "usage_batch", "vpn_state": "vpn_state", "usage_ack": "usage_ack",
			"auth_refresh": "auth_refresh", "auth_refresh_result": "auth_refresh_result",
			"auth_manifest_request": "auth_manifest_request", "auth_manifest_response": "auth_manifest_response",
			"edit_server_config": "edit_server_config", "server_config_apply_result": "server_config_apply_result",
			"runtime_command": "runtime_command", "runtime_command_result": "runtime_command_result",
			RuntimeDiagnostic: "runtime_command", RuntimeDiagnosticResult: "runtime_command_result",
		}
		if payload, ok := payloads[typ]; ok {
			if err := require(payload); err != nil {
				return err
			}
			if typ != "hello" && typ != "heartbeat" && typ != "online" {
				return require("request_id")
			}
		}
	}
	return nil
}
