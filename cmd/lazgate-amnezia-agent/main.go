package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	amneziaagent "laz/internal/agent/amnezia"
	amneziaconfig "laz/internal/agent/amnezia/config"
	"laz/internal/agent/amnezia/native"
	"laz/internal/common/agentlayout"
	"laz/internal/common/diagnostics"
)

var version = "dev"

func main() {
	diagnostics.ConfigureLogging()
	configPath := flag.String("config", agentlayout.Amnezia.Config(), "path to lazgate-amnezia-agent config")
	showVersion := flag.Bool("version", false, "print version")
	restoreFirewall := flag.String("restore-firewall", "", "restore local GeoIP snapshot without contacting LazGate")
	firewallInterface := flag.String("firewall-interface", "awg0", "VPN interface for firewall restore")
	flag.Parse()
	if *restoreFirewall != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		client := native.New(native.Options{FirewallStatePath: *restoreFirewall, InterfaceName: *firewallInterface})
		if err := amneziaagent.RestoreFirewall(ctx, client); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *showVersion {
		fmt.Println(version)
		return
	}
	cfg, err := amneziaconfig.LoadFile(*configPath)
	if err != nil {
		log.Fatalf("component=amnezia-agent event=config_load status=error error=%q", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := amneziaagent.Run(ctx, cfg, version); err != nil {
		log.Fatalf("component=amnezia-agent event=run status=error node_id=%q error=%q", cfg.NodeID, err)
	}
}
