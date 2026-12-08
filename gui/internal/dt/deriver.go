// SPDX-License-Identifier: GPL-3.0-or-later

package dt

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// StaticDeriver returns a fixed key set regardless of input: for tests and for a loopback run.
type StaticDeriver struct{ Out []byte }

// Derive returns the fixed key set.
func (d StaticDeriver) Derive(_, _ []byte) ([]byte, error) {
	if len(d.Out) != 40 {
		return nil, fmt.Errorf("dt: StaticDeriver needs 40 bytes, has %d", len(d.Out))
	}
	return d.Out, nil
}

// HTTPDeriver asks the jailbroken console (MaxPack on it) to derive the session keys through /dev/ncdt: it POSTs the
// 32-byte handshake pair (client then server) as hex and reads back the 40-byte result. This is the only thing the
// console does during a transfer; the keys never leave the local network.
type HTTPDeriver struct {
	BaseURL string // e.g. "http://192.168.1.10:8095"
	Code    string // the pairing code sent as X-MaxPack-Code
	Client  *http.Client
}

// Derive calls POST /api/transfer/derive?in=<64 hex>.
func (d HTTPDeriver) Derive(clientValue, serverValue []byte) ([]byte, error) {
	in := append(append([]byte{}, clientValue...), serverValue...)
	if len(in) != 32 {
		return nil, fmt.Errorf("dt: derive input is %d bytes, want 32", len(in))
	}
	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	u := d.BaseURL + "/api/transfer/derive?in=" + url.QueryEscape(hex.EncodeToString(in))
	req, err := http.NewRequest(http.MethodPost, u, nil)
	if err != nil {
		return nil, err
	}
	if d.Code != "" {
		req.Header.Set("X-MaxPack-Code", d.Code)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		OK   bool            `json:"ok"`
		Out  string          `json:"out"`
		Code string          `json:"code"`
		Diag json.RawMessage `json:"diag"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("dt: derive response: %w", err)
	}
	if !parsed.OK {
		return nil, fmt.Errorf("dt: console could not derive keys (%s): %s", parsed.Code, string(parsed.Diag))
	}
	out, err := hex.DecodeString(parsed.Out)
	if err != nil || len(out) != 40 {
		return nil, fmt.Errorf("dt: bad derive output")
	}
	return out, nil
}
