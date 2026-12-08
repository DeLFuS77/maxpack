// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"net"
	"strings"
	"testing"
)

func testDiscovery() Discovery {
	addr, _ := IPv4Mapped(net.ParseIP("192.168.1.50"))
	return Discovery{HostID: "020000000001", HostName: "MaxPack", SystemVersion: "13600007", CommandPort: 1004, DataAddr: addr}
}

func TestIPv4Mapped(t *testing.T) {
	got, err := IPv4Mapped(net.ParseIP("192.168.1.50"))
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xFF, 0xFF, 192, 168, 1, 50}
	if string(got) != string(want) {
		t.Errorf("got %v", got)
	}
	if _, err := IPv4Mapped(net.ParseIP("::1")); err == nil {
		t.Error("IPv6 should error")
	}
}

func TestDiscoverySRCH(t *testing.T) {
	reply, ok := testDiscovery().Reply([]byte("SRCH * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n"))
	if !ok {
		t.Fatal("SRCH should be answered")
	}
	s := string(reply)
	for _, want := range []string{"HTTP/1.1 200 Ok\n", "host-type:PS5\n", "host-name:MaxPack\n", "system-version:13600007\n", "host-id:020000000001\n", "host-request-port:1004\n", "device-discovery-protocol-version:00030010\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("SRCH reply missing %q", want)
		}
	}
}

func TestDiscoveryLAUNCH4(t *testing.T) {
	reply, ok := testDiscovery().Reply([]byte("LAUNCH4 * HTTP/1.1\n"))
	if !ok {
		t.Fatal("LAUNCH4 should be answered")
	}
	s := string(reply)
	if !strings.Contains(s, "host-network:0\n") {
		t.Errorf("missing host-network")
	}
	// 192.168.1.50 mapped = 0000000000000000000000000ffffc0a80132
	if !strings.Contains(s, "host-address:00000000000000000000ffffc0a80132\n") {
		t.Errorf("missing/!wrong host-address in %q", s)
	}
}

func TestDiscoveryIgnoresOther(t *testing.T) {
	if _, ok := testDiscovery().Reply([]byte("GET / HTTP/1.1\n")); ok {
		t.Error("non-DDP probe should be ignored")
	}
}
