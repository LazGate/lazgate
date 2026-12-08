package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"laz/internal/cascade"
)

var version = "dev"

func main() {
	root := flag.String("directory", cascade.Directory, "cascade configuration directory")
	lock := flag.Int("lock-fd", 0, "inherited installer lock descriptor")
	keepGuard := flag.Bool("keep-guard-on-error", false, "let the enclosing tunnel operation restore routing on failure")
	showVersion := flag.Bool("version", false, "print version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	r := cascade.Runtime{Directory: *root, LockFD: *lock, KeepGuardOnError: *keepGuard, Output: os.Stderr}
	args := flag.Args()
	var path string
	var err error
	switch {
	case len(args) == 1 && args[0] == "refresh":
		err = r.Refresh(ctx)
	case len(args) == 1 && args[0] == "collect":
		path, err = r.Collect(ctx)
	case len(args) == 1 && args[0] == "update":
		path, err = r.Update(ctx)
	case len(args) == 1 && args[0] == "reapply":
		err = r.Reapply(ctx)
	case len(args) == 1 && args[0] == "guard":
		err = r.Guard(ctx)
	case len(args) == 1 && args[0] == "check-transport":
		err = r.CheckTransport(ctx)
	case len(args) == 1 && args[0] == "verify-transport":
		err = r.VerifyTransport(ctx)
	case len(args) == 1 && args[0] == "remove-transport":
		err = r.RemoveTransport(ctx)
	case len(args) == 2 && args[0] == "apply":
		err = r.Apply(ctx, args[1])
	case len(args) == 2 && args[0] == "restore":
		err = r.Restore(ctx, args[1])
	default:
		fmt.Fprintln(os.Stderr, "usage: lazgate-cascade-utils [flags] collect|update|refresh|apply <configuration.json>|restore <configuration.json>|reapply|guard|check-transport|verify-transport|remove-transport")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if path != "" {
		fmt.Println(path)
	}
}
