package ws

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID       = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxFrameSize = 1 << 20 // 1 MiB safety cap
)

const (
	OpContinuation = 0x0
	OpText         = 0x1
	OpBinary       = 0x2
	OpClose        = 0x8
	OpPing         = 0x9
	OpPong         = 0xA
)

// Conn is a minimal, zero-dependency RFC 6455 WebSocket connection.
type Conn struct {
	netConn net.Conn
	br      *bufio.Reader
	writeMu sync.Mutex
	closed  bool
}

// Upgrade upgrades an HTTP GET request to a WebSocket connection.
func Upgrade(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("missing websocket upgrade header")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, errors.New("missing Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("response writer does not support hijacking")
	}

	netConn, rw, err := hj.Hijack()
	if err != nil {
		return nil, fmt.Errorf("hijack connection: %w", err)
	}

	h := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h[:])

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := netConn.Write([]byte(resp)); err != nil {
		_ = netConn.Close()
		return nil, fmt.Errorf("write upgrade response: %w", err)
	}
	return &Conn{
		netConn: netConn,
		br:      rw.Reader,
	}, nil
}

// ReadText reads the next text message, automatically replying to Ping control frames.
func (c *Conn) ReadText(timeout time.Duration) ([]byte, error) {
	for {
		if timeout > 0 {
			_ = c.netConn.SetReadDeadline(time.Now().Add(timeout))
		}
		op, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}
		switch op {
		case OpText, OpBinary:
			return payload, nil
		case OpPing:
			_ = c.writeFrame(OpPong, payload)
		case OpPong:
			continue
		case OpClose:
			_ = c.Close()
			return nil, io.EOF
		}
	}
}

// WriteText writes a UTF-8 text frame safely across goroutines.
func (c *Conn) WriteText(data []byte) error {
	return c.writeFrame(OpText, data)
}

// Close sends a close frame and closes the underlying TCP connection.
func (c *Conn) Close() error {
	c.writeMu.Lock()
	if c.closed {
		c.writeMu.Unlock()
		return nil
	}
	c.closed = true
	_ = c.writeFrameLocked(OpClose, nil)
	err := c.netConn.Close()
	c.writeMu.Unlock()
	return err
}

func (c *Conn) readFrame() (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return 0, nil, err
	}
	op := hdr[0] & 0x0F
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7F)

	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > maxFrameSize {
		return 0, nil, fmt.Errorf("websocket frame too large: %d", length)
	}

	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, maskKey[:]); err != nil {
			return 0, nil, err
		}
	}

	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return 0, nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= maskKey[i%4]
			}
		}
	}
	return op, payload, nil
}

func (c *Conn) writeFrame(op byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed {
		return net.ErrClosed
	}
	return c.writeFrameLocked(op, payload)
}

func (c *Conn) writeFrameLocked(op byte, payload []byte) error {
	_ = c.netConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	var header [10]byte
	header[0] = 0x80 | (op & 0x0F)
	n := len(payload)
	var hLen int
	switch {
	case n < 126:
		header[1] = byte(n)
		hLen = 2
	case n <= 0xFFFF:
		header[1] = 126
		binary.BigEndian.PutUint16(header[2:4], uint16(n))
		hLen = 4
	default:
		header[1] = 127
		binary.BigEndian.PutUint64(header[2:10], uint64(n))
		hLen = 10
	}
	if _, err := c.netConn.Write(header[:hLen]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.netConn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}
