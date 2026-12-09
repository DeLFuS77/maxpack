// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// SaveItem is one file to stream: its 1304-byte GFP5 header, and a function that opens its bytes.
type SaveItem struct {
	Header []byte
	Size   uint64
	Open   func() (io.ReadCloser, error)
}

// SaveSource provides what the retail console pulls during a transfer: the metadata DB (opcode 0xB2 fileType 1) and
// the files of the save (fileType 2/3) as GFP5 items, plus the terminating header's id and the destination user's
// login id (opcode 0xB5). A single save is transferred per session.
type SaveSource interface {
	Metadata() ([]byte, error)
	Items() ([]SaveItem, error)
	FinalFileID() uint32
	LoginID(userID uint32) string
}

// Config describes how the source console advertises itself and which ports it binds.
type Config struct {
	HostID        string // 12 hex chars; 020000000001 marks a non-physical source
	HostName      string // shown on the console
	SystemVersion string // 8 hex digits, e.g. "13600007"
	CommandPort   int    // stock 1004
	DataPort      int    // stock 1005
	DiscoveryPort int    // stock 1006
	AdvertiseIP   net.IP // the address the console opens the data channel to
	AccountPrefix []byte // SHA-256 of the destination's 8-byte account id (first 32 bytes of the power request)
}

// Event is a progress note from a running transfer.
type Event struct {
	Kind   string // "status", "power", "done", "error"
	Detail string
}

// Server poses as the source console: it answers DDP probes and serves the command and data channels, deriving the
// session keys through the jailbroken console and streaming the save the SaveSource holds.
type Server struct {
	cfg     Config
	deriver Deriver
	source  SaveSource
	events  chan<- Event

	dataAddr []byte
	mu       sync.Mutex
	closers  []io.Closer
	done     bool
}

// NewServer builds a source server. events may be nil.
func NewServer(cfg Config, deriver Deriver, source SaveSource, events chan<- Event) (*Server, error) {
	if cfg.AdvertiseIP == nil {
		return nil, fmt.Errorf("dt: Config.AdvertiseIP is required")
	}
	addr, err := IPv4Mapped(cfg.AdvertiseIP)
	if err != nil {
		return nil, err
	}
	return &Server{cfg: cfg, deriver: deriver, source: source, events: events, dataAddr: addr}, nil
}

func (s *Server) emit(kind, detail string) {
	if s.events != nil {
		select {
		case s.events <- Event{Kind: kind, Detail: detail}:
		default:
		}
	}
}

// Run binds the discovery, command and data sockets and serves until ctx is cancelled or a transfer completes.
func (s *Server) Run(ctx context.Context) error {
	udp, err := net.ListenUDP("udp", &net.UDPAddr{Port: s.cfg.DiscoveryPort})
	if err != nil {
		return fmt.Errorf("dt: bind discovery udp %d: %w", s.cfg.DiscoveryPort, err)
	}
	cmd, err := net.Listen("tcp", fmt.Sprintf(":%d", s.cfg.CommandPort))
	if err != nil {
		udp.Close()
		return fmt.Errorf("dt: bind command tcp %d: %w", s.cfg.CommandPort, err)
	}
	data, err := net.Listen("tcp", fmt.Sprintf(":%d", s.cfg.DataPort))
	if err != nil {
		udp.Close()
		cmd.Close()
		return fmt.Errorf("dt: bind data tcp %d: %w", s.cfg.DataPort, err)
	}
	s.track(udp, cmd, data)
	go func() { <-ctx.Done(); s.Close() }()

	s.emit("status", fmt.Sprintf("listening; choose %q on the other console", s.cfg.HostName))
	go s.discoveryLoop(udp)
	go s.acceptLoop(cmd, false)
	go s.acceptLoop(data, true)
	<-ctx.Done()
	return ctx.Err()
}

func (s *Server) track(c ...io.Closer) {
	s.mu.Lock()
	s.closers = append(s.closers, c...)
	s.mu.Unlock()
}

// Close stops all listeners.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	s.done = true
	for _, c := range s.closers {
		c.Close()
	}
}

func (s *Server) discoveryLoop(udp *net.UDPConn) {
	disc := Discovery{HostID: s.cfg.HostID, HostName: s.cfg.HostName, SystemVersion: s.cfg.SystemVersion, CommandPort: s.cfg.CommandPort, DataAddr: s.dataAddr}
	buf := make([]byte, 4096)
	for {
		n, peer, err := udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if reply, ok := disc.Reply(buf[:n]); ok {
			_, _ = udp.WriteToUDP(reply, peer)
		}
	}
}

func (s *Server) acceptLoop(l net.Listener, isData bool) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			var serveErr error
			if isData {
				serveErr = s.serveData(conn)
			} else {
				serveErr = s.serveCommand(conn)
			}
			if serveErr != nil && serveErr != io.EOF {
				s.emit("status", serveErr.Error())
			}
		}()
	}
}

