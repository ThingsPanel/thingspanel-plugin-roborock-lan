// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 ThingsPanel contributors
// Local wire format reference: roborocli v1.1.2 docs/protocol.md (see NOTICE).
package roborock

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

const MaxBody = 17 + 2 + 65535 + 4
const headerSize = 17

type Message struct {
	Version               string
	Seq, Nonce, Timestamp uint32
	Protocol              uint16
	Payload               []byte
}

var invalidFrame = errors.New("invalid Roborock frame")
var order = binary.BigEndian

// Legacy key schedules are fixed by the peer. Do not reuse for other protocols.
func key(m Message, local string) []byte {
	stamp := fmt.Sprintf("%08x", m.Timestamp)
	seed := make([]byte, 0, 40)
	for _, i := range []int{5, 6, 3, 7, 1, 2, 0, 4} {
		seed = append(seed, stamp[i])
	}
	seed = append(seed, local...)
	seed = append(seed, "TXdfu$jyZ#TZHsg4"...)
	if m.Version == "1.0" {
		sum := md5.Sum(seed)
		return sum[:]
	}
	sum := sha256.Sum256(seed)
	return sum[:]
}

func words(v ...uint32) []byte {
	buf := make([]byte, 0, len(v)*4)
	for _, n := range v {
		buf = order.AppendUint32(buf, n)
	}
	return buf
}
func (m Message) transform(local string, connect, ack uint32, opening bool) ([]byte, error) {
	if len(local) != 16 || (m.Version != "1.0" && m.Version != "L01") {
		return nil, invalidFrame
	}
	block, err := aes.NewCipher(key(m, local))
	if err != nil {
		return nil, invalidFrame
	}
	if m.Version == "L01" {
		auth, err := cipher.NewGCM(block)
		if err != nil {
			return nil, invalidFrame
		}
		digest := sha256.Sum256(words(m.Seq, m.Nonce, m.Timestamp))
		iv := digest[:auth.NonceSize()]
		aad := words(m.Seq, connect, ack, m.Nonce, m.Timestamp)
		if opening {
			b, err := auth.Open(nil, iv, m.Payload, aad)
			if err != nil {
				return nil, invalidFrame
			}
			return b, nil
		}
		return auth.Seal(nil, iv, m.Payload, aad), nil
	}
	return legacyBlocks(block, m.Payload, opening)
}

// Version 1.0 requires independently encrypted blocks and PKCS#7 padding.
func legacyBlocks(block cipher.Block, src []byte, opening bool) ([]byte, error) {
	size := block.BlockSize()
	if opening && (len(src) == 0 || len(src)%size != 0) {
		return nil, invalidFrame
	}
	out := append([]byte(nil), src...)
	apply := block.Decrypt
	if !opening {
		apply = block.Encrypt
		count := size - len(src)%size
		for i := 0; i < count; i++ {
			out = append(out, byte(count))
		}
	}
	for i := 0; i < len(out); i += size {
		apply(out[i:i+size], out[i:i+size])
	}
	if !opening {
		return out, nil
	}
	n := int(out[len(out)-1])
	good := subtle.ConstantTimeLessOrEq(1, n) & subtle.ConstantTimeLessOrEq(n, size)
	for i := 1; i <= size; i++ {
		inPad := subtle.ConstantTimeLessOrEq(i, n)
		good &= (1 - inPad) | subtle.ConstantTimeByteEq(out[len(out)-i], byte(n))
	}
	if good != 1 {
		return nil, invalidFrame
	}
	return out[:len(out)-n], nil
}
func Encode(m Message, local string, connect, ack uint32) ([]byte, error) {
	if (m.Version != "1.0" && m.Version != "L01") || len(m.Payload) > 65535 {
		return nil, invalidFrame
	}
	body := append([]byte(m.Version), words(m.Seq, m.Nonce, m.Timestamp)...)
	body = order.AppendUint16(body, m.Protocol)
	if len(m.Payload) > 0 {
		data, err := m.transform(local, connect, ack, false)
		if err != nil || len(data) > 65535 {
			return nil, invalidFrame
		}
		body = order.AppendUint16(body, uint16(len(data)))
		body = append(body, data...)
	}
	body = order.AppendUint32(body, crc32.ChecksumIEEE(body))
	return append(words(uint32(len(body))), body...), nil
}

func Read(r io.Reader, local string, connect, ack uint32) (Message, error) {
	var length [4]byte
	if _, err := io.ReadFull(r, length[:]); err != nil {
		return Message{}, err
	}
	size := order.Uint32(length[:])
	if size != headerSize && size != headerSize+4 && (size < headerSize+7 || size > MaxBody) {
		return Message{}, invalidFrame
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(r, raw); err != nil {
		return Message{}, err
	}
	m := Message{Version: string(raw[:3]), Seq: order.Uint32(raw[3:]), Nonce: order.Uint32(raw[7:]), Timestamp: order.Uint32(raw[11:]), Protocol: order.Uint16(raw[15:])}
	if m.Version != "1.0" && m.Version != "L01" {
		return Message{}, invalidFrame
	}
	if size == headerSize {
		if m.Protocol > 1 {
			return Message{}, invalidFrame
		}
		return m, nil
	}
	tail := len(raw) - 4
	if crc32.ChecksumIEEE(raw[:tail]) != order.Uint32(raw[tail:]) {
		return Message{}, invalidFrame
	}
	if tail == headerSize {
		return m, nil
	}
	if int(order.Uint16(raw[headerSize:])) != tail-headerSize-2 {
		return Message{}, invalidFrame
	}
	m.Payload = raw[headerSize+2 : tail]
	var err error
	m.Payload, err = m.transform(local, connect, ack, true)
	if err != nil {
		return Message{}, invalidFrame
	}
	return m, nil
}
