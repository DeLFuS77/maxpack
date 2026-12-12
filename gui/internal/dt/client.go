// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The other role: MaxPack poses as the DESTINATION console and pulls saves from a retail PS5, which stays at its home
// screen and serves them as the source (DESIGN.md "Bring saves from another console"). It is the protocol of
// server.go with the ends swapped: the PC finds the console (DDP), opens the command channel and asks for the
// transfer (0x91; the owner confirms with a short press of the console's power button), opens the data channel, reads
// the metadata database and then the entries it wants, and tells the console it is over (0x94). Nothing is written to
// the source console. The session keys come from the jailbroken console, as for the other role. Learned from
// earthonion's GarlicTransfer (GPL-3.0) and Save Garage (GPL-3.0); MaxPack's own code.

// Console is a PS5 that answered a discovery probe.
type Console struct {
	IP            net.IP
	HostID        string // 12 hex digits
	HostName      string
	SystemVersion string // 8 hex digits, e.g. "14230000"
	RequestPort   int    // the command channel's port (1004)
}

// Firmware is the console's system version as "14.23", "" when it gave none MaxPack reads.
func (c Console) Firmware() string {
	if len(c.SystemVersion) < 4 {
		return ""
	}
	return strings.TrimLeft(c.SystemVersion[:2], "0") + "." + c.SystemVersion[2:4]
}

// protocolVersion is the version field of a command header for a console's system version: its major number and a
// zero ("13600007" is 0x130, "14230000" 0x140).
func protocolVersion(systemVersion string) uint16 {
	if len(systemVersion) >= 2 {
		if major, err := strconv.ParseUint(systemVersion[:2], 16, 8); err == nil && major != 0 {
			return uint16(major) << 4
		}
	}
	return 0x130
}

// ddpFields reads a DDP reply: its status and its name:value lines.
func ddpFields(reply []byte) (status int, fields map[string]string) {
	fields = map[string]string{}
	lines := strings.Split(strings.ReplaceAll(string(reply), "\r", ""), "\n")
	if parts := strings.Fields(lines[0]); len(parts) >= 2 && strings.HasPrefix(parts[0], "HTTP/") {
		status, _ = strconv.Atoi(parts[1])
	}
	for _, line := range lines[1:] {
		if name, value, ok := strings.Cut(line, ":"); ok {
			fields[strings.ToLower(strings.TrimSpace(name))] = strings.TrimSpace(value)
		}
	}
	return status, fields
}

var ddpHostID = regexp.MustCompile(`^[0-9A-Fa-f]{12}$`)

// consoleFromReply reads a console out of the reply to a SRCH probe; ok false for what is not a PS5's answer.
func consoleFromReply(reply []byte, from net.IP) (Console, bool) {
	status, f := ddpFields(reply)
	if status != 200 && status != 620 || f["host-type"] != "PS5" || !ddpHostID.MatchString(f["host-id"]) {
		return Console{}, false
	}
	c := Console{IP: from, HostID: strings.ToUpper(f["host-id"]), HostName: f["host-name"], SystemVersion: f["system-version"], RequestPort: 1004}
	if port, err := strconv.Atoi(f["host-request-port"]); err == nil && port > 0 && port < 65536 {
		c.RequestPort = port
	}
	return c, true
}

const (
	ddpSearch = "SRCH * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n"
	ddpLaunch = "LAUNCH4 * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n"
)

