// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// pullKeys is a key set for a loopback run: both ends derive the same.
func pullKeys() StaticDeriver {
	out := make([]byte, 40)
	for i := range out {
		out[i] = byte(0x30 + i)
	}
	return StaticDeriver{Out: out}
}

// sourceConsole stands for the console that sends: two listeners on this machine, each connection served by serve.
// The dial it gives takes 1004 for the command channel and anything else for the data channel.
func sourceConsole(t *testing.T, command, data func(net.Conn)) func(context.Context, int) (net.Conn, error) {
	t.Helper()
	listen := func(serve func(net.Conn)) string {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				go func() { defer conn.Close(); serve(conn) }()
			}
		}()
		return l.Addr().String()
	}
	cmdAddr, dataAddr := listen(command), listen(data)
	return func(ctx context.Context, port int) (net.Conn, error) {
		addr := dataAddr
		if port == 1004 {
			addr = cmdAddr
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", addr)
	}
}

func pullConsole() Console {
	return Console{IP: net.IPv4(127, 0, 0, 1), HostID: "A1B2C3D4E5F6", HostName: "PS5", SystemVersion: "14230000", RequestPort: 1004}
}

// The whole pull against MaxPack's own source role: the request is approved after the "press the button" answer, the
// metadata lists the save, its files come whole (one longer than a record), and the console is told it is over.
func TestPullFromOurOwnSource(t *testing.T) {
	big := make([]byte, BodyChunk+12345)
	for i := range big {
		big[i] = byte(i * 31)
	}
	small := []byte("the system's spare copy")
	meta, err := BuildMetadata(0x11dcf0c6, 0x0D52645A981203C7, []Entry{{ID: 7, TitleID: "PPSA08329", Dir: "SAVE", Files: []File{{Path: "sdimg_SAVE", Size: uint64(len(big))}}}})
	if err != nil {
		t.Fatal(err)
	}
	folder := "/user/home/11dcf0c6/savedata_prospero/PPSA08329/"
	item := func(name string, data []byte) SaveItem {
		h, _ := Gfp5Header(7, uint64(len(data)), folder+name)
		return SaveItem{Header: h, Size: uint64(len(data)), Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }}
	}
	events := make(chan Event, 64)
	srvEvents := make(chan Event, 64)
	srv := &Server{cfg: Config{HostName: "MaxPack"}, deriver: pullKeys(), events: srvEvents,
		source: fakeSource{meta: meta, items: []SaveItem{item("sdimg_SAVE", big), item("sdimg_sce_bu_SAVE", small)}}}
	var served sync.WaitGroup
	served.Add(1)
	var cmdErr error
	dial := sourceConsole(t, func(c net.Conn) { defer served.Done(); cmdErr = srv.serveCommand(c) }, func(c net.Conn) { _ = srv.serveData(c) })
	account := sha256.Sum256([]byte{0x0D, 0x52, 0x64, 0x5A, 0x98, 0x12, 0x03, 0xC7})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p, err := Pull(ctx, PullConfig{Console: pullConsole(), AccountPrefix: account[:], Deriver: pullKeys(), Events: events, Dial: dial})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for len(events) > 0 {
		if e := <-events; e.Kind != "log" {
			kinds = append(kinds, e.Kind)
		}
	}
	if len(kinds) != 2 || kinds[0] != "power" || kinds[1] != "approved" {
		t.Errorf("events %v, want power then approved", kinds)
	}
	db, err := p.Metadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	users, saves, err := ReadMetadata(db)
	if err != nil || len(users) != 1 || users[0].ID != 0x11dcf0c6 || users[0].AccountID != 0x0D52645A981203C7 {
		t.Fatalf("users %+v %v", users, err)
	}
	if len(saves) != 1 || saves[0] != (RemoteSave{ID: 7, UserID: 0x11dcf0c6, TitleID: "PPSA08329", Root: "savedata_prospero", Path: folder, Size: uint64(len(big))}) {
		t.Fatalf("saves %+v", saves)
	}
	got := map[string]*bytes.Buffer{}
	var last uint64
	err = p.Fetch(ctx, 7, func(path string, size uint64) (io.WriteCloser, error) {
		b := &bytes.Buffer{}
		got[path] = b
		return nopCloser{b}, nil
	}, func(done uint64) { last = done })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !bytes.Equal(got[folder+"sdimg_SAVE"].Bytes(), big) || !bytes.Equal(got[folder+"sdimg_sce_bu_SAVE"].Bytes(), small) {
		t.Fatal("the files did not come as they are")
	}
	if last != uint64(len(big)+len(small)) {
		t.Errorf("progress ended at %d", last)
	}
	// a second entry asked on the same channel
	if err := p.Fetch(ctx, 7, func(string, uint64) (io.WriteCloser, error) { return nil, nil }, nil); err != nil {
		t.Fatalf("a second entry: %v", err)
	}
	p.Close()
	p.Close()
	served.Wait()
	if cmdErr != nil {
		t.Errorf("the source's command channel ended with %v", cmdErr)
	}
	// the source saw the request of a console of 14.23 (0x140), with the account, the host id and 0x94 at the end
	var log []string
	for len(srvEvents) > 0 {
		log = append(log, (<-srvEvents).Detail)
	}
	if joined := bytes.Join(func() [][]byte {
		var b [][]byte
		for _, l := range log {
			b = append(b, []byte(l))
		}
		return b
	}(), []byte("\n")); !bytes.Contains(joined, []byte("cmd 0x91 body=88")) || !bytes.Contains(joined, []byte("cmd 0x94 body=8")) {
		t.Errorf("the source's log:\n%s", joined)
	}
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

