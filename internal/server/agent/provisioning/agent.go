package provisioning

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"laz/internal/common/agentlayout"
	"laz/internal/common/diagnostics"
	"math/big"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	digest "laz/internal/common/digest"
	"laz/internal/common/util"
)

func ValidateAgentServerTrustMaterial(agentServerCertPEM string) error {
	const requiredMessage = "agent gRPC server CA material is required for provisioning"
	certPEM := strings.TrimSpace(agentServerCertPEM)
	if certPEM == "" {
		return errors.New(requiredMessage)
	}

	block, rest := pem.Decode([]byte(certPEM))
	if block == nil || block.Type != "CERTIFICATE" || len(strings.TrimSpace(string(rest))) != 0 {
		return errors.New("agent gRPC server CA material must contain exactly one PEM certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse agent gRPC server CA certificate: %w", err)
	}
	now := time.Now()
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return errors.New("agent gRPC server CA certificate is not currently valid")
	}
	if cert.IsCA {
		return errors.New("agent gRPC server CA certificate must be a non-CA TLS server certificate")
	}
	if cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return errors.New("agent gRPC server CA certificate must permit digital signatures")
	}
	if !ContainsServerAuthEKU(cert.ExtKeyUsage) {
		return errors.New("agent gRPC server CA certificate must explicitly permit TLS server authentication")
	}
	return nil
}

func ContainsServerAuthEKU(usages []x509.ExtKeyUsage) bool {
	for _, usage := range usages {
		if usage == x509.ExtKeyUsageServerAuth {
			return true
		}
	}
	return false
}

type AgentInstallScriptInput struct {
	AgentDownloadBase string
	AgentConfig       string
	CAPEM             string
	ServerCAPEM       string
	NodeCertPEM       string
	NodeKeyPEM        string
}

func RenderAgentInstallScript(input AgentInstallScriptInput, user string, binary string, unit string) string {
	layout := agentlayout.Layout(binary)
	if layout != agentlayout.Hysteria && layout != agentlayout.Amnezia && layout != agentlayout.Masque || user != binary {
		panic("invalid agent installation namespace")
	}
	return fmt.Sprintf(`set -eu
arch="$(uname -m)"
case "$arch" in
  x86_64|amd64) asset_arch="amd64" ;;
  aarch64|arm64) asset_arch="arm64" ;;
  *) echo "неподдерживаемая архитектура: $arch" >&2; exit 33 ;;
esac
sudo install -d -m 700 -o %[1]s -g %[1]s /etc/%[9]s /var/lib/%[9]s
tmp="$(mktemp -d)"
agent_asset="%[9]s-linux-$asset_arch"
curl -fsSL -o "$tmp/%[9]s" %[2]s/"$agent_asset"
curl -fsSL -o "$tmp/checksums.txt" %[2]s/checksums.txt
(cd "$tmp" && grep " $agent_asset$" checksums.txt | sed "s/$agent_asset/%[9]s/" | sha256sum -c -)
sudo install -m 755 "$tmp/%[9]s" /usr/local/bin/%[9]s
sudo tee /etc/%[9]s/config.yaml >/dev/null <<'EOF_AGENT_CONFIG'
%[3]s
EOF_AGENT_CONFIG
sudo tee /etc/%[9]s/ca.crt >/dev/null <<'EOF_CA'
%[4]s
EOF_CA
sudo tee /etc/%[9]s/server-ca.crt >/dev/null <<'EOF_SERVER_CA'
%[5]s
EOF_SERVER_CA
sudo tee /etc/%[9]s/node.crt >/dev/null <<'EOF_CERT'
%[6]s
EOF_CERT
sudo tee /etc/%[9]s/node.key >/dev/null <<'EOF_KEY'
%[7]s
EOF_KEY
sudo chown -R %[1]s:%[1]s /etc/%[9]s /var/lib/%[9]s
sudo chmod 600 /etc/%[9]s/config.yaml /etc/%[9]s/node.key
sudo tee /etc/systemd/system/%[9]s.service >/dev/null <<'EOF_UNIT'
%[8]s
EOF_UNIT
sudo systemctl daemon-reload
sudo systemctl enable %[9]s
sudo systemctl restart %[9]s`, user, ShellQuote(input.AgentDownloadBase), input.AgentConfig, input.CAPEM, input.ServerCAPEM, input.NodeCertPEM, input.NodeKeyPEM, unit, binary)
}

