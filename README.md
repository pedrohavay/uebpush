# uebpush

A Go library and CLI for receiving Web Push notifications via GCM/FCM.

This project is a Golang implementation based entirely on [Chromium's GCM (Google Cloud Messaging)](https://source.chromium.org/chromium/chromium/src/+/main:google_apis/gcm/). It reproduces the browser's Web Push registration and message receiving process, allowing you to receive browser push notifications on a server or any Go application.

## How it works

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

The CLI provides two commands: `register` to create a new push subscription, and `listen` to receive notifications.

#### Register a new subscription

```bash
uebpush register -origin https://example.com -vapid <VAPID_PUBLIC_KEY>
```

**Flags:**

| Flag | Required | Default | Description |
|------|----------|---------|-------------|
| `-origin` | Yes | - | The origin URL of the web application (e.g., `https://example.com`) |
| `-vapid` | Yes | - | The VAPID public key from the push service (base64url encoded) |
| `-out` | No | `credentials.json` | Output file path for the generated credentials |

**What happens:**

1. Performs a device checkin with Google's servers
2. Generates ECDH P-256 keys for message encryption
3. Registers with FCM to obtain a push endpoint
4. Saves all credentials to the output file

**Output example:**

```
Subscription info:
  endpoint:  https://fcm.googleapis.com/fcm/send/...
  p256dh:    BNx5...
  auth:      abc123...
```

Use these values to subscribe to push notifications on the target website.

#### Listen for notifications

```bash
uebpush listen
```

**Flags:**

| Flag | Default | Description |
|------|---------|-------------|
| `-creds` | `credentials.json` | Path to credentials file |
| `-ids` | `persistent_ids.json` | Path to persistent IDs file (tracks unacknowledged messages) |

The listener maintains a persistent connection and automatically:
- Reconnects on disconnection with exponential backoff
- Sends heartbeat pings to keep the connection alive
- Acknowledges received messages to prevent duplicates

---

### Library

The library provides a programmatic API with hooks for handling events.

#### Basic Usage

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
    // Create configuration with origin and VAPID key
    config := uebpush.NewConfig("https://example.com", "BPxH...")

    // Create client with event hooks
    client, err := uebpush.NewClient(config,
        uebpush.WithOnMessage(func(msg *uebpush.Message) {
            fmt.Printf("Received: %s\n", string(msg.Payload))
        }),
        uebpush.WithOnConnected(func() {
            log.Println("Connected to MCS!")
        }),
        uebpush.WithOnError(func(err error) {
            log.Printf("Error: %v", err)
        }),
    )
    if err != nil {
        log.Fatal(err)
    }

    // Setup graceful shutdown
    ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer stop()

    // Run will register (if needed) and start listening
    if err := client.Run(ctx); err != nil && ctx.Err() == nil {
        log.Fatal(err)
    }
}
```

#### Separate Registration and Listening

If you need more control, you can separate the registration and listening steps:

```go
// First, register to get subscription info
info, err := client.Register(ctx)
if err != nil {
    log.Fatal(err)
}

fmt.Printf("Send this to your push server:\n")
fmt.Printf("  Endpoint: %s\n", info.Endpoint)
fmt.Printf("  P256dh:   %s\n", info.P256dh)
fmt.Printf("  Auth:     %s\n", info.Auth)

// Later, start listening for notifications
if err := client.Listen(ctx); err != nil {
    log.Fatal(err)
}
```

#### Custom Storage (Database, Redis, etc.)

By default, uebpush stores credentials and persistent IDs in JSON files. You can provide your own storage backend:

```go
// Load credentials from your database
creds := loadCredentialsFromDB()

client, err := uebpush.NewClient(config,
    // Provide credentials directly (skips file loading)
    uebpush.WithCredentials(creds),

    // Disable all file-based storage
    uebpush.WithDisableFileStorage(),

    // Custom persistent IDs handlers
    uebpush.WithPersistentIDsLoader(func() ([]string, error) {
        return redis.LRange("push:persistent_ids", 0, -1)
    }),
    uebpush.WithPersistentIDsSaver(func(ids []string) error {
        return redis.Set("push:persistent_ids", ids)
    }),

    uebpush.WithOnMessage(func(msg *uebpush.Message) {
        processNotification(msg)
    }),
)
```

**Available storage options:**

| Option | Description |
|--------|-------------|
| `WithCredentials(creds)` | Provide credentials directly, bypassing file loading |
| `WithPersistentIDs(ids)` | Provide initial persistent IDs directly |
| `WithPersistentIDsLoader(fn)` | Custom function to load persistent IDs |
| `WithPersistentIDsSaver(fn)` | Custom function to save persistent IDs |
| `WithDisableFileStorage()` | Disable all automatic file operations |

#### Using Environment Variables

Example loading credentials from environment:

```go
import (
    "encoding/json"
    "os"

    "github.com/pedrohavay/uebpush"
    "github.com/pedrohavay/uebpush/credentials"
)