// Discover probes the local network for PS5 consoles for `wait` and gives those that answered, each once. targets
// are the addresses probed (a console's own, or broadcast addresses); with none, every broadcast address of this PC.
// skip tells an address not to list (the jailbroken console, which is not a source).
func Discover(ctx context.Context, wait time.Duration, targets []net.IP, port int, skip func(net.IP) bool) ([]Console, error) {
	if port == 0 {
		port = DDPPort
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if len(targets) == 0 {
		targets = broadcastAddresses()
	}
	sent := 0
	for _, ip := range targets {
		if _, err := conn.WriteToUDP([]byte(ddpSearch), &net.UDPAddr{IP: ip, Port: port}); err == nil {
			sent++
		}
	}
	if sent == 0 {
		return nil, errors.New("dt: no network to look for a console on")
	}
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.SetReadDeadline(time.Now())
		case <-stop:
		}
	}()
	var found []Console
	seen := map[string]bool{}
	buf := make([]byte, 4096)
	for {
		n, peer, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		c, ok := consoleFromReply(buf[:n], peer.IP)
		if !ok || seen[c.HostID] || (skip != nil && skip(peer.IP)) {
			continue
		}
		seen[c.HostID] = true
		found = append(found, c)
	}
	return found, ctx.Err()
}

// Launch tells a console that a transfer is coming, before the command channel is opened: a SRCH and then a LAUNCH4
// sent to it alone. What the console says of itself now (its system version, its port) replaces what c has; a
// console that does not answer the LAUNCH4 is taken as it is, as the tools this was learned from do.
func Launch(ctx context.Context, c Console, port int) Console {
	if port == 0 {
		port = DDPPort
	}
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: c.IP, Port: port})
	if err != nil {
		return c
	}
	defer conn.Close()
	stop := closeOn(ctx, conn)
	defer stop()
	buf := make([]byte, 4096)
	for _, probe := range []string{ddpSearch, ddpLaunch} {
		if _, err := conn.Write([]byte(probe)); err != nil {
			return c
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		n, err := conn.Read(buf)
		if err != nil {
			continue
		}
		if again, ok := consoleFromReply(buf[:n], c.IP); ok && probe == ddpSearch {
			c = again
		} else if _, f := ddpFields(buf[:n]); probe == ddpLaunch {
			if p, err := strconv.Atoi(f["host-request-port"]); err == nil && p > 0 && p < 65536 {
				c.RequestPort = p
			}
		}
	}
	return c
}

// broadcastAddresses gives the broadcast address of each IPv4 network this PC is on, and the general one.
func broadcastAddresses() []net.IP {
	out := []net.IP{net.IPv4bcast}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := n.IP.To4()
		if ip == nil || ip.IsLoopback() || len(n.Mask) != 4 {
			continue
		}
		b := make(net.IP, 4)
		for i := range b {
			b[i] = ip[i] | ^n.Mask[i]
		}
		out = append(out, b)
	}
	return out
}

// PullConfig is what a pull needs: the console, who asks (the SHA-256 of the owner's 8-byte account id), and the
// jailbroken console's key derivation.
type PullConfig struct {
	Console       Console
	AccountPrefix []byte
	Deriver       Deriver
	Events        chan<- Event
	// Hardware and Product are the fields of the power request that say what the asking console is. Zero: the values
	// tried in turn (hardwareTried) and the product code of the console's system version.
	Hardware, Product uint32
	DataPort          int           // 1005
	PressWait         time.Duration // how long the owner has to press the button; five minutes
	DataWait          time.Duration // how long the data channel may take to open; two minutes
	// Dial opens a connection (tests give their own); nil is the network.
	Dial func(ctx context.Context, port int) (net.Conn, error)
}

// PowerError is the console's refusal of the transfer request.
type PowerError struct{ Result uint32 }

func (e *PowerError) Error() string {
	switch e.Result {
	case 0x11:
		return "dt: that PlayStation account is not a user of the other console"
	case 0x17:
		return "dt: the other console did not take the kind of console that asks"
	case 0x6:
		return "dt: the other console's system software refused the request"
	}
	return fmt.Sprintf("dt: the other console refused the request (result %#x)", e.Result)
}

// ErrNotPressed tells that nobody pressed the console's power button in time.
var ErrNotPressed = errors.New("dt: the other console's power button was not pressed in time")

// the hardware values a power request is tried with, when none is given
var hardwareTried = []uint32{3, 1, 2}

