// Package elian implements the sending side of MediaTek Elian SmartConnection,
// the protocol that hands Wi-Fi credentials to a speaker in setup mode.
//
// The data travels in the destination addresses of multicast datagrams: the
// speaker sniffs the air and reads the multicast MAC addresses, which are not
// encrypted. The protocol was recovered from libelianjni.so v5.1.1.
package elian

import (
	"crypto/aes"
	"crypto/pbkdf2"
	"crypto/sha1"
	"errors"
	"fmt"
	"net/netip"
)

// Port is the UDP destination port of every Elian datagram.
const Port = 8888

const (
	maxSSID     = 32
	maxPassword = 64
	maxPayload  = 256
)

// Datagram sizes let the speaker tell the two protocol versions apart.
const (
	sizeV1 = 18
	sizeV2 = 19
)

var (
	aesKey    = []byte("McdwCnwCdss2_18p")
	targetMAC = [6]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
)

// Datagram is one element of a transmission: where to send and how many bytes.
// The content of the datagram is irrelevant.
type Datagram struct {
	Addr netip.Addr
	Size int
}

// Credentials is what the speaker receives.
type Credentials struct {
	SSID     string
	Password string
	// Custom is the last two octets of the sender's IP plus a tag, for example
	// "1.91(AP)&0". Only protocol V2 carries it.
	Custom string
}

func (c Credentials) validate() error {
	if c.SSID == "" {
		return errors.New("SSID is empty")
	}
	if len(c.SSID) > maxSSID {
		return fmt.Errorf("SSID is %d bytes long, the limit is %d", len(c.SSID), maxSSID)
	}
	if len(c.Password) > maxPassword {
		return fmt.Errorf("password is %d bytes long, the limit is %d", len(c.Password), maxPassword)
	}
	return nil
}

func (c Credentials) pmk() ([]byte, error) {
	return pbkdf2.Key(sha1.New, c.Password, []byte(c.SSID), 4096, 32)
}

// PacketV1 builds the older packet:
// MAC[6], plaintext length, auth mode, SSID length, password length,
// AES(SSID | password | 01 20 PMK).
func PacketV1(c Credentials) ([]byte, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	plain := []byte(c.SSID + c.Password)
	if c.Password != "" {
		pmk, err := c.pmk()
		if err != nil {
			return nil, err
		}
		plain = append(append(plain, 1, 0x20), pmk...)
	}
	enc, err := encrypt(plain)
	if err != nil {
		return nil, err
	}
	pkt := append([]byte{}, targetMAC[:]...)
	pkt = append(pkt, byte(len(plain)), 0, byte(len(c.SSID)), byte(len(c.Password)))
	return append(pkt, enc...), nil
}

// PacketV2 builds the newer packet: a 12-byte header followed by encrypted TLVs
// (02 SSID, 03 password, 05 PMK, 7F custom). The sum of all bytes is 0 mod 256.
func PacketV2(c Credentials) ([]byte, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	if len(c.Custom) > 255 {
		return nil, errors.New("custom tag is too long")
	}
	plain := tlv(nil, 0x02, []byte(c.SSID))
	if c.Password != "" {
		pmk, err := c.pmk()
		if err != nil {
			return nil, err
		}
		plain = tlv(plain, 0x03, []byte(c.Password))
		plain = tlv(plain, 0x05, pmk)
	}
	if c.Custom != "" {
		plain = tlv(plain, 0x7f, []byte(c.Custom))
	}
	if len(plain) > maxPayload {
		return nil, fmt.Errorf("payload is %d bytes long, the limit is %d", len(plain), maxPayload)
	}
	enc, err := encrypt(plain)
	if err != nil {
		return nil, err
	}
	pkt := append([]byte{}, targetMAC[:]...)
	pkt = append(pkt, 0x04, 0x00, 0x0c, byte(len(enc)), 0, 0)
	pkt = append(pkt, enc...)
	var sum byte
	for _, b := range pkt {
		sum += b
	}
	pkt[10] = -sum
	return pkt, nil
}

func tlv(dst []byte, tag byte, value []byte) []byte {
	return append(append(dst, tag, byte(len(value))), value...)
}

// encrypt is AES-128-ECB with zero padding. ECB is what the speaker expects.
func encrypt(plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	out := make([]byte, (len(plain)+aes.BlockSize-1)/aes.BlockSize*aes.BlockSize)
	copy(out, plain)
	for i := 0; i < len(out); i += aes.BlockSize {
		block.Encrypt(out[i:i+aes.BlockSize], out[i:i+aes.BlockSize])
	}
	return out, nil
}

// SequencesV1 returns the sync and data sequences for a V1 packet.
func SequencesV1(pkt []byte) [][]Datagram {
	return [][]Datagram{syncSequence(sizeV1), dataSequence(pkt, sizeV1)}
}

// SequencesV2 returns the sync and data sequences for a V2 packet.
func SequencesV2(pkt []byte) [][]Datagram {
	return [][]Datagram{syncSequence(sizeV2), dataSequence(pkt, sizeV2)}
}

func syncSequence(size int) []Datagram {
	m := targetMAC
	return []Datagram{
		{addr(18, 18, 18), sizeV1}, // 18 bytes in both versions
		{addr(19, 19, 19), size},
		{addr(20, 20, 20), size},
		{addr(21, m[0], m[1]), size},
		{addr(22, m[2], m[3]), size},
		{addr(23, m[4], m[5]), size},
	}
}

// dataSequence puts two packet bytes into the last octets of each address; the
// second octet carries the position.
func dataSequence(pkt []byte, size int) []Datagram {
	out := make([]Datagram, 0, (len(pkt)+1)/2)
	for i := 0; i < len(pkt); i += 2 {
		var second byte
		if i+1 < len(pkt) {
			second = pkt[i+1]
		}
		out = append(out, Datagram{addr(byte(21+i/2), pkt[i], second), size})
	}
	return out
}

func addr(b, c, d byte) netip.Addr { return netip.AddrFrom4([4]byte{234, b, c, d}) }
