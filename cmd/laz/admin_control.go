package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	adminweb "laz/internal/server/admin/web"
	"laz/internal/server/common/config"
)

func adminSocket(cfg config.Config) string {
	if cfg.AdminSocket != "" {
		return cfg.AdminSocket
	}
	return filepath.Join(filepath.Dir(cfg.DataPath), "admin-control", "admin.sock")
}

func newAdminControl(cfg config.Config, st adminweb.LocalControlStore) (*http.Server, *net.UnixListener, error) {
	path := adminSocket(cfg)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, nil, err
	}
	info, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, nil, errors.New("admin socket directory must be private (0700)")
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, nil, errors.New("admin socket path is not a socket")
		}
		c, dialErr := net.DialTimeout("unix", path, time.Second)
		if dialErr == nil {
			c.Close()
			return nil, nil, errors.New("admin socket already in use")
		}
		// Only remove a socket whose listener is definitely gone.
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return nil, nil, dialErr
		}
		if err := os.Remove(path); err != nil {
			return nil, nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		listener.Close()
		return nil, nil, err
	}
	srv := &http.Server{Handler: adminweb.LocalControlHandler(st), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Second}
	return srv, listener, nil
}

func runAdminCLI(args []string) error {
	if len(args) != 2 || args[0] != "reset-password" || strings.TrimSpace(args[1]) == "" {
		return errors.New("usage: laz admin reset-password <login>")
	}
	path := os.Getenv("LAZ_ADMIN_SOCKET")
	if path == "" {
		if data := os.Getenv("LAZ_DATA"); data != "" {
			path = filepath.Join(filepath.Dir(data), "admin-control", "admin.sock")
		} else {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			if resolved, err := filepath.EvalSymlinks(exe); err == nil {
				exe = resolved
			}
			if filepath.Base(filepath.Dir(exe)) == "bin" {
				path = filepath.Join(filepath.Dir(filepath.Dir(exe)), "data", "admin-control", "admin.sock")
			} else {
				path = filepath.Join("data", "admin-control", "admin.sock")
			}
		}
	}
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return errors.New("an interactive terminal is required to display the temporary password; no reset was requested")
	}
	defer tty.Close()
	conn, err := net.DialTimeout("unix", path, 3*time.Second)
	if err != nil {
		return fmt.Errorf("cannot connect to LazGate at %s; start the server or set LAZ_ADMIN_SOCKET", path)
	}
	defer conn.Close()
	password, err := resetThroughConnection(conn, args[1])
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(tty, "Temporary password: %s\nAll sessions were revoked. Change this password at the next login.\n", password); err != nil {
		return errors.New("password was reset, but writing to the terminal failed; run the command again to generate a new password")
	}
	return nil
}

func resetThroughConnection(conn net.Conn, login string) (string, error) {
	data, err := json.Marshal(struct {
		Login string `json:"login"`
	}{login})
	if err != nil {
		return "", err
	}
	defer clear(data)
	transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequest(http.MethodPost, "http://localhost/reset-password", bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	request.Header.Set("X-LazGate-Local", "1")
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return "", errors.New("connection interrupted; reset outcome is unknown, check the audit before retrying")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
		return "", fmt.Errorf("reset failed: %s", strings.TrimSpace(string(message)))
	}
	var result struct {
		Password string `json:"temporary_password"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result); err != nil || result.Password == "" {
		return "", errors.New("reset outcome could not be read; check the audit and repeat the reset if needed")
	}
	return result.Password, nil
}
