// Package installer owns first installation, independently of the running server.
package installer

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"laz/internal/common/atomicfile"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"laz/internal/common/security/token"
	"laz/internal/common/util"
	_ "time/tzdata"

	"golang.org/x/sys/unix"
)

const (
	StateDir      = "/var/lib/lazgate-installer"
	AccessTTL     = 30 * time.Minute
	SessionTTL    = 30 * time.Minute
	IdleTimeout   = 30 * time.Minute
	ResultTimeout = 15 * time.Minute
)

var Ports = []int{18089, 18090, 18091, 18092, 18093}

//go:generate go run ../../tools/uninstall-gen -out .
//go:embed web/* ufw_activation.py ufw_transaction.py probe_key.py native.sh runner.py reserve.py defaults.json caddy-uninstall.sh host-lock.sh inspect-ufw.sh update-service.sh migration-baseline.py
var assets embed.FS

// Release is stamped by the installer entrypoint; development builds cannot install latest implicitly.
var Release = "dev"

type Config struct {
	EnableUFW                 bool   `json:"enable_ufw,omitempty"`
	Domain                    string `json:"domain"`
	Name                      string `json:"name"`
	Timezone                  string `json:"timezone"`
	BlankPageHTML             string `json:"blank_page_html"`
	TelemetryRetentionDays    int    `json:"telemetry_retention_days"`
	AvailabilityRetentionDays int    `json:"availability_retention_days"`
	TrafficRetentionDays      int    `json:"traffic_retention_days"`
	TelemetryIntervalSeconds  int    `json:"telemetry_interval_seconds"`
	HeartbeatIntervalSeconds  int    `json:"heartbeat_interval_seconds"`
}

func DefaultConfig() Config {
	var c Config
	b, _ := assets.ReadFile("defaults.json")
	if err := json.Unmarshal(b, &c); err != nil {
		panic(err)
	}
	return c
}

type InstallerAction struct {
	PrivateOutput bool     `json:"private_output,omitempty"`
	Output        string   `json:"output,omitempty"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Command       string   `json:"command"`
	Status        string   `json:"status"`
	StartedAtMS   int64    `json:"started_at_ms"`
	FinishedAtMS  int64    `json:"finished_at_ms,omitempty"`
	ExitCode      *int     `json:"exit_code,omitempty"`
	Packages      []string `json:"packages,omitempty"`
	Error         string   `json:"error,omitempty"`
}
type StepAttempt struct {
	Error        string            `json:"error,omitempty"`
	Host         string            `json:"host,omitempty"`
	Status       string            `json:"status"`
	StartedAtMS  int64             `json:"started_at_ms"`
	FinishedAtMS int64             `json:"finished_at_ms,omitempty"`
	Actions      []InstallerAction `json:"actions"`
}
type Step struct {
	Attempts []StepAttempt `json:"attempts,omitempty"`
	Name     string        `json:"name"`
	Status   string        `json:"status"`
	Error    string        `json:"error,omitempty"`
}
type Result struct {
	GRPCFamilies []int           `json:"grpc_families,omitempty"`
	URL          string          `json:"url"`
	Invite       json.RawMessage `json:"invite"`
	KeyPath      string          `json:"keyPath"`
	Healthy      bool            `json:"healthy"`
}
type State struct {
	CheckAttempts []StepAttempt `json:"check_attempts,omitempty"`
	Release       string        `json:"release"`
	StartedAtMS   int64         `json:"started_at_ms,omitempty"`
	FinishedAtMS  int64         `json:"finished_at_ms,omitempty"`
	ID            util.UUID     `json:"id"`
	Config        Config        `json:"config"`
	Status        string        `json:"status"`
	Steps         []Step        `json:"steps"`
	Result        *Result       `json:"result,omitempty"`
}
type Access struct {
	Secret  token.Token `json:"secret"`
	Expires time.Time   `json:"expires"`
	Port    int         `json:"port"`
	ID      util.UUID   `json:"id"`
}
type Engine struct {
	grpcInProgress bool
	grpcUnsaved    *grpcProbeReceipt
	launcherSeen   time.Time
	initialUFW     string
	mu             sync.Mutex
	dir            string
	state          State
	access         Access
	sessions       map[token.Token]time.Time
	last           time.Time
	finished       time.Time
	server         *http.Server
	runtimeDir     string
	active         bool
}

var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?$`)
var labelPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func (c Config) Validate() map[string]string {
	e := map[string]string{}
	if c.Domain != "auto" {
		if len(c.Domain) > 253 || !strings.Contains(c.Domain, ".") {
			e["domain"] = "Укажите полное DNS-имя или auto"
		}
		for _, l := range strings.Split(c.Domain, ".") {
			if !labelPattern.MatchString(l) {
				e["domain"] = "Недопустимое DNS-имя"
			}
		}
	}
	if strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > 80 || strings.ContainsAny(c.Name, "\r\n\x00") {
		e["name"] = "Название должно содержать от 1 до 80 символов без перевода строки"
	}
	if !utf8.ValidString(c.BlankPageHTML) || len(c.BlankPageHTML) > 65536 {
		e["blank_page_html"] = "HTML заглушки должен быть в UTF-8 и не превышать 64 КиБ"
	}
	for key, value := range map[string]int{"telemetry_retention_days": c.TelemetryRetentionDays, "availability_retention_days": c.AvailabilityRetentionDays, "traffic_retention_days": c.TrafficRetentionDays} {
		if value < 1 || value > 365 {
			e[key] = "Целое число от 1 до 365 дней"
		}
	}
	for key, value := range map[string]int{"telemetry_interval_seconds": c.TelemetryIntervalSeconds, "heartbeat_interval_seconds": c.HeartbeatIntervalSeconds} {
		if value < 5 || value > 3600 {
			e[key] = "Целое число от 5 до 3600 секунд"
		}
	}
	if strings.Contains(c.Timezone, "..") || strings.HasPrefix(c.Timezone, "/") || c.Timezone == "Local" || c.Timezone == "" {
		e["timezone"] = "Укажите часовой пояс IANA"
	} else if _, err := time.LoadLocation(c.Timezone); err != nil {
		e["timezone"] = "Неизвестный часовой пояс IANA"
	}
	return e
}
func atomicJSON(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return atomicfile.WritePrivate(path, b)
}
func privateDir(dir string) error {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	s, e := os.Lstat(dir)
	if e != nil {
		return e
	}
	var st unix.Stat_t
	if err := unix.Lstat(dir, &st); err != nil {
		return err
	}
	if !s.IsDir() || s.Mode().Perm() != 0700 || int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("unsafe state directory: %s", dir)
	}
	return nil
}
func lock(dir string) (*os.File, error) { return namedLock(dir, "lock") }
func namedLock(dir, name string) (*os.File, error) {
	if e := privateDir(dir); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&0777 != 0600 || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
		f.Close()
		return nil, fmt.Errorf("unsafe lock file")
	}
	if e = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		f.Close()
		return nil, fmt.Errorf("installer is already running")
	}
	return f, nil
}

