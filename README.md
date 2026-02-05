# uebpush

A Go library and CLI for receiving Web Push notifications via GCM/FCM.

This project is a Golang implementation based entirely on [Chromium's GCM (Google Cloud Messaging)](https://source.chromium.org/chromium/chromium/src/+/main:google_apis/gcm/). It reproduces the browser's Web Push registration and message receiving process, allowing you to receive browser push notifications on a server or any Go application.

### How it works

1. **Device Checkin**: Simulates a Chrome browser registering with Google's servers
2. **FCM Registration**: Obtains a push endpoint just like a browser would
3. **MCS Connection**: Maintains a persistent connection to Google's Mobile Connection Server (mtalk.google.com)
4. **Message Decryption**: Decrypts incoming push messages using Web Push encryption (RFC 8291)

This enables server-side applications to receive the same push notifications that would normally only be available in a browser context.

## Installation

### As a library

```bash
go get github.com/pedrohavay/uebpush
```

### As a CLI

```bash
go install github.com/pedrohavay/uebpush/cmd/uebpush@latest
```

## Usage

### CLI

#### Register a new subscription

```bash
uebpush register -origin https://example.com -vapid <VAPID_PUBLIC_KEY>
```

This will:

1. Perform a device checkin with Google
2. Generate ECDH keys for message encryption
3. Register with FCM to get a push endpoint
4. Save credentials to `credentials.json`

#### Listen for notifications

```bash
uebpush listen
```

Options:

- `-creds <path>`: Path to credentials file (default: `credentials.json`)
- `-ids <path>`: Path to persistent IDs file (default: `persistent_ids.json`)

### Library

```go
package main

import (
    "context"
    "fmt"
    "log"
    "os/signal"
    "syscall"

    "github.com/pedrohavay/uebpush"
)

func main() {
    config := uebpush.NewConfig("https://example.com", "BPxH...")

    client, err := uebpush.NewClient(config,
        uebpush.WithOnRegister(func(info *uebpush.SubscriptionInfo) {
            fmt.Printf("Registered: %s\n", info.Endpoint)
        }),
        uebpush.WithOnMessage(func(msg *uebpush.Message) {
            fmt.Printf("Received: %s\n", string(msg.Payload))
        }),
        uebpush.WithOnConnected(func() {
            log.Println("Connected!")
        }),
        uebpush.WithOnDisconnected(func(err error) {
            log.Printf("Disconnected: %v", err)
        }),
        uebpush.WithOnError(func(err error) {
            log.Printf("Error: %v", err)
        }),
    )
    if err != nil {
        log.Fatal(err)
    }

    ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer stop()

    // Register and listen (or just listen if already registered)
    if err := client.Run(ctx); err != nil && ctx.Err() == nil {
        log.Fatal(err)
    }
}
```

## Hooks

| Hook             | Description                                                 |
| ---------------- | ----------------------------------------------------------- |
| `OnRegister`     | Called after successful registration with subscription info |
| `OnMessage`      | Called when a push notification is received and decrypted   |
| `OnConnected`    | Called when MCS connection is established                   |
| `OnDisconnected` | Called when MCS connection is lost                          |
| `OnError`        | Called when an error occurs during operation                |

## API

### Types

```go
// SubscriptionInfo contains the Web Push subscription details
type SubscriptionInfo struct {
    Endpoint string // FCM push endpoint URL
    P256dh   string // ECDH public key (base64url)
    Auth     string // Auth secret (base64url)
}

// Message represents a decrypted push notification
type Message struct {
    PersistentID string            // Unique message ID
    Payload      []byte            // Decrypted content
    AppData      map[string]string // Message metadata
}
```

### Client Methods

```go
// Create a new client
func NewClient(config *Config, opts ...Option) (*Client, error)

// Register for push notifications
func (c *Client) Register(ctx context.Context) (*SubscriptionInfo, error)

// Listen for notifications (blocks)
func (c *Client) Listen(ctx context.Context) error

// Register (if needed) and listen
func (c *Client) Run(ctx context.Context) error

// Get current credentials
func (c *Client) Credentials() *Credentials

// Set credentials directly
func (c *Client) SetCredentials(creds *Credentials) error

// Save credentials to file
func (c *Client) SaveCredentials(path string) error

// Get unacknowledged message IDs
func (c *Client) PersistentIDs() []string

// Clear persistent IDs
func (c *Client) ClearPersistentIDs() error

// Close the client
func (c *Client) Close() error
```

## License

MIT
