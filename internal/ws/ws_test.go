package ws

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

func buildMaskedFrame(fin bool, op byte, payload []byte) []byte {
	var buf bytes.Buffer
	b0 := op & 0x0F
	if fin {
		b0 |= 0x80
	}
	buf.WriteByte(b0)
	n := len(payload)
	if n < 126 {
		buf.WriteByte(0x80 | byte(n))
	} else {
		buf.WriteByte(0x80 | 126)
		buf.WriteByte(byte(n >> 8))
		buf.WriteByte(byte(n & 0xFF))
	}
	mask := [4]byte{0x12, 0x34, 0x56, 0x78}
	buf.Write(mask[:])
	for i, ch := range payload {
		buf.WriteByte(ch ^ mask[i%4])
	}
	return buf.Bytes()
}

func TestReadTextFragmentedContinuationWithInterleavedPing(t *testing.T) {
	serverPipe, clientPipe := net.Pipe()
	defer serverPipe.Close()
	defer clientPipe.Close()

	conn := &Conn{
		netConn: serverPipe,
		br:      bufio.NewReader(serverPipe),
	}

	errCh := make(chan error, 1)
	go func() {
		// Fragment 1 (FIN=0, OpText) + interleaved Ping (FIN=1, OpPing)
		if _, err := clientPipe.Write(buildMaskedFrame(false, OpText, []byte(`{"type":"ac`))); err != nil {
			errCh <- err
			return
		}
		if _, err := clientPipe.Write(buildMaskedFrame(true, OpPing, []byte("hb"))); err != nil {
			errCh <- err
			return
		}
		// Read full Pong frame (2-byte header + 2-byte payload) so synchronous net.Pipe does not stall
		pongBuf := make([]byte, 4)
		if _, err := io.ReadFull(clientPipe, pongBuf); err != nil {
			errCh <- err
			return
		}
		// Fragment 2 (FIN=1, OpContinuation)
		_, err := clientPipe.Write(buildMaskedFrame(true, OpContinuation, []byte(`tion"}`)))
		errCh <- err
	}()

	got, err := conn.ReadText(2 * time.Second)
	if err != nil {
		t.Fatalf("ReadText fragmented failed: %v", err)
	}
	if string(got) != `{"type":"action"}` {
		t.Fatalf("expected reassembled payload, got %q", string(got))
	}
	if writeErr := <-errCh; writeErr != nil {
		t.Fatalf("client pipe error: %v", writeErr)
	}
}

func TestReadTextRejectsOrphanContinuation(t *testing.T) {
	serverPipe, clientPipe := net.Pipe()
	defer serverPipe.Close()
	defer clientPipe.Close()

	conn := &Conn{
		netConn: serverPipe,
		br:      bufio.NewReader(serverPipe),
	}

	go func() {
		_, _ = clientPipe.Write(buildMaskedFrame(true, OpContinuation, []byte("orphan")))
	}()

	if _, err := conn.ReadText(time.Second); err == nil {
		t.Fatal("expected error for unexpected orphan continuation frame")
	}
}