// The body of the request, field by field, and the version a console's system version asks for.
func TestPowerRequestBody(t *testing.T) {
	account := bytes.Repeat([]byte{0xAA}, 32)
	b, err := powerRequest(account, pullConsole(), 3, productCode("14230000"))
	if err != nil || len(b) != 88 {
		t.Fatal(len(b), err)
	}
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(b[at:]) }
	if !bytes.Equal(b[:32], account) || !bytes.Equal(b[32:38], []byte{0xA1, 0xB2, 0xC3, 0xD4, 0xE5, 0xF6}) || u32(40) != 300 || u32(44) != 3 ||
		u32(48) != 0x284 || u32(52) != 1 || string(b[56:58]) != "np" || u32(76) != 0x14230000 || u32(80) != 1 || u32(84) != 0x14230000 {
		t.Fatalf("% x", b)
	}
	for version, want := range map[string]uint32{"13600007": 0x282, "14000000": 0x282, "14210000": 0x282, "14220000": 0x284, "15000000": 0x284} {
		if got := productCode(version); got != want {
			t.Errorf("product code of %s: %#x, want %#x", version, got, want)
		}
	}
	for version, want := range map[string]uint16{"13600007": 0x130, "14230000": 0x140, "09000000": 0x90, "": 0x130} {
		if got := protocolVersion(version); got != want {
			t.Errorf("protocol version of %q: %#x, want %#x", version, got, want)
		}
	}
	if _, err := powerRequest(account[:8], pullConsole(), 3, 0x282); err == nil {
		t.Error("a short account prefix was taken")
	}
	if got := pullConsole().Firmware(); got != "14.23" {
		t.Errorf("firmware %q", got)
	}
}

