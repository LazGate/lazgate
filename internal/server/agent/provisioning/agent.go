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
	"io"
	"laz/internal/common/agentlayout"
	"laz/internal/server/agent/provisioning/uninstall"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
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
	if layout != agentlayout.Shoes && layout != agentlayout.Hysteria && layout != agentlayout.Amnezia && layout != agentlayout.Masque || user != binary {
		panic("invalid agent installation namespace")
	}
	manifest := "release.json"
	if layout == agentlayout.Shoes {
		manifest = "release-v2.json"
	}
	return fmt.Sprintf(`set -eu
arch="$(uname -m)"
case "$arch" in
  x86_64|amd64) asset_arch="amd64" ;;
  *) echo "неподдерживаемая архитектура: $arch" >&2; exit 33 ;;
esac
sudo install -d -m 700 -o %[1]s -g %[1]s /etc/%[9]s /var/lib/%[9]s
tmp="$(mktemp -d)"
agent_asset="%[9]s-linux-$asset_arch"
curl -fsSL -o "$tmp/%[9]s" %[2]s/"$agent_asset"
curl -fsSL -o "$tmp/checksums.txt" %[2]s/checksums.txt
(cd "$tmp" && grep " $agent_asset$" checksums.txt | sed "s/$agent_asset/%[9]s/" | sha256sum -c -)
sudo test ! -L /usr/local/bin/%[9]s
if sudo test -e /usr/local/bin/%[9]s; then sudo cmp -s "$tmp/%[9]s" /usr/local/bin/%[9]s || { echo 'Existing agent binary differs from this installation' >&2; exit 1; }; fi
curl -fsSL -o "$tmp/release.json" %[2]s/%[4]s
(cd "$tmp" && grep ' %[4]s$' checksums.txt | sed 's/%[4]s$/release.json/' | sha256sum -c -)
sudo install -d -m 700 /var/lib/lazgate/release-baselines
sudo test ! -L /var/lib/lazgate/release-baselines/%[10]s.json
sudo install -m 600 "$tmp/release.json" /var/lib/lazgate/release-baselines/%[10]s.json
sudo install -m 755 "$tmp/%[9]s" /usr/local/bin/%[9]s
%[3]s
sudo chown -R %[1]s:%[1]s /var/lib/%[9]s
`, user, util.ShellQuote(input.AgentDownloadBase), initialAgentFiles(input, user, binary, unit), manifest, "", "", "", "", binary, strings.TrimPrefix(binary, "lazgate-"))
}

// Activation contains no secret material and is executed as a separate action.
func AgentActivationScript(binary string) string {
	switch binary {
	case "lazgate-shoes-agent", "lazgate-hysteria-agent", "lazgate-amnezia-agent", "lazgate-masque-agent":
	default:
		panic("invalid agent namespace")
	}
	return "set -eu\nsudo systemd-analyze verify /etc/systemd/system/" + binary + ".service\nsudo systemctl daemon-reload\nsudo systemctl enable " + binary + "\nsudo systemctl restart " + binary + "\nsudo systemctl is-active --quiet " + binary + "\n" + uninstall.FinishScript(uninstall.Component(strings.TrimSuffix(strings.TrimPrefix(binary, "lazgate-"), "-agent"))) + AgentBaselineScript(binary)
}

func initialAgentFiles(input AgentInstallScriptInput, user, binary, unit string) string {
	script := ""
	for _, file := range []struct{ name, content, mode string }{
		{"config.yaml", input.AgentConfig, "600"}, {"ca.crt", input.CAPEM, "644"}, {"server-ca.crt", input.ServerCAPEM, "644"}, {"node.crt", input.NodeCertPEM, "644"}, {"node.key", input.NodeKeyPEM, "600"},
	} {
		script += InitialFile("/etc/"+binary+"/"+file.name, file.content+"\n", file.mode, user, user)
	}
	script += InitialFile("/etc/systemd/system/"+binary+".service", unit+"\n", "644", "root", "root")
	return script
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
	if stage, _ := ctx.Value(stageContextKey{}).(*stageContext); stage != nil {
		stage.Host = net.JoinHostPort(host, strconv.Itoa(port))
	}
	client, err := connectSSH(ctx, net.JoinHostPort(temporarySSHHost(ctx, host, port), strconv.Itoa(port)), &ssh.ClientConfig{User: cfg.User, Auth: auth, HostKeyCallback: verifier})
	if HasStages(ctx) && IsTransientSSHError(err) {
		_ = WaitForStage(ctx, "Связь потеряна, результат удалённого этапа уточняется")
	}
	return client, err
}

