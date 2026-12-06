package main

import (
	"flag"
	"fmt"
	"laz/internal/common/hostlock"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"os"
	"path/filepath"
	"runtime"
)

func main() {
	out := flag.String("out", "internal/installer", "asset output directory")
	check := flag.Bool("check", false, "verify generated assets")
	releaseOut := flag.String("release-out", "", "write all versioned release uninstallers")
	flag.Parse()
	if *releaseOut != "" {
		if err := os.MkdirAll(*releaseOut, 0755); err != nil {
			panic(err)
		}
		for _, c := range []uninstall.Component{uninstall.Hysteria, uninstall.Amnezia, uninstall.Masque, uninstall.Cascade, uninstall.Caddy, uninstall.AmneziaModule, uninstall.AmneziaTools} {
			body, err := uninstall.Script(c)
			if err != nil {
				panic(err)
			}
			if err = os.WriteFile(filepath.Join(*releaseOut, string(c)+"-uninstaller-"+string(uninstall.ProcedureVersion)+".sh"), []byte(body), 0700); err != nil {
				panic(err)
			}
		}
		return
	}
	script, err := uninstall.Script(uninstall.Caddy)
	if err != nil {
		panic(err)
	}
	_, generatorFile, _, _ := runtime.Caller(0)
	updateService, err := os.ReadFile(filepath.Join(filepath.Dir(generatorFile), "../../deploy/migrations/lazgate/20261202T221722Z-pre-install-update-service.sh"))
	if err != nil {
		panic(err)
	}
	for name, body := range map[string]string{"update-service.sh": string(updateService), "migration-baseline.py": provisioning.BaselinePython(), "caddy-uninstall.sh": script, "host-lock.sh": hostlock.Script} {
		path := filepath.Join(*out, name)
		if *check {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != body {
				fmt.Fprintln(os.Stderr, "regenerate uninstall assets:", path)
				os.Exit(1)
			}
		} else if err := os.WriteFile(path, []byte(body), 0700); err != nil {
			panic(err)
		}
	}
}
