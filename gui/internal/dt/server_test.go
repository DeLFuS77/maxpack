// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

type fakeSource struct {
	meta  []byte
	items []SaveItem
	login string
}

func (f fakeSource) Metadata() ([]byte, error)  { return f.meta, nil }
func (f fakeSource) Items() ([]SaveItem, error) { return f.items, nil }
func (f fakeSource) FinalFileID() uint32        { return 1 }
func (f fakeSource) LoginID(uint32) string      { return f.login }

// dataClient plays the console side of the data channel over a pipe.
type dataClient struct {
	conn             net.Conn
	keys             SessionKeys
	sendSeq, recvSeq uint64
}

func newDataClient(t *testing.T, conn net.Conn, out []byte) *dataClient {
	t.Helper()
	clientValue := bytes.Repeat([]byte{0xC2}, 16)
	if _, err := conn.Write(append(clientValue, make([]byte, 48)...)); err != nil {
		t.Fatalf("client write: %v", err)
	}
	buf := make([]byte, 64)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("client read server value: %v", err)
	}
	keys, _ := KeysFromDerive(out)
	c := &dataClient{conn: conn, keys: keys}
	c.send(nil) // completion
	return c
}

func (c *dataClient) send(b []byte) {
	_ = WriteRecord(c.conn, c.keys.SendKey, c.keys.SendNonce, c.sendSeq, b)
	c.sendSeq++
}

func (c *dataClient) recv(t *testing.T) []byte {
	t.Helper()
	b, err := ReadRecord(c.conn, c.keys.RecvKey, c.keys.RecvNonce, c.recvSeq)
	if err != nil {
		t.Fatalf("client recv: %v", err)
	}
	c.recvSeq++
	return b
}

// request0xB2 sends an entry-files request and returns the response command header plus the records that follow.
func (c *dataClient) request0xB2(t *testing.T, fileType, fileID uint32) (CommandHeader, [][]byte) {
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body[0:], fileType)
	binary.LittleEndian.PutUint32(body[4:], fileID)
	c.send(CmdHeader(0xB2, 8))
	c.send(body)
	hb := c.recv(t)
	h, _ := ParseCommandHeader(hb)
	var follow [][]byte
	if h.BodySize > 0 { // fileType 1: the metadata body
		got := 0
		for uint64(got) < h.BodySize {
			r := c.recv(t)
			follow = append(follow, r)
			got += len(r)
		}
	}
	return h, follow
}

func TestServerDataChannel(t *testing.T) {
	out := make([]byte, 40)
	for i := range out {
		out[i] = byte(0x10 + i)
	}
	fileData := []byte("hello save")
	hdr, _ := Gfp5Header(1, uint64(len(fileData)), "memory.dat")
	src := fakeSource{
		meta: []byte("SQLITE-ish metadata bytes for the test"),
		items: []SaveItem{{
			Header: hdr,
			Size:   uint64(len(fileData)),
			Open:   func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(fileData)), nil },
		}},
		login: "player1",
	}
	srv := &Server{cfg: Config{HostName: "MaxPack"}, deriver: StaticDeriver{Out: out}, source: src}

	srvConn, cliConn := net.Pipe()
	defer srvConn.Close()
	defer cliConn.Close()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.serveData(srvConn) }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		c := newDataClient(t, cliConn, out)

		// fileType 1: the metadata DB comes back in the response body.
		h1, follow := c.request0xB2(t, 1, 0)
		if h1.BodySize != uint64(len(src.meta)) {
			t.Errorf("metadata body size %d, want %d", h1.BodySize, len(src.meta))
		}
		if got := bytes.Join(follow, nil); !bytes.Equal(got, src.meta) {
			t.Errorf("metadata bytes mismatch")
		}

		// fileType 2: an empty response header, then the GFP5 header, the file bytes, and the terminating header.
		h2, _ := c.request0xB2(t, 2, 1)
		if h2.BodySize != 0 {
			t.Errorf("fileType 2 response should have no body, got %d", h2.BodySize)
		}
		gotHdr := c.recv(t)
		if len(gotHdr) != Gfp5HeaderSize || binary.LittleEndian.Uint32(gotHdr[0:]) != gfp5Magic {
			t.Errorf("expected a GFP5 header")
		}
		gotFile := c.recv(t)
		if !bytes.Equal(gotFile, fileData) {
			t.Errorf("file bytes mismatch: %q", gotFile)
		}
		gotFinal := c.recv(t)
		if len(gotFinal) != Gfp5HeaderSize || gotFinal[274] != 1 {
			t.Errorf("expected the terminating GFP5 header")
		}

		// End the session.
		c.send(CmdHeader(0xB3, 0))
		_ = c.recv(t) // 0xB3 response
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
	if err := <-serveErr; err != nil {
		t.Errorf("serveData returned %v", err)
	}
}