// --- Command channel ---

func (s *Server) serveCommand(conn net.Conn) error {
	sess, err := serverHandshake(conn, s.deriver, true)
	if err != nil {
		s.emit("log", "cmd channel handshake failed: "+err.Error())
		return err
	}
	s.emit("log", "cmd channel: handshake + keys ok")
	for {
		h, body, err := sess.recvCommand()
		if err != nil {
			return err
		}
		s.emit("log", fmt.Sprintf("cmd 0x%02x body=%d", h.Cmd, len(body)))
		var result uint32
		var respBody []byte
		switch h.Cmd {
		case 0x91, 0x93:
			if len(body) < powerRequestSize {
				return fmt.Errorf("dt: malformed power request (%d bytes)", len(body))
			}
			respBody = consoleInfo(body, s.dataAddr)
			if h.Cmd == 0x91 {
				// The console asks for the SOURCE console's power button to be pressed (it shows "press the power
				// button on MaxPack"). The source is this PC, with no button, so it acknowledges automatically: send
				// the "ready" result (33), wait a moment as a real press would take, then fall through to send the
				// console info (result 0) that lets the console stop waiting and open the data channel.
				if err := sess.sendResponse(h, 33, nil, 0); err != nil {
					return err
				}
				s.emit("power", "confirming the transfer for the other console")
				time.Sleep(time.Second)
			}
		case 0x92:
			respBody = body
		case 0xA1, 0x94, 0xB0, 0xB1, 0xB3:
			// no response body
		default:
			result = 2
		}
		if err := sess.sendResponse(h, result, respBody, 0); err != nil {
			return err
		}
		if h.Cmd == 0xA1 {
			if err := sess.send(le32(1000)); err != nil {
				return err
			}
		}
		if h.Cmd == 0x92 || (h.Cmd != 0x91 && h.Cmd != 0x93 && h.Cmd != 0xA1 && h.Cmd != 0xB3) {
			return nil
		}
		if h.Cmd == 0xB3 {
			s.emit("done", "the other console closed the transfer")
			return nil
		}
	}
}

// --- Data channel ---

func (s *Server) serveData(conn net.Conn) error {
	sess, err := serverHandshake(conn, s.deriver, false)
	if err != nil {
		s.emit("log", "data channel handshake failed: "+err.Error())
		return err
	}
	s.emit("log", "data channel: handshake + keys ok")
	for {
		hb, err := sess.recv()
		if err != nil {
			return err
		}
		h, err := ParseCommandHeader(hb)
		if err != nil {
			return err
		}
		s.emit("log", fmt.Sprintf("data 0x%02x body=%d", h.Cmd, h.BodySize))
		if h.Cmd == 0x92 { // echo: header then stream the body back
			if err := sess.sendResponse(h, 0, nil, h.BodySize); err != nil {
				return err
			}
			remaining := h.BodySize
			for remaining > 0 {
				chunk, err := sess.recv()
				if err != nil {
					return err
				}
				if err := sess.send(chunk); err != nil {
					return err
				}
				remaining -= uint64(len(chunk))
			}
			return nil
		}
		var body []byte
		if h.BodySize != 0 {
			if body, err = sess.recvBody(h.BodySize); err != nil {
				return err
			}
		}
		switch h.Cmd {
		case 0xA0:
			for step := 0; step <= 6; step++ {
				result := uint32(0x23)
				if step == 6 {
					result = 0
				}
				if err := sess.send(CommandHeader{Cmd: h.Cmd, Sub: h.Sub, Version: h.Version, Result: result}.Pack()); err != nil {
					return err
				}
			}
		case 0xB2:
			if err := s.serveEntryFiles(sess, h, body); err != nil {
				return err
			}
		case 0xB4:
			if err := s.serveRegistryRead(sess, h, body); err != nil {
				return err
			}
		case 0xB5:
			if err := s.serveUserRegistry(sess, h, body); err != nil {
				return err
			}
		case 0xB1:
			if err := sess.sendResponse(h, 0, nil, 0); err != nil {
				return err
			}
		case 0xB3:
			if err := sess.sendResponse(h, 0, nil, 0); err != nil {
				return err
			}
			s.emit("done", "the other console closed the transfer")
			return nil
		default:
			return fmt.Errorf("dt: unknown data command %#x", h.Cmd)
		}
	}
}

