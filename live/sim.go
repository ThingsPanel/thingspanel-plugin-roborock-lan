// SPDX-License-Identifier: GPL-3.0-only
// Standalone local simulator. Run: go run ./live
package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/ThingsPanel/thingspanel-plugin-roborock-lan/internal/roborock"
)

// Public, simulator-only credential. Never use it for a real device.
const testKey = "0123456789abcdef"

func serve(c net.Conn, fault string) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	hello, err := roborock.Read(c, testKey, 0, 0)
	if err != nil || hello.Protocol != 0 || hello.Seq != 1 || len(hello.Payload) != 0 {
		return
	}
	ackNonce := uint32(23456)
	// Real devices may return the compact 17-byte HELLO response without CRC.
	ack := make([]byte, 21)
	binary.BigEndian.PutUint32(ack, 17)
	copy(ack[4:], hello.Version)
	binary.BigEndian.PutUint32(ack[7:], 1)
	binary.BigEndian.PutUint32(ack[11:], ackNonce)
	binary.BigEndian.PutUint32(ack[15:], uint32(time.Now().Unix()))
	binary.BigEndian.PutUint16(ack[19:], 1)
	if _, err = c.Write(ack); err != nil {
		return
	}
	rpc, err := roborock.Read(c, testKey, hello.Nonce, ackNonce)
	if err != nil || rpc.Protocol != 4 || rpc.Version != hello.Version {
		return
	}
	var env struct {
		DPS map[string]string `json:"dps"`
	}
	if json.Unmarshal(rpc.Payload, &env) != nil {
		return
	}
	var request struct {
		ID     uint32 `json:"id"`
		Method string `json:"method"`
		Params []any  `json:"params"`
	}
	if json.Unmarshal([]byte(env.DPS["101"]), &request) != nil || request.ID == 0 || request.Method != "get_status" || len(request.Params) != 0 {
		return
	}
	if fault == "timeout" {
		time.Sleep(9 * time.Second)
		return
	}
	id := request.ID
	if fault == "bad-id" {
		id++
	}
	status := map[string]any{"battery": 82, "state": 8, "error_code": 0, "clean_time": 1200, "clean_area": 24000000, "fan_power": 102, "in_cleaning": 0}
	if fault == "bad-status" {
		status["battery"] = 101
	}
	inner := map[string]any{"id": id, "result": []any{status}}
	if fault == "error" {
		inner = map[string]any{"id": id, "error": map[string]any{"code": -1, "message": "simulator refusal"}}
	}
	b, _ := json.Marshal(inner)
	p, _ := json.Marshal(map[string]any{"t": time.Now().Unix(), "dps": map[string]any{"102": string(b)}})
	frame, err := roborock.Encode(roborock.Message{Version: hello.Version, Seq: rpc.Seq, Nonce: 34567, Timestamp: uint32(time.Now().Unix()), Protocol: 5, Payload: p}, testKey, hello.Nonce, ackNonce)
	if err != nil {
		return
	}
	if fault == "bad-crc" {
		frame[len(frame)-1] ^= 1
	}
	// Deliberately split a response to exercise stream framing.
	for _, part := range [][]byte{frame[:2], frame[2:13], frame[13:]} {
		if _, err := c.Write(part); err != nil {
			return
		}
	}
}

func main() {
	listen := flag.String("listen", "0.0.0.0:58867", "TCP bind address")
	fault := flag.String("fault", "none", "none, timeout, bad-id, bad-status, error, bad-crc")
	flag.Parse()
	switch *fault {
	case "none", "timeout", "bad-id", "bad-status", "error", "bad-crc":
	default:
		log.Fatal("unsupported fault")
	}
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	defer l.Close()
	fmt.Println("sim-roborock-lan listening on", l.Addr(), "(public test key, get_status only)")
	for {
		c, err := l.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go serve(c, *fault)
	}
}
