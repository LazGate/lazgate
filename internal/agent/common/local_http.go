package common

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sync/errgroup"
)

// RunLocalHTTP ties the callback listener and processor lifetimes together.
func RunLocalHTTP(ctx context.Context, address string, handler http.Handler, run func(context.Context) error) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	return serveLocalHTTP(ctx, listener, handler, run)
}

// RunLocalUnixHTTP uses a pre-provisioned setgid runtime directory. A stale
// socket is an installation error. Never remove an existing path at startup.
func RunLocalUnixHTTP(ctx context.Context, path string, handler http.Handler, run func(context.Context) error) error {
	if !filepath.IsAbs(path) {
		return errors.New("absolute Unix socket path required")
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	ln.SetUnlinkOnClose(false)
	defer ln.Close()
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return errors.New("unexpected local callback file type")
	}
	defer func() {
		if current, err := os.Lstat(path); err == nil && os.SameFile(info, current) {
			_ = os.Remove(path)
		}
	}()
	if err = os.Chmod(path, 0660); err != nil {
		return err
	}
	return serveLocalHTTP(ctx, ln, handler, run)
}

func serveLocalHTTP(ctx context.Context, listener net.Listener, handler http.Handler, run func(context.Context) error) error {
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 8192}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error { defer cancel(); return run(ctx) })
	group.Go(func() error {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) || ctx.Err() != nil {
			return nil
		}
		return err
	})
	group.Go(func() error {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
		}
		return nil
	})
	return group.Wait()
}