// load prepares private runtime assets; only runner.py creates or changes operation state.
func load(dir string) (*Engine, error) {
	if !versionPattern.MatchString(Release) {
		return nil, fmt.Errorf("installer is not bound to a release")
	}
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	e := &Engine{dir: dir, sessions: map[token.Token]time.Time{}, last: time.Now()}
	runtimeDir, err := os.MkdirTemp(dir, "runtime-")
	if err != nil {
		return nil, err
	}
	e.runtimeDir = runtimeDir
	loaded := false
	defer func() {
		if !loaded {
			_ = os.RemoveAll(runtimeDir)
		}
	}()
	for _, name := range []string{"runner.py", "ufw_activation.py", "ufw_transaction.py", "probe_key.py", "reserve.py", "native.sh", "defaults.json", "caddy-uninstall.sh", "host-lock.sh", "inspect-ufw.sh", "update-service.sh", "migration-baseline.py"} {
		b, err := assets.ReadFile(name)
		if err != nil {
			return nil, err
		}
		if err = atomicfile.WritePrivate(filepath.Join(runtimeDir, name), b); err != nil {
			return nil, err
		}
	}
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		output, err := exec.CommandContext(ctx, "/bin/sh", filepath.Join(runtimeDir, "inspect-ufw.sh")).Output()
		cancel()
		if err == nil {
			e.initialUFW = strings.TrimSpace(strings.TrimPrefix(string(output), "UFW: "))
		}
	}
	if err := atomicJSON(filepath.Join(runtimeDir, "release.json"), map[string]string{"version": Release}); err != nil {
		return nil, err
	}
	f, lockErr := lock(dir)
	if lockErr == nil {
		_, err = e.script("init", f, "")
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	if err = e.refresh(); err != nil {
		return nil, err
	}
	loaded = true
	return e, nil
}
func (e *Engine) refresh() error {
	b, err := os.ReadFile(filepath.Join(e.dir, "state.json"))
	if err != nil {
		return err
	}
	var s State
	if err = json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s.Release != Release {
		return fmt.Errorf("operation belongs to a different installer release; use its original installer")
	}
	if s.Status == "done" && e.state.Status != "done" {
		e.finished = time.Now()
	}
	e.state = s
	return nil
}
func (e *Engine) script(mode string, lockFile *os.File, configPath string, review ...string) ([]byte, error) {
	args := []string{filepath.Join(e.runtimeDir, "runner.py"), mode, "--state", e.dir}
	if len(review) > 0 {
		args = append(args, "--ufw-review", review[0])
	}
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	if lockFile != nil {
		args = append(args, "--lock-fd", "3")
	}
	cmd := exec.Command("python3", args...)
	if lockFile != nil {
		cmd.ExtraFiles = []*os.File{lockFile}
	}
	var output, diagnostic bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &diagnostic
	if err := cmd.Run(); err != nil {
		// Runner stderr contains curated validation/check errors, never child diagnostics.
		return nil, fmt.Errorf("%s", strings.TrimSpace(diagnostic.String()))
	}
	return output.Bytes(), nil
}
func (e *Engine) configFile(c Config) (string, error) {
	f, err := os.CreateTemp(e.dir, "config-")
	if err != nil {
		return "", err
	}
	name := f.Name()
	f.Close()
	if err = atomicJSON(name, c); err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}
