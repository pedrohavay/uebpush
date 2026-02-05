package uebpush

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
