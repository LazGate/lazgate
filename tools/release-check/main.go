package main

import (
	"fmt"
	"laz/internal/server/agent/updates"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		panic("usage: release-check release.json")
	}
	raw, e := os.ReadFile(os.Args[1])
	if e == nil {
		_, e = updates.DecodeRelease(raw)
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
