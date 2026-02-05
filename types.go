package uebpush

// SubscriptionInfo contains the Web Push subscription details needed
// to send push notifications to this client.
type SubscriptionInfo struct {
	// Endpoint is the FCM push endpoint URL
	Endpoint string `json:"endpoint"`
	// P256dh is the client's ECDH public key (base64url encoded)
	P256dh string `json:"p256dh"`
	// Auth is the authentication secret (base64url encoded)
	Auth string `json:"auth"`
}

// Message represents a decrypted push notification message.
type Message struct {
	// PersistentID is the unique message identifier from GCM
	PersistentID string
	// Payload is the decrypted message content
	Payload []byte
	// AppData contains metadata from the push message headers
	AppData map[string]string
}
