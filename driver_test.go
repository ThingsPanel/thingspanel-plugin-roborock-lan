// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ThingsPanel/thingspanel-plugin-roborock-lan/internal/roborock"
	sdk "github.com/thingspanel/device-connector-sdk-go"
)

const simulatorKey = "0123456789abcdef"

func simulator(t *testing.T, version, mode string) map[string]any {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				h, err := roborock.Read(c, simulatorKey, 0, 0)
				if err != nil {
					return
				}
				if h.Version != version || h.Seq != 1 || h.Protocol != 0 || len(h.Payload) != 0 {
					return
				}
				const ackNonce = 23456
				if mode == "short" {
					b := make([]byte, 21)
					binary.BigEndian.PutUint32(b, 17)
					copy(b[4:], version)
					binary.BigEndian.PutUint32(b[7:], 1)
					binary.BigEndian.PutUint32(b[11:], ackNonce)
					binary.BigEndian.PutUint32(b[15:], uint32(time.Now().Unix()))
					binary.BigEndian.PutUint16(b[19:], 1)
					_, _ = c.Write(b)
				} else {
					proto := uint16(1)
					if mode == "bad-hello" {
						proto = 5
					}
					b, _ := roborock.Encode(roborock.Message{Version: version, Seq: 1, Nonce: ackNonce, Timestamp: uint32(time.Now().Unix()), Protocol: proto}, simulatorKey, 0, 0)
					_, _ = c.Write(b)
				}
				r, err := roborock.Read(c, simulatorKey, h.Nonce, ackNonce)
				if err != nil {
					return
				}
				var env struct {
					DPS map[string]string `json:"dps"`
				}
				if json.Unmarshal(r.Payload, &env) != nil {
					return
				}
				var req struct {
					ID     uint32 `json:"id"`
					Method string `json:"method"`
					Params []any  `json:"params"`
				}
				if json.Unmarshal([]byte(env.DPS["101"]), &req) != nil || req.Method != "get_status" || len(req.Params) != 0 || r.Protocol != 4 || r.Seq == 1 {
					return
				}
				if mode == "timeout" {
					var one [1]byte
					_, _ = c.Read(one[:])
					return
				}
				status := map[string]any{"battery": 82, "state": 8, "clean_area": 24000000, "clean_time": 1200, "error_code": 0}
				if mode == "bad-status" {
					status["battery"] = 101
				}
				if mode == "missing" {
					delete(status, "state")
				}
				if mode == "null" {
					status["state"] = nil
				}
				id := req.ID
				if mode == "bad-id" {
					id++
				}
				inner := map[string]any{"id": id, "result": []any{status}}
				if mode == "error" {
					inner["error"] = map[string]any{"message": simulatorKey, "code": -1}
				}
				ib, _ := json.Marshal(inner)
				var dp any = string(ib)
				if mode == "object" {
					dp = inner
				}
				p, _ := json.Marshal(map[string]any{"dps": map[string]any{"102": dp}, "t": time.Now().Unix()})
				if mode == "bad-json" {
					p = []byte("no-json")
				}
				ts := uint32(time.Now().Unix())
				if mode == "stale" {
					ts -= 301
				}
				// Protocol=1 with payload is an upstream documented firmware variant.
				proto := uint16(5)
				if mode == "object" {
					proto = 1
				}
				b, _ := roborock.Encode(roborock.Message{Version: version, Seq: r.Seq, Nonce: 34567, Timestamp: ts, Protocol: proto, Payload: p}, simulatorKey, h.Nonce, ackNonce)
				if mode == "bad-crc" {
					b[len(b)-1] ^= 1
				}
				for _, part := range [][]byte{b[:1], b[1:8], b[8:]} {
					_, _ = c.Write(part)
				}
			}()
		}
	}()
	host, port, _ := net.SplitHostPort(l.Addr().String())
	n, _ := strconv.Atoi(port)
	return map[string]any{"source_id": "test-source", "host": host, "port": n, "device_id": "vacuum-1", "local_key": simulatorKey, "protocol_version": version, "timeout_ms": 1000}
}

