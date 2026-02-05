package mcs

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"sync"
	"time"

	pb "github.com/pedrohavay/uebpush/proto"

	"google.golang.org/protobuf/proto"
)

const (
	mcsHost           = "mtalk.google.com:5228"
	maxUnackedMsgs    = 10
	initialBackoff    = 15 * time.Second
	maxBackoff        = 5 * time.Minute
	readTimeout       = 4 * time.Minute
	heartbeatInterval = 3 * time.Minute
)

// OnMessageFunc is the callback invoked when a DataMessageStanza is received.
type OnMessageFunc func(msg *pb.DataMessageStanza)

// PersistentIDsLoader is a function that loads persistent IDs from custom storage.
type PersistentIDsLoader func() ([]string, error)

// PersistentIDsSaver is a function that saves persistent IDs to custom storage.
type PersistentIDsSaver func(ids []string) error

// Client manages the MCS connection for receiving push notifications.
type Client struct {
	AndroidID     uint64
	SecurityToken uint64
	OnMessage     OnMessageFunc

	// Connection lifecycle hooks
	OnConnected    func()      // Called when connection is established and login succeeds
	OnDisconnected func(error) // Called when connection is lost

	// PersistentIDsFile is the path to persist unacked IDs across restarts.
	// If empty and no custom handlers are set, IDs are only kept in memory.
	PersistentIDsFile string

	// Custom persistent IDs handlers (take precedence over PersistentIDsFile)
	LoadPersistentIDs PersistentIDsLoader
	SavePersistentIDs PersistentIDsSaver

	// InitialPersistentIDs can be set to provide initial IDs without loading from file/handler
	InitialPersistentIDs []string

	mu         sync.Mutex
	unackedIDs []string
	conn       net.Conn
	writer     *bufio.Writer
}

// Connect establishes a TLS connection to MCS and runs the read loop.
// It reconnects automatically on errors. Blocks until ctx is cancelled.
func (c *Client) Connect(ctx context.Context) error {
	c.loadPersistentIDs()
	backoff := initialBackoff

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		err := c.connectAndRun(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Invoke OnDisconnected hook
		if c.OnDisconnected != nil {
			c.OnDisconnected(err)
		}

		log.Printf("MCS connection lost: %v, reconnecting in %v", err, backoff)

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}

		backoff = time.Duration(math.Min(float64(backoff)*2, float64(maxBackoff)))
	}
}

func (c *Client) connectAndRun(ctx context.Context) error {
	dialer := &tls.Dialer{
		Config: &tls.Config{},
	}

	conn, err := dialer.DialContext(ctx, "tcp", mcsHost)
	if err != nil {
		return fmt.Errorf("TLS dial: %w", err)
	}
	defer conn.Close()

	c.mu.Lock()
	c.conn = conn
	c.writer = bufio.NewWriter(conn)
	c.mu.Unlock()

	// Send login request
	if err := c.sendLogin(); err != nil {
		return fmt.Errorf("login: %w", err)
	}

	// Set read deadline for login response
	conn.SetReadDeadline(time.Now().Add(readTimeout))

	reader := bufio.NewReader(conn)

	// Read LoginResponse (first message includes version byte)
	tag, msg, err := ReadMessage(reader, true)
	if err != nil {
		return fmt.Errorf("read login response: %w", err)
	}

	if tag != TagLoginResponse {
		return fmt.Errorf("expected LoginResponse (tag %d), got tag %d", TagLoginResponse, tag)
	}

	loginResp := msg.(*pb.LoginResponse)
	if loginResp.Error != nil {
		return fmt.Errorf("login error: %s", loginResp.Error.GetMessage())
	}

	log.Printf("MCS login successful (id=%s)", loginResp.GetId())

	// Invoke OnConnected hook after successful login
	if c.OnConnected != nil {
		c.OnConnected()
	}

	// Start heartbeat sender — sends HeartbeatPing every 3 minutes
	// to keep the connection alive. Stops when ctx is cancelled or
	// the connection is closed (sendMessage will fail).
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := c.sendMessage(TagHeartbeatPing, &pb.HeartbeatPing{}); err != nil {
					log.Printf("Failed to send heartbeat ping: %v", err)
					return
				}
				log.Println("Sent HeartbeatPing")
			}
		}
	}()

	// Read loop — when this returns, conn.Close() (deferred above)
	// will cause the heartbeat goroutine to exit on its next send.
	return c.readLoop(ctx, reader, conn)
}

