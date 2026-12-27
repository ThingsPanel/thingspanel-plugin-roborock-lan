// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 ThingsPanel contributors
package roborock

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"time"
)

var noStatus = errors.New("robot status unavailable")

func randomNonzero() (uint32, error) {
	for {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return 0, noStatus
		}
		if n := order.Uint32(b[:]); n != 0 {
			return n, nil
		}
	}
}

type exchange struct {
	socket         net.Conn
	version, local string
	connect, ack   uint32
}

func (x *exchange) send(seq, nonce uint32, kind uint16, payload []byte) error {
	msg := Message{Version: x.version, Seq: seq, Nonce: nonce, Timestamp: uint32(time.Now().Unix()), Protocol: kind, Payload: payload}
	buf, err := Encode(msg, x.local, x.connect, x.ack)
	if err != nil {
		return noStatus
	}
	n, err := x.socket.Write(buf)
	if err != nil || n != len(buf) {
		return noStatus
	}
	return nil
}
func (x *exchange) receive() (Message, error) {
	m, err := Read(x.socket, x.local, x.connect, x.ack)
	age := time.Now().Unix() - int64(m.Timestamp)
	if err != nil || m.Version != x.version || age < -300 || age > 300 {
		return Message{}, noStatus
	}
	return m, nil
}
func (x *exchange) hello() error {
	if x.send(1, x.connect, 0, nil) != nil {
		return noStatus
	}
	reply, err := x.receive()
	if err != nil || reply.Protocol != 1 || reply.Seq != 1 || len(reply.Payload) != 0 {
		return noStatus
	}
	x.ack = reply.Nonce
	return nil
}
func (x *exchange) query() (map[string]json.RawMessage, error) {
	id, err := randomNonzero()
	if err != nil {
		return nil, err
	}
	nonce, err := randomNonzero()
	if err != nil {
		return nil, err
	}
	call, _ := json.Marshal(map[string]any{"id": id, "method": "get_status", "params": []any{}})
	body, _ := json.Marshal(map[string]any{"t": time.Now().Unix(), "dps": map[string]string{"101": string(call)}})
	if err = x.send(2, nonce, 4, body); err != nil {
		return nil, err
	}
	for skipped := 0; skipped <= 16; skipped++ {
		answer, err := x.receive()
		if err != nil {
			return nil, noStatus
		}
		if (answer.Protocol != 5 && answer.Protocol != 1) || len(answer.Payload) == 0 {
			continue
		}
		var envelope struct{ DPS map[string]json.RawMessage }
		if json.Unmarshal(answer.Payload, &envelope) != nil {
			return nil, noStatus
		}
		data := envelope.DPS["102"]
		if len(data) == 0 {
			continue
		}
		if data[0] == '"' {
			var s string
			if json.Unmarshal(data, &s) != nil {
				return nil, noStatus
			}
			data = []byte(s)
		}
		var reply struct {
			ID     uint32
			Error  json.RawMessage
			Result []map[string]json.RawMessage
		}
		if json.Unmarshal(data, &reply) != nil {
			return nil, noStatus
		}
		if reply.ID != id {
			continue
		}
		if len(reply.Error) > 0 && string(reply.Error) != "null" || len(reply.Result) != 1 || reply.Result[0] == nil {
			return nil, noStatus
		}
		return reply.Result[0], nil
	}
	return nil, noStatus
}

// Status opens a single bounded, read-only session. No raw network errors or peer messages escape.
func Status(ctx context.Context, address, version, local string) (map[string]json.RawMessage, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil, noStatus
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, noStatus
	}
	defer conn.Close()
	if conn.SetDeadline(deadline) != nil {
		return nil, noStatus
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	nonce, err := randomNonzero()
	if err != nil {
		return nil, err
	}
	x := exchange{socket: conn, version: version, local: local, connect: nonce}
	if x.hello() != nil {
		return nil, noStatus
	}
	return x.query()
}
