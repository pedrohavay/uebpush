package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/pedrohavay/uebpush"
)

func registerCmd(args []string) {
	fs := flag.NewFlagSet("register", flag.ExitOnError)
	origin := fs.String("origin", "", "Web Push origin URL (e.g., https://example.com)")
	vapidKey := fs.String("vapid", "", "VAPID public key (base64url)")
	output := fs.String("out", "credentials.json", "Output file for credentials")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `Register a new Web Push subscription

Usage:
  uebpush register -origin <URL> -vapid <KEY> [-out credentials.json]

Flags:
`)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		os.Exit(1)
	}

	if *origin == "" {
		fmt.Fprintln(os.Stderr, "Error: -origin flag is required")
		fs.Usage()
		os.Exit(1)
	}

	if *vapidKey == "" {
		fmt.Fprintln(os.Stderr, "Error: -vapid flag is required")
		fs.Usage()
		os.Exit(1)
	}

	config := uebpush.NewConfig(*origin, *vapidKey)
	config.CredentialsFile = *output

	client, err := uebpush.NewClient(config)
	if err != nil {
		log.Fatalf("Failed to create client: %v", err)
	}

	log.Println("Performing device checkin...")
	info, err := client.Register(context.Background())
	if err != nil {
		log.Fatalf("Registration failed: %v", err)
	}

	log.Printf("Registration successful!")
	log.Printf("Credentials saved to %s", *output)

	fmt.Println()
	fmt.Println("Subscription info:")
	fmt.Printf("  endpoint:  %s\n", info.Endpoint)
	fmt.Printf("  p256dh:    %s\n", info.P256dh)
	fmt.Printf("  auth:      %s\n", info.Auth)
}
