package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"laz/internal/agent/masque"
	"laz/internal/agent/masque/config"
	"laz/internal/common/agentlayout"
	"laz/internal/common/diagnostics"
)

var version = "dev"

func main() {
	diagnostics.ConfigureLogging()
	path := flag.String("config", agentlayout.Masque.Config(), "path to MASQUE agent configuration")
	showVersion := flag.Bool("version", false, "print version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	cfg, err := config.LoadFile(*path)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err = masque.Run(ctx, cfg, version); err != nil {
		log.Fatal(err)
	}
}