// productCode is the product code of a power request for a console's system version: 0x284 from 14.22 on, 0x282 before.
func productCode(systemVersion string) uint32 {
	if len(systemVersion) >= 4 && systemVersion[:4] >= "1422" {
		return 0x284
	}
	return 0x282
}

// powerRequest builds the 88-byte body of 0x91, as a console that wants to receive sends it.
func powerRequest(accountPrefix []byte, c Console, hardware, product uint32) ([]byte, error) {
	if len(accountPrefix) != 32 {
		return nil, errors.New("dt: the account prefix is 32 bytes")
	}
	host, err := hex.DecodeString(c.HostID)
	if err != nil || len(host) != 6 {
		return nil, errors.New("dt: the console gave no host id")
	}
	fw, err := strconv.ParseUint(c.SystemVersion, 16, 32)
	if err != nil {
		return nil, errors.New("dt: the console gave no system version")
	}
	b := make([]byte, powerRequestSize)
	copy(b[0:32], accountPrefix)
	copy(b[32:38], host)
	// (300 at 40 and the ones at 52 and 80 are as a console sends them; what they mean is not known)
	binary.LittleEndian.PutUint32(b[40:], 300)
	binary.LittleEndian.PutUint32(b[44:], hardware)
	binary.LittleEndian.PutUint32(b[48:], product)
	binary.LittleEndian.PutUint32(b[52:], 1)
	copy(b[56:], "np")
	binary.LittleEndian.PutUint32(b[76:], uint32(fw))
	binary.LittleEndian.PutUint32(b[80:], 1)
	binary.LittleEndian.PutUint32(b[84:], uint32(fw))
	return b, nil
}

// clientHandshake is serverHandshake's other end: the 64-byte exchange (ours written first, which either order of
// the console's takes), the keys as derived, and the empty completion record.
func clientHandshake(rw io.ReadWriter, deriver Deriver) (*Session, error) {
	clientValue := make([]byte, 16)
	if _, err := rand.Read(clientValue); err != nil {
		return nil, err
	}
	if _, err := rw.Write(append(append([]byte{}, clientValue...), make([]byte, 48)...)); err != nil {
		return nil, err
	}
	buf := make([]byte, 64)
	if _, err := io.ReadFull(rw, buf); err != nil {
		return nil, err
	}
	out, err := deriver.Derive(clientValue, buf[:16])
	if err != nil {
		return nil, err
	}
	keys, err := KeysFromDerive(out)
	if err != nil {
		return nil, err
	}
	s := &Session{rw: rw, keys: keys}
	if err := s.send(nil); err != nil {
		return nil, fmt.Errorf("dt: completion record: %w", err)
	}
	return s, nil
}

// request sends a command and its body. The commands of a channel are numbered from 1 (sub).
func (s *Session) request(cmd uint8, version uint16, body []byte) error {
	s.sub++
	if err := s.send(CommandHeader{Cmd: cmd, Sub: s.sub, Version: version, BodySize: uint64(len(body))}.Pack()); err != nil {
		return err
	}
	for off := 0; off < len(body); off += BodyChunk {
		if err := s.send(body[off:min(off+BodyChunk, len(body))]); err != nil {
			return err
		}
	}
	return nil
}

// response reads a response header for cmd.
func (s *Session) response(cmd uint8) (CommandHeader, error) {
	hb, err := s.recv()
	if err != nil {
		return CommandHeader{}, err
	}
	h, err := ParseCommandHeader(hb)
	if err != nil {
		return CommandHeader{}, err
	}
	if h.Cmd != cmd {
		return CommandHeader{}, fmt.Errorf("dt: an answer to %#x came for %#x", h.Cmd, cmd)
	}
	return h, nil
}

// Puller is a transfer open with a source console: its two channels.
type Puller struct {
	cfg      PullConfig
	version  uint16
	cmdConn  net.Conn
	dataConn net.Conn
	cmd      *Session
	data     *Session
	closed   bool
}

func (cfg PullConfig) emit(kind, detail string) {
	if cfg.Events != nil {
		select {
		case cfg.Events <- Event{Kind: kind, Detail: detail}:
		default:
		}
	}
}