func (s *Server) serveEntryFiles(sess *Session, h CommandHeader, body []byte) error {
	if len(body) < 8 {
		return fmt.Errorf("dt: malformed 0xB2 request")
	}
	fileType := binary.LittleEndian.Uint32(body[0:])
	fileID := binary.LittleEndian.Uint32(body[4:])
	s.emit("log", fmt.Sprintf("  0xB2 fileType=%d fileId=%d", fileType, fileID))
	if fileType == 1 {
		meta, err := s.source.Metadata()
		if err != nil {
			s.emit("log", "  metadata build failed: "+err.Error())
			return err
		}
		s.emit("log", fmt.Sprintf("  sent metadata DB (%d bytes)", len(meta)))
		return sess.sendResponse(h, 0, meta, 0)
	}
	if err := sess.sendResponse(h, 0, nil, 0); err != nil {
		return err
	}
	items, err := s.source.Items()
	if err != nil {
		return err
	}
	for _, it := range items {
		if err := sess.send(it.Header); err != nil {
			return err
		}
		if fileType == 2 {
			rc, err := it.Open()
			if err != nil {
				return err
			}
			if err := streamFile(sess, rc); err != nil {
				rc.Close()
				return err
			}
			rc.Close()
			s.emit("log", fmt.Sprintf("  streamed a file (%d bytes)", it.Size))
		}
	}
	s.emit("log", fmt.Sprintf("  sent %d GFP5 item(s) + final header", len(items)))
	return sess.send(Gfp5Final(s.source.FinalFileID()))
}

func streamFile(sess *Session, rc io.Reader) error {
	buf := make([]byte, BodyChunk)
	for {
		n, err := rc.Read(buf)
		if n > 0 {
			if err := sess.send(buf[:n]); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (s *Server) serveRegistryRead(sess *Session, h CommandHeader, body []byte) error {
	if len(body) < 16 {
		return fmt.Errorf("dt: malformed 0xB4 request")
	}
	key := binary.LittleEndian.Uint32(body[0:])
	valueSize := binary.LittleEndian.Uint64(body[8:])
	s.emit("log", fmt.Sprintf("  0xB4 registry key=%#x size=%d", key, valueSize))
	if valueSize > RecordMax {
		return fmt.Errorf("dt: 0xB4 value size too large")
	}
	var value []byte
	if key == 0x02020000 {
		value = le32(1)
	} else {
		value = make([]byte, valueSize)
	}
	if err := sess.sendResponse(h, 0, nil, 0); err != nil {
		return err
	}
	descriptor := append(le32(0x35505247), body[0:4]...)      // "GRP5" + key
	descriptor = append(descriptor, le64(uint64(body[4]))...) // body[4] widened to u64
	descriptor = append(descriptor, body[8:16]...)            // the value size
	if err := sess.send(descriptor); err != nil {
		return err
	}
	return sess.send(value)
}

func (s *Server) serveUserRegistry(sess *Session, h CommandHeader, body []byte) error {
	if len(body) < 24 {
		return fmt.Errorf("dt: malformed 0xB5 request")
	}
	userID := binary.LittleEndian.Uint32(body[0:])
	key := binary.LittleEndian.Uint32(body[4:])
	valueType := binary.LittleEndian.Uint32(body[8:])
	size := binary.LittleEndian.Uint64(body[16:])
	s.emit("log", fmt.Sprintf("  0xB5 asks user=%08x key=%#x type=%d size=%d", userID, key, valueType, size))
	if size > RecordMax {
		return fmt.Errorf("dt: 0xB5 value size too large")
	}
	var value []byte
	if key == 0x101 && valueType == 1 {
		if login := s.source.LoginID(userID); login != "" {
			value = append([]byte(login), 0)
		}
	}
	if uint64(len(value)) < size {
		value = append(value, make([]byte, size-uint64(len(value)))...)
	} else {
		value = value[:size]
	}
	if err := sess.sendResponse(h, 0, nil, 0); err != nil {
		return err
	}
	descriptor := append(le32(0x35525547), body[0:12]...) // "GUR5" + first 12 bytes
	descriptor = append(descriptor, body[16:24]...)
	if err := sess.send(descriptor); err != nil {
		return err
	}
	return sess.send(value)
}

const powerRequestSize = 88

// consoleInfo is the 72-byte source-console description returned for 0x91/0x93.
func consoleInfo(powerBody, dataAddr []byte) []byte {
	out := make([]byte, 72)
	out[6] = 1
	if len(powerBody) >= 88 {
		copy(out[8:12], powerBody[44:48])  // hardware
		copy(out[12:16], powerBody[48:52]) // product code
		binary.LittleEndian.PutUint16(out[16:], 1)
		binary.LittleEndian.PutUint16(out[18:], 1)
		copy(out[20:37], powerBody[56:73]) // npEnv
		copy(out[32:36], powerBody[76:80]) // version a
		binary.LittleEndian.PutUint32(out[40:], 1)
		copy(out[44:48], powerBody[84:88]) // version b
	}
	copy(out[48:64], dataAddr)
	return out
}

func le32(v uint32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	return b
}

func le64(v uint64) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, v)
	return b
}