// ErrScriptArgumentLimit cannot be repaired by retrying the same command.
var ErrScriptArgumentLimit = errors.New("remote command exceeds the operating system argument limit")

func classifyCommandFailure(err error, output string) error {
	if err != nil && strings.Contains(output, "Argument list too long") {
		return errors.Join(ErrScriptArgumentLimit, err)
	}
	return err
}

const maxSSHOutput = 4 << 20

type sshOutput struct {
	buf      bytes.Buffer
	mu       sync.Mutex
	complete int
	overflow bool
}

func (b *sshOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	remaining := maxSSHOutput - b.Len()
	if n > remaining {
		b.overflow = true
		p = p[:remaining]
	}
	if end := bytes.LastIndexByte(p, '\n'); end >= 0 {
		b.complete = b.Len() + end + 1
	}
	_, _ = b.buf.Write(p)
	return n, nil
}

func (b *sshOutput) Len() int       { return b.buf.Len() }
func (b *sshOutput) String() string { return b.buf.String() }

// Snapshot only complete lines so a split credential never reaches the journal.
func (b *sshOutput) lines(previous string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.overflow {
		return ""
	}
	if len(previous) == b.complete {
		return previous
	}
	return string(b.buf.Bytes()[:b.complete])
}

func observeSSHOutput(ctx context.Context, stdout, stderr *sshOutput, preview func(string, string)) func() {
	if preview == nil {
		return func() {}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		prevOut, prevErr := "", ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
				out, errOut := stdout.lines(prevOut), stderr.lines(prevErr)
				if out != prevOut || errOut != prevErr {
					preview(out, errOut)
					prevOut, prevErr = out, errOut
				}
			}
		}
	}()
	return func() { close(stop); <-done }
}

func RunSSH(ctx context.Context, conn *ssh.Client, script string) (output string, runErr error) {
	command := "sh -s"
	if ctx.Value(observationOnlyKey{}) != true && ctx.Value(hostLockBypassKey{}) != true {
		command = "sh -c " + util.ShellQuote(uninstall.HostLockScript+"exec sh -s")
		if conn.User() != "root" {
			command = "sudo -n " + command
		}
	}
	executor := conn.User()
	if ctx.Value(observationOnlyKey{}) != true && ctx.Value(hostLockBypassKey{}) != true {
		executor = "root"
	}
	return runSSHCommand(ctx, conn, executor, command, script, &sshActionDetails{Kind: "ssh.sh", Host: conn.RemoteAddr().String(), Command: script})
}

func runSSHCommand(ctx context.Context, conn *ssh.Client, executor, command, input string, details *sshActionDetails) (output string, runErr error) {
	finish, err := beginSSHAction(ctx, executor, details)
	if err != nil {
		return "", fmt.Errorf("persist SSH action start: %w", err)
	}
	defer func() { runErr = errors.Join(runErr, finish(runErr)) }()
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
	session.Stdin = strings.NewReader(input)
	stopPreview := observeSSHOutput(ctx, &stdout, &stderr, details.preview)
	err = session.Run(command)
	stopPreview()
	var exit *ssh.ExitError
	if err == nil {
		code := 0
		details.ProcessExitCode = &code
	} else if errors.As(err, &exit) && exit.ExitStatus() >= 0 {
		code := exit.ExitStatus()
		details.ProcessExitCode = &code
	}
	details.Output = stdout.String()
	details.ErrorOutput = stderr.String()
	details.Truncated = stdout.overflow || stderr.overflow
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if stdout.overflow || stderr.overflow {
		return "", errors.Join(errors.New("SSH command output exceeded 4 MiB limit"), err)
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("%w: %s", classifyCommandFailure(err, msg), executionDiagnostics(ctx, msg))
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

// IsTransientSSHError classifies availability failures, never remote command
// failures, authentication failures or changes to the trusted host key.
func IsTransientSSHError(err error) bool {
	if err == nil || errors.Is(err, ErrSSHTrust) || errors.Is(err, context.Canceled) {
		return false
	}
	var exit *ssh.ExitError
	if errors.As(err, &exit) {
		return false
	}
	var network net.Error
	return errors.As(err, &network) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded)
}
