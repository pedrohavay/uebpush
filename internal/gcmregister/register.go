package gcmregister

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	gcmRegisterURL = "https://android.clients.google.com/c2dm/register3"

	gcmMaxRetries = 5
	gcmRetryDelay = 1 * time.Second
)

type RegisterResult struct {
	Token    string
	Endpoint string
}

// Register performs GCM registration to get a push token.
// The GCM token is used directly as the web push endpoint.
// origin should be the web push origin URL (e.g., "https://example.com").
func Register(androidID, securityToken uint64, instanceID, origin, vapidKey, publicKey, authSecret string) (*RegisterResult, error) {
	appID := fmt.Sprintf("wp:%s#%s", origin, instanceID)

	token, err := gcmRegister(androidID, securityToken, appID, vapidKey)
	if err != nil {
		return nil, fmt.Errorf("gcm register: %w", err)
	}

	endpoint := "https://fcm.googleapis.com/fcm/send/" + token

	return &RegisterResult{
		Token:    token,
		Endpoint: endpoint,
	}, nil
}

// gcmRegister registers with GCM to get a token.
// Uses minimal params matching push-receiver, with retry logic.
func gcmRegister(androidID, securityToken uint64, appID, vapidKey string) (string, error) {
	form := url.Values{
		"app":       {"org.chromium.linux"},
		"X-subtype": {appID},
		"device":    {fmt.Sprintf("%d", androidID)},
		"sender":    {vapidKey},
	}

	authHeader := fmt.Sprintf("AidLogin %d:%d", androidID, securityToken)
	encodedForm := form.Encode()

	var lastErr error
	for attempt := 0; attempt < gcmMaxRetries; attempt++ {
		if attempt > 0 {
			log.Printf("GCM register retry %d/%d...", attempt, gcmMaxRetries-1)
			time.Sleep(gcmRetryDelay)
		}

		req, err := http.NewRequest("POST", gcmRegisterURL, strings.NewReader(encodedForm))
		if err != nil {
			return "", fmt.Errorf("create request: %w", err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", authHeader)

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("request: %w", err)
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("read response: %w", err)
			continue
		}

		responseStr := string(body)

		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("status %d: %s", resp.StatusCode, responseStr)
			continue
		}

		// push-receiver retries if response contains "Error"
		if strings.Contains(responseStr, "Error") {
			lastErr = fmt.Errorf("server error: %s", responseStr)
			log.Printf("GCM register attempt %d failed: %s", attempt, responseStr)
			continue
		}

		// Parse token=<value>
		parts := strings.SplitN(responseStr, "=", 2)
		if len(parts) == 2 {
			return parts[1], nil
		}

		lastErr = fmt.Errorf("unexpected response format: %s", responseStr)
	}

	return "", fmt.Errorf("gcm register failed after %d attempts: %w", gcmMaxRetries, lastErr)
}
