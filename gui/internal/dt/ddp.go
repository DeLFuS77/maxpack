// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"encoding/hex"
	"fmt"
	"net"
	"strings"
)

// Discovery answers the retail console's DDP probes so the console lists the PC as a source console. The console
// broadcasts "SRCH * HTTP/1.1" (and, once chosen, "LAUNCH4 * HTTP/1.1") on UDP 1006; the reply is an HTTP-like text of
// name:value lines. SRCH advertises the console type, name and system version; LAUNCH4 tells it which address to open
// the data channel to. Fields and format follow GarlicTransfer's responder.
type Discovery struct {
	HostID        string // 12 hex chars; the sentinel 020000000001 marks a non-physical source
	HostName      string // shown on the console, e.g. "MaxPack"
	SystemVersion string // 8 hex digits, e.g. "13600007"
	CommandPort   int    // the TCP command channel port advertised as host-request-port
	DataAddr      []byte // 16-byte DDP host-address of where the data channel listens
}

// DDPPort is the UDP port the console probes.
const DDPPort = 1006

// IPv4Mapped is the 16-byte DDP host-address form of an IPv4 address (IPv4-mapped IPv6: 10 zero bytes, 0xFF 0xFF, the
// 4 address bytes).
func IPv4Mapped(ip net.IP) ([]byte, error) {
	v4 := ip.To4()
	if v4 == nil {
		return nil, fmt.Errorf("dt: not an IPv4 address: %v", ip)
	}
	out := make([]byte, 16)
	out[10], out[11] = 0xFF, 0xFF
	copy(out[12:], v4)
	return out, nil
}

// Reply builds the DDP response for one probe. It returns (reply, true) for a SRCH or LAUNCH4 probe, or (nil, false)
// for anything else.
func (d Discovery) Reply(request []byte) ([]byte, bool) {
	verb, _, _ := strings.Cut(string(request), " ")
	if verb != "SRCH" && verb != "LAUNCH4" {
		return nil, false
	}
	common := "HTTP/1.1 200 Ok\n" +
		"host-id:" + d.HostID + "\n" +
		fmt.Sprintf("host-request-port:%d\n", d.CommandPort) +
		"device-discovery-protocol-version:00030010\n"
	var reply string
	if verb == "SRCH" {
		reply = common + "host-type:PS5\nhost-name:" + d.HostName + "\nsystem-version:" + d.SystemVersion + "\n"
	} else {
		reply = common + "host-network:0\nhost-address:" + hex.EncodeToString(d.DataAddr) + "\n"
	}
	return []byte(reply), true
}
