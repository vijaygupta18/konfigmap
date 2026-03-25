package main

import (
	"os"

	"github.com/vijaygupta/konfigmap/pkg/cli"
)

func main() {
	cmd := cli.NewRootCmd()
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
