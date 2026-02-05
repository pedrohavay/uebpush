// Package uebpush provides a Go library for receiving Web Push notifications
// via Google Cloud Messaging (GCM) / Firebase Cloud Messaging (FCM).
package uebpush

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/pedrohavay/uebpush/credentials"
	"github.com/pedrohavay/uebpush/crypto"
	"github.com/pedrohavay/uebpush/internal/checkin"
	"github.com/pedrohavay/uebpush/internal/gcmregister"
	"github.com/pedrohavay/uebpush/internal/mcs"
	pb "github.com/pedrohavay/uebpush/proto"
)

// Client is a Web Push client that can register for push notifications
// and listen for incoming messages.
type Client struct {
	config *Config
	hooks  Hooks
	creds  *credentials.Credentials

	// Storage options
	credsFromOption      bool
	disableFileStorage   bool
	initialPersistentIDs []string
	persistentIDsLoader  PersistentIDsLoader
	persistentIDsSaver   PersistentIDsSaver

	mu         sync.RWMutex
	mcsClient  *mcs.Client
	keyPair    *crypto.KeyPair
	authSecret []byte
}

// NewClient creates a new Web Push client with the given configuration.
// If credentials are not provided via WithCredentials, attempts to load from file.
func NewClient(config *Config, opts ...Option) (*Client, error) {
	if config == nil {
		return nil, fmt.Errorf("config is required")
	}

	c := &Client{
		config: config,
	}

	// Apply options first (so we know if credentials were provided)
	for _, opt := range opts {
		opt(c)
	}

	// Set defaults only if file storage is not disabled
	if !c.disableFileStorage {
		if config.CredentialsFile == "" {
			config.CredentialsFile = defaultCredentialsFile
		}
		if config.PersistentIDsFile == "" {
			config.PersistentIDsFile = defaultPersistentIDsFile
		}
	}

	// Try to load existing credentials from file only if:
	// - Credentials were not provided via option
	// - File storage is not disabled
	// - CredentialsFile path is set
	if !c.credsFromOption && !c.disableFileStorage && config.CredentialsFile != "" {
		if creds, err := credentials.Load(config.CredentialsFile); err == nil {
			c.creds = creds
		}
	}

	// Reconstruct key pair from credentials if available
	if c.creds != nil {
		privKeyBytes, err := crypto.DecodeBase64URL(c.creds.Keys.PrivateKey)
		if err == nil {
			c.keyPair, _ = crypto.PrivateKeyFromBytes(privKeyBytes)
		}
		authSecret, err := crypto.DecodeBase64URL(c.creds.Keys.AuthSecret)
		if err == nil {
			c.authSecret = authSecret
		}
	}

	return c, nil
}

// Register performs device registration with GCM/FCM to obtain push credentials.
// Returns subscription info that can be sent to a push server.
func (c *Client) Register(ctx context.Context) (*SubscriptionInfo, error) {
	if c.config.Origin == "" {
		return nil, fmt.Errorf("origin is required for registration")
	}
	if c.config.VAPIDKey == "" {
		return nil, fmt.Errorf("VAPID key is required for registration")
	}

	// Step 1: Device checkin
	checkinResult, err := checkin.Checkin()
	if err != nil {
		return nil, fmt.Errorf("checkin: %w", err)
	}

	// Step 2: Generate ECDH key pair + auth secret + instance ID
	keyPair, err := crypto.GenerateKeyPair()
	if err != nil {
		return nil, fmt.Errorf("generate key pair: %w", err)
	}

	authSecret, err := crypto.GenerateAuthSecret()
	if err != nil {
		return nil, fmt.Errorf("generate auth secret: %w", err)
	}

	instanceIDBytes, err := crypto.GenerateInstanceID()
	if err != nil {
		return nil, fmt.Errorf("generate instance ID: %w", err)
	}
	instanceID := crypto.EncodeBase64URL(instanceIDBytes)

	// Step 3: Register with FCM
	pubKeyB64 := crypto.EncodeBase64URL(keyPair.PublicKey.Bytes())
	authSecretB64 := crypto.EncodeBase64URL(authSecret)

	regResult, err := gcmregister.Register(
		checkinResult.AndroidID,
		checkinResult.SecurityToken,
		instanceID,
		c.config.Origin,
		c.config.VAPIDKey,
		pubKeyB64,
		authSecretB64,
	)
	if err != nil {
		return nil, fmt.Errorf("FCM registration: %w", err)
	}

	// Step 4: Store credentials
	appID := fmt.Sprintf("wp:%s#%s", c.config.Origin, instanceID)

	creds := &credentials.Credentials{
		GCM: credentials.GCM{
			AndroidID:     checkinResult.AndroidID,
			SecurityToken: checkinResult.SecurityToken,
		},
		FCM: credentials.FCM{
			Token:    regResult.Token,
			Endpoint: regResult.Endpoint,
		},
		Keys: credentials.Keys{
			PrivateKey: crypto.EncodeBase64URL(keyPair.PrivateKey.Bytes()),
			PublicKey:  pubKeyB64,
			AuthSecret: authSecretB64,
		},
		InstanceID: instanceID,
		AppID:      appID,
	}

	c.mu.Lock()
	c.creds = creds
	c.keyPair = keyPair
	c.authSecret = authSecret
	c.mu.Unlock()

	// Save credentials to file only if file storage is enabled
	if !c.disableFileStorage && c.config.CredentialsFile != "" {
		if err := credentials.Save(c.config.CredentialsFile, creds); err != nil {
			if c.hooks.OnError != nil {
				c.hooks.OnError(fmt.Errorf("save credentials: %w", err))
			}
		}
	}

	info := &SubscriptionInfo{
		Endpoint: regResult.Endpoint,
		P256dh:   pubKeyB64,
		Auth:     authSecretB64,
	}

	// Invoke OnRegister hook
	if c.hooks.OnRegister != nil {
		c.hooks.OnRegister(info)
	}

	return info, nil
}