// scripted answers the power request of each connection with the results of its turn (the last is repeated), and
// records the hardware value each asked with.
func scripted(t *testing.T, turns [][]uint32, asked *[]uint32) func(net.Conn) {
	var mu sync.Mutex
	turn := 0
	return func(c net.Conn) {
		mu.Lock()
		results := turns[min(turn, len(turns)-1)]
		turn++
		mu.Unlock()
		s, err := serverHandshake(c, pullKeys(), true)
		if err != nil {
			return
		}
		h, body, err := s.recvCommand()
		if err != nil || h.Cmd != 0x91 || len(body) != 88 {
			t.Errorf("the request: %+v %d %v", h, len(body), err)
			return
		}
		mu.Lock()
		*asked = append(*asked, binary.LittleEndian.Uint32(body[44:]))
		mu.Unlock()
		for _, r := range results {
			var out []byte
			if r == 0 {
				out = make([]byte, 72)
			}
			if s.sendResponse(h, r, out, 0) != nil {
				return
			}
		}
		// what follows (0x94, or the end)
		if h, _, err := s.recvCommand(); err == nil {
			_ = s.sendResponse(h, 0, nil, 0)
		}
	}
}

// What the console may say to the request: another account's console, a kind of console it does not take (the next
// is tried), nobody at the button, and a cancel while it waits.
func TestPullRefusals(t *testing.T) {
	account := make([]byte, 32)
	ready := func(c net.Conn) {
		s, err := serverHandshake(c, pullKeys(), false)
		if err != nil {
			return
		}
		for {
			h, _, err := s.recvCommand()
			if err != nil {
				return
			}
			_ = s.sendResponse(h, 0, nil, 0)
		}
	}
	run := func(turns [][]uint32, wait time.Duration, ctx context.Context) (*Puller, error, []uint32) {
		var asked []uint32
		dial := sourceConsole(t, scripted(t, turns, &asked), ready)
		p, err := Pull(ctx, PullConfig{Console: pullConsole(), AccountPrefix: account, Deriver: pullKeys(), Dial: dial, PressWait: wait})
		return p, err, asked
	}
	bg := context.Background()
	var refused *PowerError
	if _, err, asked := run([][]uint32{{0x11}}, time.Second, bg); !errors.As(err, &refused) || refused.Result != 0x11 || len(asked) != 1 {
		t.Errorf("another account: %v, asked %v", err, asked)
	}
	p, err, asked := run([][]uint32{{0x17}, {0x17}, {33, 0}}, 5*time.Second, bg)
	if err != nil || len(asked) != 3 || asked[0] != 3 || asked[1] != 1 || asked[2] != 2 {
		t.Fatalf("the kinds of console tried: %v, %v", asked, err)
	}
	p.Close()
	if _, err, asked := run([][]uint32{{0x17}}, time.Second, bg); !errors.As(err, &refused) || refused.Result != 0x17 || len(asked) != 3 {
		t.Errorf("no kind taken: %v, asked %v", err, asked)
	}
	if _, err, _ := run([][]uint32{{33}}, 300*time.Millisecond, bg); !errors.Is(err, ErrNotPressed) {
		t.Errorf("nobody at the button: %v", err)
	}
	ctx, cancel := context.WithCancel(bg)
	time.AfterFunc(200*time.Millisecond, cancel)
	start := time.Now()
	if _, err, _ := run([][]uint32{{33}}, time.Minute, ctx); !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
		t.Errorf("a cancel while it waits: %v after %v", err, time.Since(start))
	}
}

// A console that never opens its data channel is given up on, and one that is cancelled is left at once.
func TestPullDataChannelNeverOpens(t *testing.T) {
	var asked []uint32
	l, _ := net.Listen("tcp4", "127.0.0.1:0")
	closed := l.Addr().String()
	l.Close()
	cmd := sourceConsole(t, scripted(t, [][]uint32{{33, 0}}, &asked), func(net.Conn) {})
	dial := func(ctx context.Context, port int) (net.Conn, error) {
		if port == 1004 {
			return cmd(ctx, port)
		}
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", closed)
	}
	_, err := Pull(context.Background(), PullConfig{Console: pullConsole(), AccountPrefix: make([]byte, 32), Deriver: pullKeys(), Dial: dial, DataWait: 100 * time.Millisecond})
	if err == nil {
		t.Fatal("a data channel that never opens was taken")
	}
}

