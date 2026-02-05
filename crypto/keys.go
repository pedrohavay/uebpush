package crypto

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"strings"
)

// KeyPair holds an ECDH P-256 key pair for Web Push.
type KeyPair struct {
	PrivateKey *ecdh.PrivateKey
	PublicKey  *ecdh.PublicKey
}

// GenerateKeyPair generates a new ECDH P-256 key pair.
func GenerateKeyPair() (*KeyPair, error) {
	privKey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &KeyPair{
		PrivateKey: privKey,
		PublicKey:  privKey.PublicKey(),
	}, nil
}

// PrivateKeyFromBytes reconstructs an ECDH P-256 private key from raw 32 bytes.
func PrivateKeyFromBytes(raw []byte) (*KeyPair, error) {
	privKey, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return nil, err
	}
	return &KeyPair{
		PrivateKey: privKey,
		PublicKey:  privKey.PublicKey(),
	}, nil
}

// GenerateAuthSecret generates a 16-byte random auth secret for Web Push.
func GenerateAuthSecret() ([]byte, error) {
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	return secret, nil
}

// GenerateInstanceID generates an 8-byte instance ID with first nibble set to 0x7 (Chrome convention).
func GenerateInstanceID() ([]byte, error) {
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	// Set the first nibble to 0x7 (Chrome convention)
	id[0] = (id[0] & 0x0F) | 0x70
	return id, nil
}

// EncodeBase64URL encodes bytes to base64url without padding.
func EncodeBase64URL(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// DecodeBase64URL decodes a base64url string without padding.
func DecodeBase64URL(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}