// Listen connects to MCS and listens for push notifications.
// This method blocks until the context is cancelled.
// Credentials must be available (either loaded, from Register, or via WithCredentials).
func (c *Client) Listen(ctx context.Context) error {
	c.mu.RLock()
	creds := c.creds
	keyPair := c.keyPair
	authSecret := c.authSecret
	c.mu.RUnlock()

	if creds == nil {
		return fmt.Errorf("no credentials available; call Register first, use WithCredentials, or ensure credentials file exists")
	}

	// Reconstruct key pair if not already done
	if keyPair == nil {
		privKeyBytes, err := crypto.DecodeBase64URL(creds.Keys.PrivateKey)
		if err != nil {
			return fmt.Errorf("decode private key: %w", err)
		}
		keyPair, err = crypto.PrivateKeyFromBytes(privKeyBytes)
		if err != nil {
			return fmt.Errorf("reconstruct private key: %w", err)
		}
		c.mu.Lock()
		c.keyPair = keyPair
		c.mu.Unlock()
	}

	if authSecret == nil {
		var err error
		authSecret, err = crypto.DecodeBase64URL(creds.Keys.AuthSecret)
		if err != nil {
			return fmt.Errorf("decode auth secret: %w", err)
		}
		c.mu.Lock()
		c.authSecret = authSecret
		c.mu.Unlock()
	}

	// Determine persistent IDs file path (empty if disabled)
	persistentIDsFile := ""
	if !c.disableFileStorage {
		persistentIDsFile = c.config.PersistentIDsFile
	}

	// Create MCS client
	mcsClient := &mcs.Client{
		AndroidID:            creds.GCM.AndroidID,
		SecurityToken:        creds.GCM.SecurityToken,
		PersistentIDsFile:    persistentIDsFile,
		InitialPersistentIDs: c.initialPersistentIDs,
		OnConnected:          c.hooks.OnConnected,
		OnDisconnected:       c.hooks.OnDisconnected,
		OnMessage: func(msg *pb.DataMessageStanza) {
			c.handleMessage(msg, keyPair, authSecret)
		},
	}

	// Set custom handlers if provided
	if c.persistentIDsLoader != nil {
		mcsClient.LoadPersistentIDs = mcs.PersistentIDsLoader(c.persistentIDsLoader)
	}
	if c.persistentIDsSaver != nil {
		mcsClient.SavePersistentIDs = mcs.PersistentIDsSaver(c.persistentIDsSaver)
	}

	c.mu.Lock()
	c.mcsClient = mcsClient
	c.mu.Unlock()

	return mcsClient.Connect(ctx)
}

// Run performs registration (if needed) and starts listening for notifications.
// This is a convenience method that combines Register and Listen.
func (c *Client) Run(ctx context.Context) error {
	c.mu.RLock()
	hasCreds := c.creds != nil
	c.mu.RUnlock()

	if !hasCreds {
		if _, err := c.Register(ctx); err != nil {
			return fmt.Errorf("register: %w", err)
		}
	}

	return c.Listen(ctx)
}

// Credentials returns the current credentials, or nil if not registered.
func (c *Client) Credentials() *credentials.Credentials {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.creds
}

// SetCredentials sets the credentials directly.
func (c *Client) SetCredentials(creds *credentials.Credentials) error {
	if creds == nil {
		return fmt.Errorf("credentials cannot be nil")
	}

	// Reconstruct key pair
	privKeyBytes, err := crypto.DecodeBase64URL(creds.Keys.PrivateKey)
	if err != nil {
		return fmt.Errorf("decode private key: %w", err)
	}
	keyPair, err := crypto.PrivateKeyFromBytes(privKeyBytes)
	if err != nil {
		return fmt.Errorf("reconstruct private key: %w", err)
	}

	authSecret, err := crypto.DecodeBase64URL(creds.Keys.AuthSecret)
	if err != nil {
		return fmt.Errorf("decode auth secret: %w", err)
	}

	c.mu.Lock()
	c.creds = creds
	c.keyPair = keyPair
	c.authSecret = authSecret
	c.mu.Unlock()

	return nil
}

