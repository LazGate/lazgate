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
	attempt := flag.String("attempt", "", "UFW attempt identifier")
	connection := flag.String("connection", "", "management connection metadata")
	user := flag.String("user", "", "management SSH user")
	public := flag.String("public", "", "launcher verification public key")
	shared := flag.Bool("shared", false, "include remaining VPN and Caddy requirements")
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
	case "grpc-families":
		err = installer.PanelGRPCFamilies(os.Stdout)
	case "ufw-consumers":
		err = installer.RemainingPanelConsumers(os.Stdout, *shared)
	case "ufw-active-plan":
		err = installer.ActivePanelPlan(os.Stdout)
	case "ufw-verify-paths":
		err = installer.VerifyPanelVPNPaths(*connection)
	case "ufw-verify":
		err = installer.VerifyPanelUFW(*connection)
	case "ufw-plan":
		err = installer.PanelUFWPlan(*connection, os.Stdout)
	case "ufw-timeout":
		err = installer.UFWControl([]string{"timeout", *attempt}, nil)
	case "ufw-uninstall":
		err = installer.UFWControl([]string{"uninstall", "panel"}, nil)
	case "ufw-register":
		err = installer.UFWControl([]string{"register", *user, *connection, *public}, nil)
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
