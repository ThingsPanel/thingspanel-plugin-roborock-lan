// SPDX-License-Identifier: GPL-3.0-only
package roborock

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"io"
	"testing"
)

const testKey = "0123456789abcdef"

type fragmented struct{ r io.Reader }

func (r fragmented) Read(p []byte) (int, error) {
	if len(p) > 1 {
		p = p[:1]
	}
	return r.r.Read(p)
}

func TestFrames(t *testing.T) {
	for _, v := range []string{"1.0", "L01"} {
		t.Run(v, func(t *testing.T) {
			m := Message{Version: v, Seq: 100001, Nonce: 34567, Timestamp: 1700000000, Protocol: 5, Payload: []byte(`{"dps":{"102":"test"}}`)}
			f, err := Encode(m, testKey, 12345, 23456)
			if err != nil {
				t.Fatal(err)
			}
			stream := bytes.NewBuffer(append(append([]byte(nil), f...), f...))
			for i := 0; i < 2; i++ {
				got, err := Read(fragmented{stream}, testKey, 12345, 23456)
				if err != nil || !bytes.Equal(got.Payload, m.Payload) || got.Version != v || got.Seq != m.Seq {
					t.Fatalf("roundtrip: %v", err)
				}
			}
			if _, err := Read(bytes.NewReader(f), "fedcba9876543210", 12345, 23456); err == nil {
				t.Fatal("wrong key accepted")
			}
			if v == "L01" {
				if _, err := Read(bytes.NewReader(f), testKey, 12345, 23457); err == nil {
					t.Fatal("wrong session nonce accepted")
				}
			}
			bad := append([]byte(nil), f...)
			bad[len(bad)-1] ^= 1
			if _, err := Read(bytes.NewReader(bad), testKey, 12345, 23456); err == nil {
				t.Fatal("CRC accepted")
			}
			if _, err := Read(bytes.NewReader(f[:len(f)-1]), testKey, 12345, 23456); err == nil {
				t.Fatal("truncation accepted")
			}
			if v == "L01" {
				bad = append([]byte(nil), f...)
				bad[len(bad)-5] ^= 1
				binary.BigEndian.PutUint32(bad[len(bad)-4:], crc32.ChecksumIEEE(bad[4:len(bad)-4]))
				if _, err := Read(bytes.NewReader(bad), testKey, 12345, 23456); err == nil {
					t.Fatal("tampered GCM tag accepted")
				}
			}
		})
	}
}

func TestShortHelloAndBounds(t *testing.T) {
	// Fixed independent wire fixture: prefix=17, version=1.0, seq=1,
	// ack nonce=23456, timestamp=1700000000, protocol=1, no payload/CRC.
	b, _ := hex.DecodeString("00000011312e300000000100005ba06553f1000001")
	m, err := Read(bytes.NewReader(b), testKey, 0, 0)
	if err != nil || m.Seq != 1 || m.Nonce != 23456 || m.Timestamp != 1700000000 || m.Protocol != 1 {
		t.Fatalf("short hello: %+v %v", m, err)
	}
	for _, n := range []uint32{0, 16, 18, 22, MaxBody + 1, 0xffffffff} {
		var p [4]byte
		binary.BigEndian.PutUint32(p[:], n)
		if _, err := Read(bytes.NewReader(p[:]), testKey, 0, 0); err == nil {
			t.Fatalf("accepted length %d", n)
		}
	}
	b[len(b)-1] = 5
	if _, err := Read(bytes.NewReader(b), testKey, 0, 0); err == nil {
		t.Fatal("short RPC accepted")
	}
	f, _ := Encode(Message{Version: "1.0", Seq: 1, Protocol: 1}, testKey, 0, 0)
	if _, err := Read(bytes.NewReader(f), testKey, 0, 0); err != nil {
		t.Fatal(err)
	}
	f[len(f)-1] ^= 1
	if _, err := Read(bytes.NewReader(f), testKey, 0, 0); err == nil {
		t.Fatal("empty frame bad CRC accepted")
	}
}

func TestTimestampEncoding(t *testing.T) {
	// 0x12345678 -> [5,6,3,7,1,2,0,4] -> 67482315.
	m := Message{Version: "1.0", Timestamp: 0x12345678}
	// MD5 vector generated independently from the literal ASCII derivation string.
	if hex.EncodeToString(key(m, testKey)) != "321868d364f8f27696b71e4170fa55c6" {
		t.Fatalf("key derivation: %x", key(m, testKey))
	}
}