// SaveCredentials saves the current credentials to the specified path.
func (c *Client) SaveCredentials(path string) error {
	c.mu.RLock()
	creds := c.creds
	c.mu.RUnlock()

	if creds == nil {
		return fmt.Errorf("no credentials to save")
	}

	return credentials.Save(path, creds)
}

// PersistentIDs returns the list of unacknowledged message IDs.
// If a custom loader was provided, it will be used. Otherwise, reads from file.
func (c *Client) PersistentIDs() []string {
	// If MCS client is active, get from there
	c.mu.RLock()
	mcsClient := c.mcsClient
	c.mu.RUnlock()

	if mcsClient != nil {
		return mcsClient.GetPersistentIDs()
	}

	// Try custom loader
	if c.persistentIDsLoader != nil {
		ids, err := c.persistentIDsLoader()
		if err != nil {
			return nil
		}
		return ids
	}

	// Fall back to file
	if c.disableFileStorage || c.config.PersistentIDsFile == "" {
		return nil
	}

	data, err := os.ReadFile(c.config.PersistentIDsFile)
	if err != nil {
		return nil
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil {
		return nil
	}
	return ids
}

// ClearPersistentIDs removes all stored persistent IDs.
func (c *Client) ClearPersistentIDs() error {
	// If custom saver, save empty slice
	if c.persistentIDsSaver != nil {
		return c.persistentIDsSaver([]string{})
	}

	// Fall back to file
	if c.disableFileStorage || c.config.PersistentIDsFile == "" {
		return nil
	}

	return os.WriteFile(c.config.PersistentIDsFile, []byte("[]"), 0600)
}

// Close gracefully shuts down the client.
func (c *Client) Close() error {
	// Currently no explicit cleanup needed; the context cancellation
	// in Listen will handle the MCS connection shutdown.
	return nil
}

// handleMessage processes an incoming MCS message and invokes the OnMessage hook.
func (c *Client) handleMessage(msg *pb.DataMessageStanza, keyPair *crypto.KeyPair, authSecret []byte) {
	// Collect AppData into a map
	appData := make(map[string]string)
	for _, ad := range msg.GetAppData() {
		appData[ad.GetKey()] = ad.GetValue()
	}

	rawData := msg.GetRawData()
	if len(rawData) == 0 {
		// No payload to decrypt
		if c.hooks.OnMessage != nil {
			c.hooks.OnMessage(&Message{
				PersistentID: msg.GetPersistentId(),
				Payload:      nil,
				AppData:      appData,
			})
		}
		return
	}

	var plaintext []byte
	var err error

	encoding := appData["content-encoding"]
	switch encoding {
	case "aesgcm":
		// Older scheme: salt and server DH key come from headers
		saltB64 := extractParam(appData["encryption"], "salt")
		dhB64 := extractParam(appData["crypto-key"], "dh")

		if saltB64 == "" || dhB64 == "" {
			if c.hooks.OnError != nil {
				c.hooks.OnError(fmt.Errorf("aesgcm: missing salt or dh in headers"))
			}
			return
		}

		salt, decErr := crypto.DecodeBase64URL(saltB64)
		if decErr != nil {
			if c.hooks.OnError != nil {
				c.hooks.OnError(fmt.Errorf("aesgcm: decode salt: %w", decErr))
			}
			return
		}
		serverPub, decErr := crypto.DecodeBase64URL(dhB64)
		if decErr != nil {
			if c.hooks.OnError != nil {
				c.hooks.OnError(fmt.Errorf("aesgcm: decode dh: %w", decErr))
			}
			return
		}

		plaintext, err = crypto.DecryptAESGCM(rawData, salt, serverPub, keyPair.PrivateKey, authSecret)

	default:
		// aes128gcm (RFC 8291): everything is in the payload
		plaintext, err = crypto.DecryptMessage(rawData, keyPair.PrivateKey, authSecret)
	}

	if err != nil {
		if c.hooks.OnError != nil {
			c.hooks.OnError(fmt.Errorf("decrypt: %w", err))
		}
		return
	}

	if c.hooks.OnMessage != nil {
		c.hooks.OnMessage(&Message{
			PersistentID: msg.GetPersistentId(),
			Payload:      plaintext,
			AppData:      appData,
		})
	}
}

// extractParam parses a header value like "; salt=abc;dh=xyz" and returns
// the value for the given key.
func extractParam(header, key string) string {
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		k, v, ok := strings.Cut(part, "=")
		if ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
