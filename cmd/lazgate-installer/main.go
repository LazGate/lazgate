package main

import (
	"context"
	"flag"
	"fmt"
	"laz/internal/common/diagnostics"
	"laz/internal/installer"
	"os"
)

var version = "dev"

func main() {
	diagnostics.ConfigureLogging()
	mode := flag.String("mode", "serve", "serve or connect (SSH control)")
	dir := flag.String("state", installer.StateDir, "private state directory")
	v := flag.Bool("version", false, "print version")
	flag.Parse()
	if *v {
		fmt.Println(version)
		return
	}
	var err error
	installer.Release = version
	switch *mode {
	case "serve":
		err = installer.Serve(context.Background(), *dir)
	case "connect":
		err = installer.Connect(*dir, os.Stdout)
	default:
		err = fmt.Errorf("unknown mode")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, diagnostics.Text(err.Error()))
		os.Exit(1)
	}
}