func main() {
    // Load credentials from environment variable
    var creds credentials.Credentials
    if err := json.Unmarshal([]byte(os.Getenv("PUSH_CREDENTIALS")), &creds); err != nil {
        log.Fatal(err)
    }

    config := &uebpush.Config{} // No file paths needed

    client, err := uebpush.NewClient(config,
        uebpush.WithCredentials(&creds),
        uebpush.WithDisableFileStorage(),
        uebpush.WithOnMessage(handleMessage),
    )
    // ...
}
```

#### Full Example with All Hooks

```go
client, err := uebpush.NewClient(config,
    // Called after successful registration
    uebpush.WithOnRegister(func(info *uebpush.SubscriptionInfo) {
        log.Printf("Registered! Endpoint: %s", info.Endpoint)
        // Save subscription info to your server
        saveSubscription(info)
    }),

    // Called when a push notification is received
    uebpush.WithOnMessage(func(msg *uebpush.Message) {
        log.Printf("Message ID: %s", msg.PersistentID)
        log.Printf("Payload: %s", string(msg.Payload))
        // msg.AppData contains additional metadata
    }),

    // Called when connected to MCS
    uebpush.WithOnConnected(func() {
        log.Println("Connected and ready to receive notifications")
    }),

    // Called when connection is lost (will auto-reconnect)
    uebpush.WithOnDisconnected(func(err error) {
        log.Printf("Disconnected: %v (reconnecting...)", err)
    }),

    // Called on any error during operation
    uebpush.WithOnError(func(err error) {
        log.Printf("Error: %v", err)
    }),
)
```

---

## Configuration

### Config struct

```go
type Config struct {
    // Origin is the web push origin URL (e.g., "https://example.com")
    // Required for registration
    Origin string

    // VAPIDKey is the VAPID public key (base64url encoded)
    // Required for registration
    VAPIDKey string

    // CredentialsFile is the path to store/load credentials
    // Default: "credentials.json"
    CredentialsFile string

    // PersistentIDsFile is the path to store unacknowledged message IDs
    // Default: "persistent_ids.json"
    PersistentIDsFile string
}
```

### Helper function

```go
// Creates config with defaults
config := uebpush.NewConfig("https://example.com", "VAPID_KEY")

// Or create manually for more control
config := &uebpush.Config{
    Origin:            "https://example.com",
    VAPIDKey:          "VAPID_KEY",
    CredentialsFile:   "/path/to/creds.json",
    PersistentIDsFile: "/path/to/ids.json",
}
```

---

## Hooks

| Hook | Type | Description |
|------|------|-------------|
| `OnRegister` | `func(*SubscriptionInfo)` | Called after successful registration |
| `OnMessage` | `func(*Message)` | Called when a notification is received and decrypted |
| `OnConnected` | `func()` | Called when MCS connection is established |
| `OnDisconnected` | `func(error)` | Called when MCS connection is lost |
| `OnError` | `func(error)` | Called when an error occurs |

---

## Types

### SubscriptionInfo

Returned after registration. Send these values to your push server:

```go
type SubscriptionInfo struct {
    Endpoint string // FCM push endpoint URL
    P256dh   string // Client public key (base64url)
    Auth     string // Auth secret (base64url)
}
```

### Message

Received when a push notification arrives:

```go
type Message struct {
    PersistentID string            // Unique message ID from GCM
    Payload      []byte            // Decrypted message content
    AppData      map[string]string // Additional metadata from headers
}
```

### Credentials

The full credentials structure (can be serialized to JSON):

```go
type Credentials struct {
    GCM struct {
        AndroidID     uint64 `json:"android_id"`
        SecurityToken uint64 `json:"security_token"`
    } `json:"gcm"`
    FCM struct {
        Token    string `json:"token"`
        Endpoint string `json:"endpoint"`
    } `json:"fcm"`
    Keys struct {
        PrivateKey string `json:"private_key"`
        PublicKey  string `json:"public_key"`
        AuthSecret string `json:"auth_secret"`
    } `json:"keys"`
    InstanceID string `json:"instance_id"`
    AppID      string `json:"app_id"`
}
```

---

## Client Methods

```go
// Create a new client
func NewClient(config *Config, opts ...Option) (*Client, error)

// Register for push notifications (generates new credentials)
func (c *Client) Register(ctx context.Context) (*SubscriptionInfo, error)

// Listen for notifications (blocks until context is cancelled)
func (c *Client) Listen(ctx context.Context) error

// Convenience: Register if needed, then Listen
func (c *Client) Run(ctx context.Context) error

// Get current credentials
func (c *Client) Credentials() *credentials.Credentials

// Set credentials programmatically
func (c *Client) SetCredentials(creds *credentials.Credentials) error

// Save credentials to a specific path
func (c *Client) SaveCredentials(path string) error

// Get list of unacknowledged message IDs
func (c *Client) PersistentIDs() []string

// Clear all persistent IDs
func (c *Client) ClearPersistentIDs() error

// Close the client
func (c *Client) Close() error
```

---

## License

MIT