// Discovery: a console's answer is read, what is not a PS5's is not, and the probe finds a responder on this machine.
func TestDiscover(t *testing.T) {
	ps5 := []byte("HTTP/1.1 200 Ok\nhost-id:a1b2c3d4e5f6\nhost-type:PS5\nhost-name:PS5-123\nhost-request-port:1004\nsystem-version:14230000\n")
	c, ok := consoleFromReply(ps5, net.IPv4(10, 0, 0, 5))
	if !ok || c.HostID != "A1B2C3D4E5F6" || c.HostName != "PS5-123" || c.SystemVersion != "14230000" || c.RequestPort != 1004 || !c.IP.Equal(net.IPv4(10, 0, 0, 5)) {
		t.Fatalf("%+v %v", c, ok)
	}
	for _, other := range []string{"HTTP/1.1 200 Ok\nhost-id:a1b2c3d4e5f6\nhost-type:PS4\n", "HTTP/1.1 200 Ok\nhost-type:PS5\n", "SRCH * HTTP/1.1\n", "", "HTTP/1.1 404 No\nhost-id:a1b2c3d4e5f6\nhost-type:PS5\n"} {
		if _, ok := consoleFromReply([]byte(other), nil); ok {
			t.Errorf("%q was taken for a PS5", other)
		}
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	var probes []string
	var mu sync.Mutex
	go func() {
		d := Discovery{HostID: "020000000001", HostName: "MaxPack", SystemVersion: "13600007", CommandPort: 1004, DataAddr: make([]byte, 16)}
		buf := make([]byte, 4096)
		for {
			n, peer, err := udp.ReadFromUDP(buf)
			if err != nil {
				return
			}
			mu.Lock()
			probes = append(probes, string(buf[:n]))
			mu.Unlock()
			if reply, ok := d.Reply(buf[:n]); ok {
				_, _ = udp.WriteToUDP(reply, peer)
			}
		}
	}()
	port := udp.LocalAddr().(*net.UDPAddr).Port
	found, err := Discover(context.Background(), 500*time.Millisecond, []net.IP{net.IPv4(127, 0, 0, 1)}, port, nil)
	if err != nil || len(found) != 1 || found[0].HostName != "MaxPack" || found[0].SystemVersion != "13600007" {
		t.Fatalf("%+v %v", found, err)
	}
	if skipped, _ := Discover(context.Background(), 300*time.Millisecond, []net.IP{net.IPv4(127, 0, 0, 1)}, port, func(net.IP) bool { return true }); len(skipped) != 0 {
		t.Errorf("a skipped address was listed: %+v", skipped)
	}
	again := Launch(context.Background(), Console{IP: net.IPv4(127, 0, 0, 1), HostID: "000000000000"}, port)
	if again.HostID != "020000000001" || again.RequestPort != 1004 {
		t.Errorf("after the launch: %+v", again)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(probes) < 4 || probes[0] != "SRCH * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n" || probes[len(probes)-1] != "LAUNCH4 * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n" {
		t.Errorf("the probes sent: %q", probes)
	}
}

// A metadata database that is not one, and entries that are no game's saves.
func TestReadMetadata(t *testing.T) {
	if _, _, err := ReadMetadata([]byte("not a database")); err == nil {
		t.Error("what is no database was read")
	}
	meta, _ := BuildMetadata(0x10000001, 5, []Entry{{ID: 1, TitleID: "CUSA34384", Dir: "x"}, {ID: 2, TitleID: "PPSA01325", Dir: "y"}})
	_, saves, err := ReadMetadata(meta)
	if err != nil || len(saves) != 2 || saves[0].TitleID != "CUSA34384" || saves[1].TitleID != "PPSA01325" {
		t.Fatalf("%+v %v", saves, err)
	}
}