func TestDiscoverCollect(t *testing.T) {
	for _, version := range []string{"1.0", "L01"} {
		for _, mode := range []string{"normal", "short", "object"} {
			t.Run(version+"/"+mode, func(t *testing.T) {
				cfg := simulator(t, version, mode)
				d, err := Discover(context.Background(), cfg)
				if err != nil || len(d) != 1 || d[0].ID != "vacuum-1" {
					t.Fatalf("discover: %+v %v", d, err)
				}
				r, err := Collect(context.Background(), cfg)
				if err != nil || r["vacuum-1"]["battery"] != int64(82) || r["vacuum-1"]["clean_area"] != int64(24000000) {
					t.Fatalf("collect: %+v %v", r, err)
				}
				// Exercise the platform list path: stable identity and no localKey in output.
				h := newHandler(sdk.ConnectorInfo{})
				list, err := h.ListDevices(context.Background(), sdk.DeviceListRequest{Voucher: marshal(cfg), Page: 1, PageSize: 10})
				if err != nil || list.Total != 1 || list.List[0].DeviceNumber != deviceNumber("test-source", "vacuum-1") || strings.Contains(marshal(list), simulatorKey) {
					t.Fatalf("platform discovery: %+v %v", list, err)
				}
			})
		}
	}
}

func TestRejectedResponses(t *testing.T) {
	for _, v := range []string{"1.0", "L01"} {
		for _, mode := range []string{"bad-hello", "bad-id", "bad-status", "missing", "null", "error", "bad-json", "stale", "bad-crc", "timeout", "wrong-key"} {
			t.Run(v+"/"+mode, func(t *testing.T) {
				cfg := simulator(t, v, mode)
				cfg["timeout_ms"] = 100
				if mode == "wrong-key" {
					cfg["local_key"] = "fedcba9876543210"
				}
				start := time.Now()
				result, err := Collect(context.Background(), cfg)
				if err == nil || result != nil {
					t.Fatalf("accepted bad response: %+v %v", result, err)
				}
				if strings.Contains(err.Error(), simulatorKey) || strings.Contains(err.Error(), "fedcba9876543210") {
					t.Fatal("credential leaked")
				}
				if time.Since(start) > time.Second {
					t.Fatal("timeout not bounded")
				}
			})
		}
	}
}

func TestConfigAndCancellation(t *testing.T) {
	base := map[string]any{"source_id": "a", "host": "127.0.0.1", "device_id": "v", "local_key": simulatorKey}
	for _, tc := range []struct {
		k string
		v any
	}{
		{"source_id", ""}, {"host", "http://localhost"}, {"host", "127.0.0.1:58867"}, {"device_id", ""}, {"port", 0}, {"port", 1.5}, {"timeout_ms", 30001}, {"protocol_version", "invalid"}, {"local_key", "short"}, {"local_key_env", "INVALID-NAME"},
	} {
		cfg := clone(base)
		cfg[tc.k] = tc.v
		if _, err := parseConfig(cfg); err == nil {
			t.Fatalf("accepted bad %s", tc.k)
		}
	}
	cfg := clone(base)
	cfg["port"] = "58867"
	cfg["timeout_ms"] = "1000"
	if _, err := parseConfig(cfg); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ROBOROCK_UNIT_KEY", simulatorKey)
	cfg = clone(base)
	delete(cfg, "local_key")
	cfg["local_key_env"] = "ROBOROCK_UNIT_KEY"
	if _, err := parseConfig(cfg); err != nil {
		t.Fatal(err)
	}
	cfg["local_key_env"] = "UNSET_ROBOROCK_TEST_KEY"
	t.Setenv("UNSET_ROBOROCK_TEST_KEY", "")
	if _, err := parseConfig(cfg); err == nil {
		t.Fatal("missing env accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Collect(ctx, base); err == nil {
		t.Fatal("canceled call succeeded")
	}
	cfg = simulator(t, "L01", "timeout")
	cfg["timeout_ms"] = 30000
	ctx, cancel = context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := Collect(ctx, cfg); done <- err }()
	time.AfterFunc(20*time.Millisecond, cancel)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled read succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("context cancellation did not interrupt read")
	}
}

// Optional smoke against the standalone live/sim.go; never run against hardware.
func TestStandaloneLiveCase(t *testing.T) {
	if os.Getenv("ROBOROCK_LIVE_SIM") != "1" {
		t.Skip("set ROBOROCK_LIVE_SIM=1 with local simulator running")
	}
	b, err := os.ReadFile("live/case.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Config   map[string]any   `json:"config"`
		RemoteID string           `json:"remote_id"`
		Expected map[string]int64 `json:"expected"`
	}
	if err = json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	c.Config["host"] = "127.0.0.1"
	for _, version := range []string{"1.0", "L01"} {
		c.Config["protocol_version"] = version
		d, err := Discover(context.Background(), c.Config)
		if err != nil || len(d) != 1 || d[0].ID != c.RemoteID {
			t.Fatalf("live discover: %v", err)
		}
		r, err := Collect(context.Background(), c.Config)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range c.Expected {
			if r[c.RemoteID][k] != v {
				t.Fatalf("%s: expected %d got %v", k, v, r[c.RemoteID][k])
			}
		}
	}
}
