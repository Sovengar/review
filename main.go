package main

import (
	"os"

	"reviewcli.dev/review/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
