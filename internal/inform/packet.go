// Package inform encodes the UniFi Network inform wire format.
package inform

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
)

const (
	DiscoveryKey = "ba86f2bbe107c7c57eb5f2690775c712"
	headerSize   = 40
	MaxPayload   = 8 << 20
	encrypted    = 1
	compressed   = 2
	gcmFlag      = 8
)

func Encode(mac net.HardwareAddr, key, payload []byte, gcm bool) ([]byte, error) {
	if len(mac) != 6 || len(payload) > MaxPayload {
		return nil, errors.New("invalid inform MAC or payload size")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(payload); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	header := make([]byte, headerSize)
	copy(header, "TNBU")
	binary.BigEndian.PutUint32(header[4:], 1)
	copy(header[8:], mac)
	binary.BigEndian.PutUint32(header[32:], 1)
	iv := header[16:32]
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	flags := uint16(encrypted | compressed)
	if gcm {
		flags |= gcmFlag
	}
	binary.BigEndian.PutUint16(header[14:], flags)
	if gcm {
		g, err := cipher.NewGCMWithNonceSize(block, len(iv))
		if err != nil {
			return nil, err
		}
		binary.BigEndian.PutUint32(header[36:], uint32(buf.Len()+g.Overhead()))
		return append(header, g.Seal(nil, iv, buf.Bytes(), header)...), nil
	}
	pad := aes.BlockSize - buf.Len()%aes.BlockSize
	body := append(buf.Bytes(), bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(body, body)
	binary.BigEndian.PutUint32(header[36:], uint32(len(body)))
	return append(header, body...), nil
}

func Decode(key, packet []byte) ([]byte, error) {
	if len(packet) < headerSize || string(packet[:4]) != "TNBU" ||
		binary.BigEndian.Uint32(packet[36:]) != uint32(len(packet)-headerSize) {
		return nil, errors.New("invalid inform header")
	}
	header := packet[:headerSize]
	body := packet[headerSize:]
	flags := binary.BigEndian.Uint16(header[14:])
	if flags & ^uint16(encrypted|compressed|gcmFlag) != 0 || flags&encrypted == 0 {
		return nil, fmt.Errorf("unsupported inform flags %#x", flags)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	iv := header[16:32]
	if flags&gcmFlag != 0 {
		g, err := cipher.NewGCMWithNonceSize(block, len(iv))
		if err != nil {
			return nil, err
		}
		body, err = g.Open(nil, iv, body, header)
		if err != nil {
			return nil, err
		}
	} else {
		if len(body) == 0 || len(body)%aes.BlockSize != 0 {
			return nil, errors.New("invalid CBC body length")
		}
		plain := make([]byte, len(body))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, body)
		pad := int(plain[len(plain)-1])
		if pad == 0 || pad > aes.BlockSize || !bytes.Equal(plain[len(plain)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
			return nil, errors.New("invalid CBC padding")
		}
		body = plain[:len(plain)-pad]
	}
	if flags&compressed != 0 {
		zr, err := zlib.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		body, err = io.ReadAll(io.LimitReader(zr, MaxPayload+1))
		if err != nil {
			return nil, err
		}
	}
	if len(body) > MaxPayload {
		return nil, errors.New("inform payload exceeds limit")
	}
	return body, nil
}
