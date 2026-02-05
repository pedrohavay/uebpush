package uebpush

import "github.com/pedrohavay/uebpush/credentials"

// Hooks contains callback functions for various client events.
type Hooks struct {
	// OnRegister is called after successful registration with subscription info
	OnRegister func(info *SubscriptionInfo)

	// OnMessage is called when a push notification is received and decrypted
	OnMessage func(msg *Message)

	// OnConnected is called when the MCS connection is established
	OnConnected func()

	// OnDisconnected is called when the MCS connection is lost
	OnDisconnected func(err error)

	// OnError is called when an error occurs during operation
	OnError func(err error)
}

// PersistentIDsLoader is a function that loads persistent IDs from custom storage.
type PersistentIDsLoader func() ([]string, error)

// PersistentIDsSaver is a function that saves persistent IDs to custom storage.
type PersistentIDsSaver func(ids []string) error

// Option configures a Client.
type Option func(*Client)

// WithOnRegister sets the OnRegister hook.
func WithOnRegister(fn func(*SubscriptionInfo)) Option {
	return func(c *Client) {
		c.hooks.OnRegister = fn
	}
}

// WithOnMessage sets the OnMessage hook.
func WithOnMessage(fn func(*Message)) Option {
	return func(c *Client) {
		c.hooks.OnMessage = fn
	}
}

// WithOnConnected sets the OnConnected hook.
func WithOnConnected(fn func()) Option {
	return func(c *Client) {
		c.hooks.OnConnected = fn
	}
}

// WithOnDisconnected sets the OnDisconnected hook.
func WithOnDisconnected(fn func(error)) Option {
	return func(c *Client) {
		c.hooks.OnDisconnected = fn
	}
}

// WithOnError sets the OnError hook.
func WithOnError(fn func(error)) Option {
	return func(c *Client) {
		c.hooks.OnError = fn
	}
}

// WithCredentials sets the credentials directly, bypassing file loading.
func WithCredentials(creds *credentials.Credentials) Option {
	return func(c *Client) {
		c.creds = creds
		c.credsFromOption = true
	}
}

// WithPersistentIDs sets the initial persistent IDs directly.
func WithPersistentIDs(ids []string) Option {
	return func(c *Client) {
		c.initialPersistentIDs = ids
	}
}

// WithPersistentIDsLoader sets a custom function to load persistent IDs.
// Takes precedence over file-based loading.
func WithPersistentIDsLoader(loader PersistentIDsLoader) Option {
	return func(c *Client) {
		c.persistentIDsLoader = loader
	}
}

// WithPersistentIDsSaver sets a custom function to save persistent IDs.
// Takes precedence over file-based saving.
func WithPersistentIDsSaver(saver PersistentIDsSaver) Option {
	return func(c *Client) {
		c.persistentIDsSaver = saver
	}
}

// WithDisableFileStorage disables automatic file-based storage for credentials
// and persistent IDs. Useful when providing custom storage handlers.
func WithDisableFileStorage() Option {
	return func(c *Client) {
		c.disableFileStorage = true
	}
}
