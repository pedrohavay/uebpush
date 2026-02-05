package main

import (
	"fmt"
	"os"
)

const usage = `uebpush - Web Push notification client

Usage:
  uebpush <command> [flags]

Commands:
  register    Register a new Web Push subscription
  listen      Listen for push notifications

Use "uebpush <command> -h" for more information about a command.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(1)
	}

	switch os.Args[1] {
	case "register":
		registerCmd(os.Args[2:])
	case "listen":
		listenCmd(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", os.Args[1])
		fmt.Print(usage)
		os.Exit(1)
	}
}
