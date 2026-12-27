// Copyright (C) 2026 Feiyu
// Copyright (C) 2026 ThingsPanel contributors
// SPDX-License-Identifier: GPL-3.0-only
// Modified 2026-12-27: Go read-only port of MiHomeHub RoborockLocalClient;
// one bounded session per poll, strict response validation, no payload logging.
package roborock

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"time"
)

func RandomNumber(low, count uint32) (uint32, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, fmt.Errorf("random source unavailable")
	}
	return low + binary.BigEndian.Uint32(b[:])%count, nil
}

func write(w io.Writer, m Message, key string, connect, ack uint32) error {
	f, err := Encode(m, key, connect, ack)
	if err != nil {
		return err
	}
	for len(f) > 0 {
		n, err := w.Write(f)
		if err != nil || n == 0 {
			return fmt.Errorf("write frame failed")
		}
		f = f[n:]
	}
	return nil
}

// Status implements only get_status, using an already authorized local key.
func Status(ctx context.Context, address, localKey, version string) (map[string]any, error) {
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("device connection failed")
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	if d, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(d)
	} else {
		_ = c.SetDeadline(time.Now().Add(6 * time.Second))
	}
	nonce, err := RandomNumber(10000, 22768)
	if err != nil {
		return nil, err
	}
	hello := Message{Version: version, Seq: 1, Nonce: nonce, Timestamp: uint32(time.Now().Unix()), Protocol: 0}
	if err = write(c, hello, localKey, 0, 0); err != nil {
		return nil, err
	}
	ack, err := Read(c, localKey, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("handshake failed: %w", err)
	}
	if ack.Version != version || ack.Protocol != 1 || ack.Seq != 1 || len(ack.Payload) != 0 {
		return nil, fmt.Errorf("invalid handshake response")
	}
	id, err := RandomNumber(10000, 22768)
	if err != nil {
		return nil, err
	}
	seq, err := RandomNumber(100000, 900000)
	if err != nil {
		return nil, err
	}
	n, err := RandomNumber(10000, 90000)
	if err != nil {
		return nil, err
	}
	ts := uint32(time.Now().Unix())
	inner, _ := json.Marshal(map[string]any{"id": id, "method": "get_status", "params": []any{}})
	payload, _ := json.Marshal(map[string]any{"dps": map[string]any{"101": string(inner)}, "t": ts})
	if err = write(c, Message{Version: version, Seq: seq, Nonce: n, Timestamp: ts, Protocol: 4, Payload: payload}, localKey, nonce, ack.Nonce); err != nil {
		return nil, err
	}
	for i := 0; i < 16; i++ {
		m, err := Read(c, localKey, nonce, ack.Nonce)
		if err != nil {
			return nil, err
		}
		if m.Version != version {
			return nil, fmt.Errorf("response version mismatch")
		}
		// Some firmware sends empty ACKs before the dps.102 response.
		if len(m.Payload) == 0 {
			continue
		}
		skew := time.Now().Unix() - int64(m.Timestamp)
		if skew < -300 || skew > 300 {
			return nil, fmt.Errorf("response timestamp outside 300 second window")
		}
		status, matched, err := response(m.Payload, id)
		if err != nil {
			return nil, err
		}
		if matched {
			return status, nil
		}
	}
	return nil, fmt.Errorf("no matching status response")
}

func response(payload []byte, id uint32) (map[string]any, bool, error) {
	var envelope struct {
		DPS map[string]json.RawMessage `json:"dps"`
	}
	if json.Unmarshal(payload, &envelope) != nil {
		return nil, false, fmt.Errorf("invalid response JSON")
	}
	raw := envelope.DPS["102"]
	if len(raw) == 0 {
		return nil, false, nil
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil, false, fmt.Errorf("invalid response data point")
		}
		raw = []byte(s)
	}
	var rpc struct {
		ID     *uint32         `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &rpc) != nil || rpc.ID == nil {
		return nil, false, fmt.Errorf("invalid RPC response")
	}
	if *rpc.ID != id {
		return nil, false, nil
	}
	if len(rpc.Error) > 0 && string(rpc.Error) != "null" {
		return nil, true, fmt.Errorf("device rejected get_status")
	}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(rpc.Result, &rows) != nil || len(rows) != 1 || rows[0] == nil {
		return nil, true, fmt.Errorf("invalid status result")
	}
	out := map[string]any{}
	for _, field := range []string{"battery", "state", "error_code", "clean_time", "clean_area", "fan_power", "in_cleaning", "water_box_mode", "mop_mode", "dock_type", "dry_status"} {
		r, ok := rows[0][field]
		if !ok {
			continue
		}
		var v int64
		if json.Unmarshal(r, &v) != nil || string(r) == "null" || v < 0 {
			return nil, true, fmt.Errorf("invalid status field %s", field)
		}
		if field == "battery" && v > 100 || field == "state" && v > 65535 {
			return nil, true, fmt.Errorf("status field %s out of range", field)
		}
		out[field] = v
	}
	if _, ok := out["battery"]; !ok {
		return nil, true, fmt.Errorf("status missing battery")
	}
	if _, ok := out["state"]; !ok {
		return nil, true, fmt.Errorf("status missing state")
	}
	return out, true, nil
}
