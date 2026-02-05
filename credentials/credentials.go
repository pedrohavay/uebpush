package credentials

import (
	"encoding/json"
	"os"
)

type GCM struct {
	AndroidID     uint64 `json:"android_id"`
	SecurityToken uint64 `json:"security_token"`
}

type FCM struct {
	Token    string `json:"token"`
	Endpoint string `json:"endpoint"`
}

type Keys struct {
	PrivateKey string `json:"private_key"`
	PublicKey  string `json:"public_key"`
	AuthSecret string `json:"auth_secret"`
}

type Credentials struct {
	GCM        GCM    `json:"gcm"`
	FCM        FCM    `json:"fcm"`
	Keys       Keys   `json:"keys"`
	InstanceID string `json:"instance_id"`
	AppID      string `json:"app_id"`
}

func Save(path string, creds *Credentials) error {
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func Load(path string) (*Credentials, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var creds Credentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, err
	}
	return &creds, nil
}
