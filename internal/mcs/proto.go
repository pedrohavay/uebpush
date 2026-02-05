package mcs

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"

	pb "github.com/pedrohavay/uebpush/proto"

	"google.golang.org/protobuf/proto"
)

const (
	TagHeartbeatPing     = 0
	TagHeartbeatAck      = 1
	TagLoginRequest      = 2
	TagLoginResponse     = 3
	TagClose             = 4
	TagIqStanza          = 7
	TagDataMessageStanza = 8

	ExtensionSelectiveAck = 12
	ExtensionStreamAck    = 13

	MCSVersion = 41 // 0x29
)

// tagNames maps tag numbers to human-readable names for logging.
var tagNames = map[uint8]string{
	TagHeartbeatPing:     "HeartbeatPing",
	TagHeartbeatAck:      "HeartbeatAck",
	TagLoginRequest:      "LoginRequest",
	TagLoginResponse:     "LoginResponse",
	TagClose:             "Close",
	TagIqStanza:          "IqStanza",
	TagDataMessageStanza: "DataMessageStanza",
}

func TagName(tag uint8) string {
	if name, ok := tagNames[tag]; ok {
		return name
	}
	return fmt.Sprintf("Unknown(%d)", tag)
}

// newMessageForTag returns a new proto.Message instance for the given MCS tag.
func newMessageForTag(tag uint8) (proto.Message, error) {
	switch tag {
	case TagHeartbeatPing:
		return &pb.HeartbeatPing{}, nil
	case TagHeartbeatAck:
		return &pb.HeartbeatAck{}, nil
	case TagLoginRequest:
		return &pb.LoginRequest{}, nil
	case TagLoginResponse:
		return &pb.LoginResponse{}, nil
	case TagClose:
		return &pb.Close{}, nil
	case TagIqStanza:
		return &pb.IqStanza{}, nil
	case TagDataMessageStanza:
		return &pb.DataMessageStanza{}, nil
	default:
		return nil, fmt.Errorf("unknown tag: %d", tag)
	}
}

// WriteLogin writes the MCS version byte followed by a LoginRequest message.
func WriteLogin(w io.Writer, msg *pb.LoginRequest) error {
	// Write version byte
	if _, err := w.Write([]byte{MCSVersion}); err != nil {
		return fmt.Errorf("write version: %w", err)
	}
	return WriteMessage(w, TagLoginRequest, msg)
}

// WriteMessage writes a tagged protobuf message: [tag][varint size][proto bytes].
func WriteMessage(w io.Writer, tag uint8, msg proto.Message) error {
	data, err := proto.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}

	// Write tag byte
	if _, err := w.Write([]byte{tag}); err != nil {
		return fmt.Errorf("write tag: %w", err)
	}

	// Write varint-encoded size
	sizeBuf := make([]byte, binary.MaxVarintLen32)
	n := binary.PutUvarint(sizeBuf, uint64(len(data)))
	if _, err := w.Write(sizeBuf[:n]); err != nil {
		return fmt.Errorf("write size: %w", err)
	}

	// Write protobuf data
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("write data: %w", err)
	}

	return nil
}

// ReadMessage reads a tagged protobuf message from the reader.
// On the first call, set firstMessage=true to read and discard the version byte.
func ReadMessage(r *bufio.Reader, firstMessage bool) (uint8, proto.Message, error) {
	if firstMessage {
		version, err := r.ReadByte()
		if err != nil {
			return 0, nil, fmt.Errorf("read version: %w", err)
		}
		if version != MCSVersion {
			return 0, nil, fmt.Errorf("unexpected MCS version: %d (expected %d)", version, MCSVersion)
		}
	}

	// Read tag byte
	tag, err := r.ReadByte()
	if err != nil {
		return 0, nil, fmt.Errorf("read tag: %w", err)
	}

	// Read varint-encoded size
	size, err := binary.ReadUvarint(r)
	if err != nil {
		return 0, nil, fmt.Errorf("read size varint: %w", err)
	}

	// Read protobuf data
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, nil, fmt.Errorf("read data: %w", err)
	}

	msg, err := newMessageForTag(tag)
	if err != nil {
		return tag, nil, err
	}

	if err := proto.Unmarshal(data, msg); err != nil {
		return tag, nil, fmt.Errorf("unmarshal tag %d: %w", tag, err)
	}

	return tag, msg, nil
}