func (cfg PullConfig) dial(ctx context.Context, port int) (net.Conn, error) {
	if cfg.Dial != nil {
		return cfg.Dial(ctx, port)
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	return d.DialContext(ctx, "tcp4", net.JoinHostPort(cfg.Console.IP.String(), strconv.Itoa(port)))
}

// closeOn closes conn when ctx ends, until the func it gives is called.
func closeOn(ctx context.Context, conn net.Conn) func() {
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			conn.Close()
		case <-stop:
		}
	}()
	return func() { close(stop) }
}

// Pull opens a transfer with the console: the command channel, the request (Events gets "power" when the console
// waits for its button, and "approved" when it was pressed), then the data channel. The Puller must be closed.
func Pull(ctx context.Context, cfg PullConfig) (*Puller, error) {
	if cfg.DataPort == 0 {
		cfg.DataPort = 1005
	}
	if cfg.PressWait == 0 {
		cfg.PressWait = 5 * time.Minute
	}
	if cfg.DataWait == 0 {
		cfg.DataWait = 2 * time.Minute
	}
	if cfg.Console.RequestPort == 0 {
		cfg.Console.RequestPort = 1004
	}
	product := cfg.Product
	if product == 0 {
		product = productCode(cfg.Console.SystemVersion)
	}
	tried := hardwareTried
	if cfg.Hardware != 0 {
		tried = []uint32{cfg.Hardware}
	}
	p := &Puller{cfg: cfg, version: protocolVersion(cfg.Console.SystemVersion)}
	var err error
	for i, hardware := range tried {
		if err = p.ask(ctx, hardware, product); err == nil {
			break
		}
		// the console did not take that kind of console: the next is tried on a new connection
		var refused *PowerError
		if !errors.As(err, &refused) || refused.Result != 0x17 || i == len(tried)-1 {
			return nil, err
		}
	}
	if err = p.openData(ctx); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// ask opens the command channel and sends the power request; it ends when the console approves.
func (p *Puller) ask(ctx context.Context, hardware, product uint32) error {
	body, err := powerRequest(p.cfg.AccountPrefix, p.cfg.Console, hardware, product)
	if err != nil {
		return err
	}
	conn, err := p.cfg.dial(ctx, p.cfg.Console.RequestPort)
	if err != nil {
		return fmt.Errorf("dt: the other console did not answer: %w", err)
	}
	done := closeOn(ctx, conn)
	defer done()
	fail := func(err error) error {
		conn.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	sess, err := clientHandshake(conn, p.cfg.Deriver)
	if err != nil {
		return fail(fmt.Errorf("dt: command channel: %w", err))
	}
	p.cfg.emit("log", "cmd channel: handshake + keys ok")
	if err := sess.request(0x91, p.version, body); err != nil {
		return fail(err)
	}
	for {
		h, err := sess.response(0x91)
		if err != nil {
			var timeout net.Error
			if errors.As(err, &timeout) && timeout.Timeout() {
				return fail(ErrNotPressed)
			}
			return fail(err)
		}
		p.cfg.emit("log", fmt.Sprintf("0x91 result %#x body=%d (hardware %d)", h.Result, h.BodySize, hardware))
		switch h.Result {
		case 33:
			// the console waits for its power button
			p.cfg.emit("power", "")
			_ = conn.SetDeadline(time.Now().Add(p.cfg.PressWait))
			continue
		case 0:
			if h.BodySize > 0 {
				if _, err := sess.recvBody(h.BodySize); err != nil {
					return fail(err)
				}
			}
			_ = conn.SetDeadline(time.Time{})
			p.cmdConn, p.cmd = conn, sess
			p.cfg.emit("approved", "")
			return nil
		default:
			return fail(&PowerError{Result: h.Result})
		}
	}
}

// openData opens the data channel, which the console may take a while to listen on after the approval, and waits
// until the console says it is ready (0xA0).
func (p *Puller) openData(ctx context.Context) error {
	deadline := time.Now().Add(p.cfg.DataWait)
	var conn net.Conn
	var err error
	for {
		if conn, err = p.cfg.dial(ctx, p.cfg.DataPort); err == nil {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("dt: the other console did not open the transfer: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	p.dataConn = conn
	done := closeOn(ctx, conn)
	defer done()
	fail := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	sess, err := clientHandshake(conn, p.cfg.Deriver)
	if err != nil {
		return fail(fmt.Errorf("dt: data channel: %w", err))
	}
	p.data = sess
	p.cfg.emit("log", "data channel: handshake + keys ok")
	_ = conn.SetDeadline(time.Now().Add(p.cfg.DataWait))
	if err := sess.request(0xA0, p.version, le64(11)); err != nil {
		return fail(err)
	}
	for {
		h, err := sess.response(0xA0)
		if err != nil {
			return fail(err)
		}
		if h.Result == 0x23 {
			// it is preparing: its next answer comes by itself
			continue
		}
		if h.Result != 0 {
			return fmt.Errorf("dt: the other console could not prepare the transfer (result %#x)", h.Result)
		}
		break
	}
	_ = conn.SetDeadline(time.Time{})
	return nil
}

// entryRequest is the body of 0xB2: what is asked for (1 the metadata, 2 an entry's files) and of which entry.
func entryRequest(fileType, id uint32) []byte {
	return append(le32(fileType), le32(id)...)
}

// MetadataMax is the most a metadata database may be.
const MetadataMax = 256 << 20

// Metadata reads the console's metadata database: what it has to transfer.
func (p *Puller) Metadata(ctx context.Context) ([]byte, error) {
	done := closeOn(ctx, p.dataConn)
	defer done()
	if err := p.data.request(0xB2, p.version, entryRequest(1, 1)); err != nil {
		return nil, err
	}
	h, err := p.data.response(0xB2)
	if err != nil {
		return nil, err
	}
	if h.Result != 0 || h.BodySize == 0 || h.BodySize > MetadataMax {
		return nil, fmt.Errorf("dt: the other console gave no list of its data (result %#x, %d bytes)", h.Result, h.BodySize)
	}
	return p.data.recvBody(h.BodySize)
}

// Fetch reads the files of one entry. For each file, open is given its console path and size and gives where its
// bytes go; a nil writer skips the file. progress is told the bytes read so far.
func (p *Puller) Fetch(ctx context.Context, id uint32, open func(path string, size uint64) (io.WriteCloser, error), progress func(done uint64)) error {
	done := closeOn(ctx, p.dataConn)
	defer done()
	fail := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if err := p.data.request(0xB2, p.version, entryRequest(2, id)); err != nil {
		return fail(err)
	}
	h, err := p.data.response(0xB2)
	if err != nil {
		return fail(err)
	}
	if h.Result != 0 {
		return fmt.Errorf("dt: the other console did not give that data (result %#x)", h.Result)
	}
	var total uint64
	for {
		rec, err := p.data.recv()
		if err != nil {
			return fail(err)
		}
		if len(rec) != Gfp5HeaderSize || binary.LittleEndian.Uint32(rec) != gfp5Magic {
			return errors.New("dt: a file's header was expected")
		}
		if rec[274] == 1 {
			return nil
		}
		size := binary.LittleEndian.Uint64(rec[0xF0:])
		name := rec[gfp5PathOff : gfp5PathOff+gfp5PathMax]
		if i := strings.IndexByte(string(name), 0); i >= 0 {
			name = name[:i]
		}
		w, err := open(string(name), size)
		if err != nil {
			return err
		}
		for got := uint64(0); got < size; {
			chunk, err := p.data.recv()
			if err == nil && (len(chunk) == 0 || uint64(len(chunk)) > size-got) {
				err = errors.New("dt: a file came with more bytes than its header says")
			}
			if err == nil && w != nil {
				_, err = w.Write(chunk)
			}
			if err != nil {
				if w != nil {
					w.Close()
				}
				return fail(err)
			}
			got += uint64(len(chunk))
			total += uint64(len(chunk))
			if progress != nil {
				progress(total)
			}
		}
		if w != nil {
			if err := w.Close(); err != nil {
				return err
			}
		}
	}
}

// Close tells the console the transfer is over (0x94), so that it goes back to normal, and closes the channels. It
// is safe to call twice.
func (p *Puller) Close() {
	if p.closed {
		return
	}
	p.closed = true
	// (nothing ends the data channel: the console is told on the command channel)
	if p.dataConn != nil {
		p.dataConn.Close()
	}
	if p.cmd != nil && p.cmdConn != nil {
		_ = p.cmdConn.SetDeadline(time.Now().Add(5 * time.Second))
		if p.cmd.request(0x94, p.version, le64(0)) == nil {
			_, _ = p.cmd.response(0x94)
			p.cfg.emit("log", "0x94 sent: the console goes back to normal")
		}
	}
	if p.cmdConn != nil {
		p.cmdConn.Close()
	}
}

// RemoteUser is a user of the source console.
type RemoteUser struct {
	ID        uint32
	Name      string
	AccountID uint64
}

// RemoteSave is one entry of the source console that is a game's saves: all the saves of a game of a user, which
// the console transfers as one.
type RemoteSave struct {
	ID      uint32
	UserID  uint32
	TitleID string
	Root    string // "savedata_prospero" for a PS5 game, "savedata" for a PS4 one
	Path    string // the console's folder, with its last "/"
	Size    uint64
}

var remoteSavePath = regexp.MustCompile(`^/user/home/([0-9a-f]{8})/(savedata_prospero|savedata)/([A-Z]{4}[0-9]{5})/$`)

// ReadMetadata lists the users and the saves a metadata database names.
func ReadMetadata(db []byte) ([]RemoteUser, []RemoteSave, error) {
	tmp, err := os.CreateTemp("", "mp-dt-pull-*.db")
	if err != nil {
		return nil, nil, err
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.Write(db); err != nil {
		tmp.Close()
		return nil, nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, nil, err
	}
	h, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, nil, err
	}
	defer h.Close()
	var users []RemoteUser
	rows, err := h.Query(`SELECT user_id, ifnull(user_name, ''), ifnull(account_id, 0), ifnull(uuid, '') FROM user_info_tbl`)
	if err != nil {
		return nil, nil, fmt.Errorf("dt: the list of the other console's data: %w", err)
	}
	for rows.Next() {
		var id, account int64
		var name, uuid string
		if err := rows.Scan(&id, &name, &account, &uuid); err != nil {
			rows.Close()
			return nil, nil, err
		}
		// (a console may keep the account id in uuid, as 16 hex digits)
		if v, err := strconv.ParseUint(uuid, 16, 64); account == 0 && err == nil && len(uuid) == 16 {
			account = int64(v)
		}
		users = append(users, RemoteUser{ID: uint32(id), Name: name, AccountID: uint64(account)})
	}
	rows.Close()
	var saves []RemoteSave
	rows, err = h.Query(`SELECT id, path, actual_size FROM dir_entry_info_tbl WHERE target_type = 3 ORDER BY path`)
	if err != nil {
		return nil, nil, fmt.Errorf("dt: the list of the other console's data: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, size int64
		var p string
		if err := rows.Scan(&id, &p, &size); err != nil {
			return nil, nil, err
		}
		if !strings.HasSuffix(p, "/") {
			p += "/"
		}
		m := remoteSavePath.FindStringSubmatch(p)
		if m == nil || id < 0 || id > 0xFFFFFFFF || size < 0 {
			continue
		}
		uid, _ := strconv.ParseUint(m[1], 16, 32)
		saves = append(saves, RemoteSave{ID: uint32(id), UserID: uint32(uid), TitleID: m[3], Root: m[2], Path: p, Size: uint64(size)})
	}
	return users, saves, rows.Err()
}
