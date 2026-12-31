package ws

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Conn is a minimal, concurrency-safe RFC 6455 WebSocket connection.
type Conn struct {
	netConn   net.Conn
	br        *bufio.Reader
	writeMu   sync.Mutex
	closeOnce sync.Once
	closed    bool
}

// Upgrade performs an RFC 6455 HTTP -> WebSocket upgrade.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "upgrade required", http.StatusUpgradeRequired)
		return nil, errors.New("missing websocket upgrade header")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		http.Error(w, "missing websocket key", http.StatusBadRequest)
		return nil, errors.New("missing Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking unsupported", http.StatusInternalServerError)
		return nil, errors.New("response writer does not support hijack")
	}
	nc, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		_ = nc.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = nc.Close()
		return nil, err
	}
	return &Conn{netConn: nc, br: rw.Reader}, nil
}

// ReadText reads the next complete text message (handling RFC 6455 fragmented frames),
// automatically replying to ping frames.
func (c *Conn) ReadText(maxBytes int64, allowFrame func() bool) ([]byte, error) {
	var assembled []byte
	inFragment := false
	for {
		hdr := make([]byte, 2)
		if _, err := io.ReadFull(c.br, hdr); err != nil {
			return nil, err
		}
		if !allowFrame() {
			return nil, errors.New("frame rate exceeded")
		}
		fin := (hdr[0] & 0x80) != 0
		opcode := hdr[0] & 0x0f
		masked := (hdr[1] & 0x80) != 0
		length := int64(hdr[1] & 0x7f)
		if !masked || hdr[0]&0x70 != 0 || (opcode >= 8 && (!fin || length > 125)) {
			return nil, errors.New("invalid websocket frame")
		}
		switch length {
		case 126:
			ext := make([]byte, 2)
			if _, err := io.ReadFull(c.br, ext); err != nil {
				return nil, err
			}
			length = int64(binary.BigEndian.Uint16(ext))
		case 127:
			ext := make([]byte, 8)
			if _, err := io.ReadFull(c.br, ext); err != nil {
				return nil, err
			}
			length = int64(binary.BigEndian.Uint64(ext))
		}
		if length < 0 || length > maxBytes || (opcode < 8 && int64(len(assembled))+length > maxBytes) {
			return nil, errors.New("websocket frame too large")
		}
		var maskKey [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
				return nil, err
			}
		}
		payload := make([]byte, length)
		if length > 0 {
			if _, err := io.ReadFull(c.br, payload); err != nil {
				return nil, err
			}
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
		switch opcode {
		case 0x1: // text
			if inFragment {
				return nil, errors.New("nested fragments")
			}
			if fin {
				return payload, nil
			}
			assembled = append(assembled[:0], payload...)
			inFragment = true
		case 0x0: // continuation
			if !inFragment {
				return nil, errors.New("unexpected continuation")
			}
			assembled = append(assembled, payload...)
			if fin {
				return assembled, nil
			}
		case 0x8: // close
			_ = c.Close()
			return nil, io.EOF
		case 0x9: // ping (RFC 6455 allows control frames between fragments)
			_ = c.writeFrame(0xA, payload)
		case 0xA: // pong
			continue
		default:
			return nil, errors.New("unsupported frame type")
		}
	}
}

// WriteText sends an unmasked server->client text frame safely.
func (c *Conn) WriteText(data []byte) error {
	return c.writeFrame(0x1, data)
}

func (c *Conn) writeFrame(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return errors.New("websocket closed")
	}
	_ = c.netConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	var header []byte
	n := len(payload)
	switch {
	case n < 126:
		header = []byte{0x80 | opcode, byte(n)}
	case n <= 65535:
		header = make([]byte, 4)
		header[0] = 0x80 | opcode
		header[1] = 126
		binary.BigEndian.PutUint16(header[2:], uint16(n))
	default:
		header = make([]byte, 10)
		header[0] = 0x80 | opcode
		header[1] = 127
		binary.BigEndian.PutUint64(header[2:], uint64(n))
	}
	if _, err := c.netConn.Write(header); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.netConn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

// Close sends a close frame (best-effort) and closes the underlying socket once.
func (c *Conn) Close() error {
	var closeErr error
	c.closeOnce.Do(func() {
		c.writeMu.Lock()
		c.closed = true
		_ = c.netConn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
		_, _ = c.netConn.Write([]byte{0x88, 0x00})
		c.writeMu.Unlock()
		closeErr = c.netConn.Close()
	})
	return closeErr
}