func (c *Client) sendLogin() error {
	androidIDStr := fmt.Sprintf("%d", c.AndroidID)
	securityTokenStr := fmt.Sprintf("%d", c.SecurityToken)
	hexID := fmt.Sprintf("android-%x", c.AndroidID)

	c.mu.Lock()
	persistentIDs := make([]string, len(c.unackedIDs))
	copy(persistentIDs, c.unackedIDs)
	c.mu.Unlock()

	loginReq := &pb.LoginRequest{
		Id:                   proto.String("chrome-131.0.6778.86"),
		Domain:               proto.String("mcs.android.com"),
		User:                 &androidIDStr,
		Resource:             &androidIDStr,
		AuthToken:            &securityTokenStr,
		DeviceId:             &hexID,
		NetworkType:          proto.Int32(1),
		UseRmq2:              proto.Bool(true),
		AuthService:          pb.LoginRequest_ANDROID_ID.Enum(),
		AdaptiveHeartbeat:    proto.Bool(false),
		ReceivedPersistentId: persistentIDs,
		Setting: []*pb.Setting{
			{Name: proto.String("new_vc"), Value: proto.String("1")},
		},
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := WriteLogin(c.writer, loginReq); err != nil {
		return err
	}
	return c.writer.Flush()
}

func (c *Client) readLoop(ctx context.Context, reader *bufio.Reader, conn net.Conn) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Reset read deadline before each read — if nothing arrives
		// within readTimeout, the connection is considered dead.
		conn.SetReadDeadline(time.Now().Add(readTimeout))

		tag, msg, err := ReadMessage(reader, false)
		if err != nil {
			return fmt.Errorf("read message: %w", err)
		}

		switch tag {
		case TagHeartbeatPing:
			log.Println("Received HeartbeatPing, sending HeartbeatAck")
			if err := c.sendMessage(TagHeartbeatAck, &pb.HeartbeatAck{}); err != nil {
				return fmt.Errorf("send heartbeat ack: %w", err)
			}

		case TagHeartbeatAck:
			log.Println("Received HeartbeatAck")

		case TagDataMessageStanza:
			dataMsg := msg.(*pb.DataMessageStanza)
			persistentID := dataMsg.GetPersistentId()

			if persistentID != "" {
				c.mu.Lock()
				c.unackedIDs = append(c.unackedIDs, persistentID)
				needAck := len(c.unackedIDs) >= maxUnackedMsgs
				c.mu.Unlock()

				c.savePersistentIDs()

				if needAck {
					if err := c.sendSelectiveAck(); err != nil {
						return fmt.Errorf("send selective ack: %w", err)
					}
				}
			}

			if c.OnMessage != nil {
				c.OnMessage(dataMsg)
			}

		case TagIqStanza:
			iq := msg.(*pb.IqStanza)
			log.Printf("Received IqStanza (type=%v, id=%s)", iq.GetType(), iq.GetId())

		case TagClose:
			log.Println("Received Close from server")
			return fmt.Errorf("server sent Close")

		case TagLoginResponse:
			log.Println("Unexpected LoginResponse after handshake")

		default:
			log.Printf("Received unknown tag: %d", tag)
		}
	}
}

func (c *Client) sendMessage(tag uint8, msg proto.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := WriteMessage(c.writer, tag, msg); err != nil {
		return err
	}
	return c.writer.Flush()
}

func (c *Client) sendSelectiveAck() error {
	c.mu.Lock()
	ids := make([]string, len(c.unackedIDs))
	copy(ids, c.unackedIDs)
	c.unackedIDs = c.unackedIDs[:0]
	c.mu.Unlock()

	c.savePersistentIDs()

	ackData, err := proto.Marshal(&pb.SelectiveAck{Id: ids})
	if err != nil {
		return fmt.Errorf("marshal selective ack: %w", err)
	}

	iq := &pb.IqStanza{
		Type: pb.IqStanza_SET.Enum(),
		Id:   proto.String(""),
		Extension: &pb.Extension{
			Id:   proto.Int32(ExtensionSelectiveAck),
			Data: ackData,
		},
	}

	log.Printf("Sending SelectiveAck for %d messages", len(ids))
	return c.sendMessage(TagIqStanza, iq)
}

// loadPersistentIDs loads unacked IDs on startup.
// Priority: InitialPersistentIDs > LoadPersistentIDs handler > PersistentIDsFile
func (c *Client) loadPersistentIDs() {
	// If initial IDs were provided directly, use them
	if len(c.InitialPersistentIDs) > 0 {
		c.mu.Lock()
		c.unackedIDs = make([]string, len(c.InitialPersistentIDs))
		copy(c.unackedIDs, c.InitialPersistentIDs)
		c.mu.Unlock()
		log.Printf("Loaded %d persistent IDs from initial values", len(c.InitialPersistentIDs))
		return
	}

	// Try custom loader if available
	if c.LoadPersistentIDs != nil {
		ids, err := c.LoadPersistentIDs()
		if err != nil {
			log.Printf("Warning: custom persistent IDs loader failed: %v", err)
			return
		}
		c.mu.Lock()
		c.unackedIDs = ids
		c.mu.Unlock()
		log.Printf("Loaded %d persistent IDs from custom loader", len(ids))
		return
	}

	// Fall back to file-based loading
	if c.PersistentIDsFile == "" {
		return
	}
	data, err := os.ReadFile(c.PersistentIDsFile)
	if err != nil {
		return // file doesn't exist yet, that's fine
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil {
		log.Printf("Warning: failed to parse persistent IDs file: %v", err)
		return
	}
	c.mu.Lock()
	c.unackedIDs = ids
	c.mu.Unlock()
	log.Printf("Loaded %d persistent IDs from %s", len(ids), c.PersistentIDsFile)
}

// savePersistentIDs writes the current unacked IDs.
// Priority: SavePersistentIDs handler > PersistentIDsFile
func (c *Client) savePersistentIDs() {
	c.mu.Lock()
	ids := make([]string, len(c.unackedIDs))
	copy(ids, c.unackedIDs)
	c.mu.Unlock()

	// Try custom saver if available
	if c.SavePersistentIDs != nil {
		if err := c.SavePersistentIDs(ids); err != nil {
			log.Printf("Warning: custom persistent IDs saver failed: %v", err)
		}
		return
	}

	// Fall back to file-based saving
	if c.PersistentIDsFile == "" {
		return
	}

	data, err := json.Marshal(ids)
	if err != nil {
		log.Printf("Warning: failed to marshal persistent IDs: %v", err)
		return
	}
	if err := os.WriteFile(c.PersistentIDsFile, data, 0600); err != nil {
		log.Printf("Warning: failed to save persistent IDs: %v", err)
	}
}

// GetPersistentIDs returns a copy of the current unacked IDs.
func (c *Client) GetPersistentIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make([]string, len(c.unackedIDs))
	copy(ids, c.unackedIDs)
	return ids
}
