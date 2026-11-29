package main

import (
	"fmt"
	"os"

	"github.com/den/nix-cache-discovery/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ncd:", err)
		os.Exit(1)
	}
}
