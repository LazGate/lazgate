package model

import (
	"time"

	digest "laz/internal/common/digest"
	"laz/internal/common/util"
)

type NodeType string

const (
	NodeTypeNativeShoes     NodeType = "native_shoes"
	NodeTypeNativeHy2       NodeType = "native_hysteria"
	NodeTypeNativeMasque    NodeType = "native_masque"
	NodeTypeNativeAmneziaWG NodeType = "native_amneziawg"
)

type Node struct {
	ID        util.UUID
	Name      string
	Type      NodeType
	Region    string
	Status    Status
	CreatedAt time.Time
	UpdatedAt time.Time
}

type NodePublicAddress struct {
	EndpointHost string
	IPv4         string
	IPv6         string
}

type NodeInstance struct {
	ID          util.UUID
	NodeID      util.UUID
	Host        string
	SSHPort     int
	SSHUser     string
	SSHKey      string
	Status      Status
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ActivatedAt time.Time
	RetiredAt   time.Time
}

type AgentInstallation struct {
	ID                           util.UUID
	NodeInstanceID               util.UUID
	AgentType                    string
	Status                       Status
	CertificateFingerprintSHA256 digest.SHA256
	CertificateSerial            string
	CertificateNotBefore         time.Time
	CertificateNotAfter          time.Time
	CreatedAt                    time.Time
	UpdatedAt                    time.Time
}
