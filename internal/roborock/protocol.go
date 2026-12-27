// Copyright (C) 2026 Feiyu
// Copyright (C) 2026 ThingsPanel contributors
// SPDX-License-Identifier: GPL-3.0-only
// Modified 2026-12-27: Go port of MiHomeHub RoborockProtocol at a73bd5937b8a4578ea0eda41739b5fb4fdfba292;
// bounded length-prefixed reads, mandatory CRC validation, no broadcast or control commands.
package roborock

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
)

const Salt = "TXdfu$jyZ#TZHsg4"
const MaxBody = 19 + 65535 + 4

type Message struct {
	Version               string
	Seq, Nonce, Timestamp uint32
	Protocol              uint16
	Payload               []byte
}

func key(m Message, localKey string) []byte {
	h := fmt.Sprintf("%08x", m.Timestamp)
	b := []byte{h[5], h[6], h[3], h[7], h[1], h[2], h[0], h[4]}
	b = append(b, []byte(localKey+Salt)...)
	if m.Version == "L01" {
		k := sha256.Sum256(b)
		return k[:]
	}
	k := md5.Sum(b)
	return k[:]
}

func gcmParts(m Message, connect, ack uint32) ([]byte, []byte) {
	b := make([]byte, 20)
	for i, v := range []uint32{m.Seq, connect, ack, m.Nonce, m.Timestamp} {
		binary.BigEndian.PutUint32(b[i*4:], v)
	}
	ivInput := make([]byte, 12)
	for i, v := range []uint32{m.Seq, m.Nonce, m.Timestamp} {
		binary.BigEndian.PutUint32(ivInput[i*4:], v)
	}
	h := sha256.Sum256(ivInput)
	return h[:12], b
}

func crypt(m Message, localKey string, connect, ack uint32, decrypt bool) ([]byte, error) {
	if len(m.Payload) == 0 {
		return nil, nil
	}
	block, err := aes.NewCipher(key(m, localKey))
	if err != nil {
		return nil, fmt.Errorf("invalid cipher")
	}
	if m.Version == "L01" {
		g, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		iv, aad := gcmParts(m, connect, ack)
		if decrypt {
			p, err := g.Open(nil, iv, m.Payload, aad)
			if err != nil {
				return nil, fmt.Errorf("payload authentication failed")
			}
			return p, nil
		}
		return g.Seal(nil, iv, m.Payload, aad), nil
	}
	if decrypt {
		if len(m.Payload)%aes.BlockSize != 0 {
			return nil, fmt.Errorf("invalid encrypted length")
		}
		p := make([]byte, len(m.Payload))
		for i := 0; i < len(p); i += aes.BlockSize {
			block.Decrypt(p[i:i+aes.BlockSize], m.Payload[i:i+aes.BlockSize])
		}
		n := int(p[len(p)-1])
		if n < 1 || n > aes.BlockSize || n > len(p) {
			return nil, fmt.Errorf("payload decryption failed")
		}
		for _, b := range p[len(p)-n:] {
			if int(b) != n {
				return nil, fmt.Errorf("payload decryption failed")
			}
		}
		return p[:len(p)-n], nil
	}
	n := aes.BlockSize - len(m.Payload)%aes.BlockSize
	p := append([]byte(nil), m.Payload...)
	for i := 0; i < n; i++ {
		p = append(p, byte(n))
	}
	for i := 0; i < len(p); i += aes.BlockSize {
		block.Encrypt(p[i:i+aes.BlockSize], p[i:i+aes.BlockSize])
	}
	return p, nil
}

func Encode(m Message, localKey string, connect, ack uint32) ([]byte, error) {
	if m.Version != "1.0" && m.Version != "L01" {
		return nil, fmt.Errorf("unsupported version")
	}
	p, err := crypt(m, localKey, connect, ack, false)
	if err != nil {
		return nil, err
	}
	if len(p) > 65535 {
		return nil, fmt.Errorf("payload too large")
	}
	f := make([]byte, 4+19+len(p)+4)
	binary.BigEndian.PutUint32(f, uint32(len(f)-4))
	copy(f[4:7], m.Version)
	binary.BigEndian.PutUint32(f[7:], m.Seq)
	binary.BigEndian.PutUint32(f[11:], m.Nonce)
	binary.BigEndian.PutUint32(f[15:], m.Timestamp)
	binary.BigEndian.PutUint16(f[19:], m.Protocol)
	binary.BigEndian.PutUint16(f[21:], uint16(len(p)))
	copy(f[23:], p)
	binary.BigEndian.PutUint32(f[len(f)-4:], crc32.ChecksumIEEE(f[4:len(f)-4]))
	return f, nil
}

// Read consumes exactly one TCP frame. io.ReadFull handles fragmented and coalesced packets.
// A 17-byte payload-free HELLO/ACK frame is an upstream documented device variant.
func Read(r io.Reader, localKey string, connect, ack uint32) (Message, error) {
	var m Message
	prefix := make([]byte, 4)
	if _, err := io.ReadFull(r, prefix); err != nil {
		return m, fmt.Errorf("read frame header failed")
	}
	n := binary.BigEndian.Uint32(prefix)
	if n != 17 && (n < 23 || n > MaxBody) {
		return m, fmt.Errorf("invalid frame length")
	}
	b := make([]byte, int(n))
	if _, err := io.ReadFull(r, b); err != nil {
		return m, fmt.Errorf("read frame body failed")
	}
	m.Version = string(b[:3])
	if m.Version != "1.0" && m.Version != "L01" {
		return m, fmt.Errorf("unsupported version")
	}
	m.Seq = binary.BigEndian.Uint32(b[3:])
	m.Nonce = binary.BigEndian.Uint32(b[7:])
	m.Timestamp = binary.BigEndian.Uint32(b[11:])
	m.Protocol = binary.BigEndian.Uint16(b[15:])
	if n == 17 {
		if m.Protocol != 1 && m.Protocol != 3 {
			return m, fmt.Errorf("invalid short acknowledgement")
		}
		return m, nil
	}
	l := int(binary.BigEndian.Uint16(b[17:]))
	if l+23 != len(b) {
		return m, fmt.Errorf("payload length mismatch")
	}
	if crc32.ChecksumIEEE(b[:len(b)-4]) != binary.BigEndian.Uint32(b[len(b)-4:]) {
		return m, fmt.Errorf("CRC mismatch")
	}
	m.Payload = b[19 : 19+l]
	p, err := crypt(m, localKey, connect, ack, true)
	if err != nil {
		return m, err
	}
	m.Payload = p
	return m, nil
}