type SSHConfig struct {
	Trust      SSHTrustStore
	Host       string
	Port       int
	User       string
	Password   string
	PrivateKey string
}

func DialSSH(ctx context.Context, cfg SSHConfig) (*ssh.Client, error) {
	verifier, err := sshHostVerifier(ctx, cfg)
	if err != nil {
		return nil, err
	}
	host, port, err := SSHEndpoint(cfg.Host, cfg.Port)
	if err != nil {
		return nil, err
	}
	auth := []ssh.AuthMethod{}
	if cfg.Password != "" {
		auth = append(auth, ssh.Password(cfg.Password))
	}
	if cfg.PrivateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(cfg.PrivateKey))
		if err != nil {
			return nil, err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	return connectSSH(ctx, net.JoinHostPort(temporarySSHHost(ctx, host, port), strconv.Itoa(port)), &ssh.ClientConfig{User: cfg.User, Auth: auth, HostKeyCallback: verifier})
}

const maxSSHOutput = 4 << 20

type sshOutput struct {
	bytes.Buffer
	overflow bool
}

func (b *sshOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := maxSSHOutput - b.Len()
	if n > remaining {
		b.overflow = true
		p = p[:remaining]
	}
	_, _ = b.Buffer.Write(p)
	return n, nil
}

func RunSSH(ctx context.Context, conn *ssh.Client, script string) (string, error) {
	// Closing the connection also interrupts a blocked session/channel open.
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = conn.Close(); close(stopped) })
	defer func() {
		if !stop() {
			<-stopped
		}
	}()
	session, err := conn.NewSession()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	defer session.Close()
	var stdout, stderr sshOutput
	session.Stdout, session.Stderr = &stdout, &stderr
	session.Stdin = strings.NewReader(script)
	err = session.Run("sh -s")
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if stdout.overflow || stderr.overflow {
		return stdout.String(), errors.New("SSH command output exceeded 4 MiB limit")
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("%w: %s", err, diagnostics.Text(msg))
	}
	return stdout.String(), nil
}
func GenerateSSHKey() (string, string, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, "lazgate generated key")
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(block)), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}

type MTLSFiles struct {
	CAPEM       string
	NodeCertPEM string
	NodeKeyPEM  string
}

func GenerateMTLSFiles(installationID util.UUID) (MTLSFiles, error) {
	_, caPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return MTLSFiles{}, err
	}
	_, nodePriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return MTLSFiles{}, err
	}
	now := time.Now().UTC()
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(now.UnixNano()),
		Subject:               pkix.Name{CommonName: "LazGate Agent CA " + installationID.String()},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.AddDate(5, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, caPriv.Public(), caPriv)
	if err != nil {
		return MTLSFiles{}, err
	}
	nodeTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(now.UnixNano() + 1),
		Subject:      pkix.Name{CommonName: installationID.String()},
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.AddDate(2, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	nodeDER, err := x509.CreateCertificate(rand.Reader, nodeTemplate, caTemplate, nodePriv.Public(), caPriv)
	if err != nil {
		return MTLSFiles{}, err
	}
	caKeyRaw, err := x509.MarshalPKCS8PrivateKey(caPriv)
	if err != nil {
		return MTLSFiles{}, err
	}
	nodeKeyRaw, err := x509.MarshalPKCS8PrivateKey(nodePriv)
	if err != nil {
		return MTLSFiles{}, err
	}
	_ = caKeyRaw
	return MTLSFiles{
		CAPEM:       string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		NodeCertPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: nodeDER})),
		NodeKeyPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: nodeKeyRaw})),
	}, nil
}

func ParseMTLSCertificate(certPEM string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return nil, errors.New("invalid agent certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

func CertificateFingerprint(cert *x509.Certificate) digest.SHA256 {
	return digest.Sum256(cert.Raw)
}

func RandomSecret() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + fmt.Sprintf("%x", raw[:]), nil
}

func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
