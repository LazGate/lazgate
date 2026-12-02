package main

import (
	"flag"
	"fmt"
	"laz/internal/common/hostlock"
	"laz/internal/server/agent/provisioning/uninstall"
	"os"
	"path/filepath"
)

func main() {
	out := flag.String("out", "internal/installer", "asset output directory")
	check := flag.Bool("check", false, "verify generated assets")
	flag.Parse()
	script, err := uninstall.Script(uninstall.Caddy)
	if err != nil {
		panic(err)
	}
	for name, body := range map[string]string{"caddy-uninstall.sh": script, "host-lock.sh": hostlock.Script} {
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
