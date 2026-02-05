package uebpush

const (
	defaultCredentialsFile   = "credentials.json"
	defaultPersistentIDsFile = "persistent_ids.json"
)

// Config holds the configuration for the Web Push client.
type Config struct {
	// Origin is the web push origin URL (e.g., "https://example.com").
	// Required for registration.
	Origin string

	// VAPIDKey is the VAPID public key from the push service (base64url encoded).
	// Required for registration.
	VAPIDKey string

	// CredentialsFile is the path to store/load credentials.
	// Defaults to "credentials.json".
	CredentialsFile string

	// PersistentIDsFile is the path to store unacknowledged message IDs.
	// Defaults to "persistent_ids.json".
	PersistentIDsFile string
}

// NewConfig creates a new Config with the given origin and VAPID key.
// Uses default paths for credentials and persistent IDs files.
func NewConfig(origin, vapidKey string) *Config {
	return &Config{
		Origin:            origin,
		VAPIDKey:          vapidKey,
		CredentialsFile:   defaultCredentialsFile,
		PersistentIDsFile: defaultPersistentIDsFile,
	}
}