func (e *Engine) execute(f *os.File) {
	defer f.Close()
	_, _ = e.script("run", f, "")
	e.mu.Lock()
	defer e.mu.Unlock()
	e.active = false
	_ = e.refresh()
	e.last = time.Now()
	if e.state.Status == "done" {
		e.finished = time.Now()
	}
}
func bind() (net.Listener, error) {
	for _, p := range Ports {
		l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			return l, nil
		}
	}
	return nil, fmt.Errorf("порты 18089–18093 заняты; чужие сервисы не изменены")
}
func Serve(ctx context.Context, dir string) error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return fmt.Errorf("requires root on Linux with systemd")
	}
	f, err := namedLock(dir, "server.lock")
	if err != nil {
		return err
	}
	defer f.Close()
	e, err := load(dir)
	if err != nil {
		return err
	}
	defer func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if !e.active {
			_ = os.RemoveAll(e.runtimeDir)
		}
	}()
	l, err := bind()
	if err != nil {
		return err
	}
	defer l.Close()
	secret, err := token.New()
	if err != nil {
		return err
	}
	e.access = Access{secret, time.Now().Add(AccessTTL), l.Addr().(*net.TCPAddr).Port, e.state.ID}
	if err = atomicJSON(filepath.Join(dir, "access.json"), e.access); err != nil {
		return err
	}
	socketPath := filepath.Join(dir, "control.sock")
	if info, err := os.Lstat(socketPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("unsafe control socket path")
		}
		if err = os.Remove(socketPath); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	controlListener, err := net.Listen("unix", socketPath)
	if err != nil {
		return err
	}
	defer controlListener.Close()
	defer os.Remove(socketPath)
	if err = os.Chmod(socketPath, 0600); err != nil {
		return err
	}
	controlServer := &http.Server{Handler: http.HandlerFunc(e.renewHandler), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	defer controlServer.Close()
	go func() { _ = controlServer.Serve(controlListener) }()
	e.server = &http.Server{Handler: e.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 8192}

	if e.state.Status == "done" {
		e.finished = time.Now()
	}
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = e.server.Close()
				return
			case <-t.C:
				e.mu.Lock()
				_ = e.refresh()
				expired := e.expired()
				e.mu.Unlock()
				if expired {
					_ = e.server.Close()
					return
				}
			}
		}
	}()
	err = e.server.Serve(l)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (e *Engine) expired() bool {
	if e.active || e.state.Status == "running" {
		return false
	}
	if e.state.Status == "done" {
		return time.Since(e.finished) > ResultTimeout && !e.grpcBlocksFinish()
	}
	return time.Since(e.last) > IdleTimeout
}

// Connect is an SSH-only control operation: the bearer is never sent in argv.
func Connect(dir string, w io.Writer) error {
	b, err := os.ReadFile(filepath.Join(dir, "access.json"))
	if err != nil {
		return err
	}
	var a Access
	if err = json.Unmarshal(b, &a); err != nil {
		return err
	}
	req, _ := http.NewRequest("POST", "http://localhost/control/renew", nil)
	req.Header.Set("Authorization", "Bearer "+a.Secret.String())
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir, "control.sock"))
	}}}
	r, err := client.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("installer identity check failed")
	}
	var actual Access
	if err = json.NewDecoder(r.Body).Decode(&actual); err != nil {
		return err
	}
	if actual.ID != a.ID {
		return fmt.Errorf("operation identity mismatch")
	}
	_, err = fmt.Fprintf(w, "%d %s %s\n", actual.Port, actual.Secret.String(), actual.ID.String())
	return err
}
