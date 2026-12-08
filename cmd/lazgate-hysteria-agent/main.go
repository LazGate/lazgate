package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	hysteriaagent "laz/internal/agent/hysteria"
	hysteriaconfig "laz/internal/agent/hysteria/config"
	"laz/internal/common/agentlayout"
	"laz/internal/common/diagnostics"
)

var version = "dev"

func main() {
	diagnostics.ConfigureLogging()
	configPath := flag.String("config", agentlayout.Hysteria.Config(), "path to lazgate-hysteria-agent config")
	showVersion := flag.Bool("version", false, "print version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	cfg, err := hysteriaconfig.LoadFile(*configPath)
	if err != nil {
		log.Fatalf("component=hysteria-agent event=config_load status=error error=%q", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := hysteriaagent.Run(ctx, cfg, version); err != nil {
		log.Fatalf("component=hysteria-agent event=run status=error node_id=%q error=%q", cfg.NodeID, err)
	}
}
