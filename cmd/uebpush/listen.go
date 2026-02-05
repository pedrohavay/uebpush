package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/pedrohavay/uebpush"
)

func listenCmd(args []string) {
	fs := flag.NewFlagSet("listen", flag.ExitOnError)
	credsPath := fs.String("creds", "credentials.json", "Path to credentials file")
	idsPath := fs.String("ids", "persistent_ids.json", "Path to persistent IDs file")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `Listen for push notifications

Usage:
  uebpush listen [-creds credentials.json] [-ids persistent_ids.json]

Flags:
`)
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		os.Exit(1)
	}

	// Check if credentials file exists
	if _, err := os.Stat(*credsPath); os.IsNotExist(err) {
		log.Fatalf("Credentials file not found: %s\nRun 'uebpush register' first.", *credsPath)
	}

	config := &uebpush.Config{
		CredentialsFile:   *credsPath,
		PersistentIDsFile: *idsPath,
	}

	client, err := uebpush.NewClient(config,
		uebpush.WithOnConnected(func() {
			log.Println("Connected to MCS")
		}),
		uebpush.WithOnDisconnected(func(err error) {
			log.Printf("Disconnected from MCS: %v", err)
		}),
		uebpush.WithOnMessage(func(msg *uebpush.Message) {
			log.Println("--- Push Notification ---")
			log.Printf("  PersistentID: %s", msg.PersistentID)
			for k, v := range msg.AppData {
				log.Printf("  AppData[%s]: %s", k, v)
			}
			if len(msg.Payload) > 0 {
				fmt.Printf("  Decrypted: %s\n", string(msg.Payload))
			} else {
				log.Println("  (no payload)")
			}
		}),
		uebpush.WithOnError(func(err error) {
			log.Printf("Error: %v", err)
		}),
	)
	if err != nil {
		log.Fatalf("Failed to create client: %v", err)
	}

	// Set up context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("Received signal %v, shutting down...", sig)
		cancel()
	}()

	log.Println("Connecting to MCS...")
	if err := client.Listen(ctx); err != nil && ctx.Err() == nil {
		log.Fatalf("MCS connection error: %v", err)
	}

	log.Println("Shutdown complete.")
}
