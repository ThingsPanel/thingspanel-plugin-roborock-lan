// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 ThingsPanel contributors
package roborock

import (
	"bytes"
	"encoding/hex"
	"testing"
)

// Fixed synthetic response frames generated separately with Python cryptography,
// struct.pack (big endian) and zlib.crc32. No Go codec or hardware involved.
func TestIndependentFrames(t *testing.T) {
	for version, wire := range map[string]string{
		"1.0": "00000037312e300000002a000004d212345678000500204bcd01c9f95384d1365bcc12523ae96b91b14f070398de392b117dc9286139370eaf18c9",
		"L01": "000000404c30310000002a000004d21234567800050029b4a975a855d8f7e47bcb91bedfeff735768555def997f0f2f9cc8f9a93e801f543e715394b78e29755e2ae025c",
	} {
		frame, err := hex.DecodeString(wire)
		if err != nil {
			t.Fatal(err)
		}
		m, err := Read(bytes.NewReader(frame), testKey, 100, 200)
		if err != nil || m.Version != version || m.Seq != 42 || m.Nonce != 1234 || m.Timestamp != 0x12345678 || m.Protocol != 5 || string(m.Payload) != `{"dps":{"102":"fixture"}}` {
			t.Fatalf("%s response did not match reference", version)
		}
		got, err := Encode(m, testKey, 100, 200)
		if err != nil || !bytes.Equal(got, frame) {
			t.Fatalf("%s encoding did not match reference", version)
		}
	}
}
