package checkin

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"

	pb "github.com/pedrohavay/uebpush/proto"

	"google.golang.org/protobuf/proto"
)

const checkinURL = "https://android.clients.google.com/checkin"

type CheckinResult struct {
	AndroidID     uint64
	SecurityToken uint64
}

// Checkin performs a device checkin with the GCM server to obtain android_id and security_token.
func Checkin() (*CheckinResult, error) {
	chromeVersion := "131.0.6778.86"
	platform := pb.ChromeBuildProto_PLATFORM_LINUX.Enum()
	channel := pb.ChromeBuildProto_CHANNEL_STABLE.Enum()
	deviceType := pb.DeviceType_DEVICE_CHROME_BROWSER.Enum()

	req := &pb.AndroidCheckinRequest{
		UserSerialNumber: proto.Int32(0),
		Version:          proto.Int32(3),
		Checkin: &pb.AndroidCheckinProto{
			Type: deviceType,
			ChromeBuild: &pb.ChromeBuildProto{
				Platform:      platform,
				ChromeVersion: proto.String(chromeVersion),
				Channel:       channel,
			},
		},
	}

	body, err := proto.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal checkin request: %w", err)
	}

	httpReq, err := http.NewRequest("POST", checkinURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create http request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/x-protobuf")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("checkin request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("checkin failed with status %d: %s", resp.StatusCode, string(respBody))
	}

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read checkin response: %w", err)
	}

	var checkinResp pb.AndroidCheckinResponse
	if err := proto.Unmarshal(respBody, &checkinResp); err != nil {
		return nil, fmt.Errorf("unmarshal checkin response: %w", err)
	}

	androidID := checkinResp.GetAndroidId()
	securityToken := checkinResp.GetSecurityToken()

	if androidID == 0 || securityToken == 0 {
		return nil, errors.New("checkin returned zero android_id or security_token")
	}

	return &CheckinResult{
		AndroidID:     androidID,
		SecurityToken: securityToken,
	}, nil
}

