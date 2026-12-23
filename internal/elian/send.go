package elian

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/ipv4"
)

// giveUpAfter is the number of consecutive failures from the very start after
// which sending is considered impossible.
const giveUpAfter = 200

// ErrCannotSend means that not a single datagram could be sent. On macOS the
// usual reason is a denied Local Network permission.
var ErrCannotSend = errors.New("cannot send multicast")

// PacketWriter is the part of net.PacketConn used for sending.
type PacketWriter interface {
	WriteTo(p []byte, addr net.Addr) (int, error)
}

// Progress describes how a transmission is going.
type Progress struct {
	Sent    int
	Failed  int
	LastErr error
}

// Open returns a socket whose multicast leaves through the interface owning ip.
func Open(ip netip.Addr) (net.PacketConn, error) {
	ifi, err := interfaceByIP(ip)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenPacket("udp4", netip.AddrPortFrom(ip, 0).String())
	if err != nil {
		return nil, err
	}
	p := ipv4.NewPacketConn(conn)
	if err := errors.Join(p.SetMulticastInterface(ifi), p.SetMulticastTTL(1), p.SetMulticastLoopback(false)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("configure multicast on %s: %w", ifi.Name, err)
	}
	return conn, nil
}

func interfaceByIP(ip netip.Addr) (*net.Interface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, ifi := range ifaces {
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr() == ip {
				return &ifi, nil
			}
		}
	}
	return nil, fmt.Errorf("no network interface has address %s", ip)
}

// Broadcast repeats the sequences until ctx is done, which is not an error.
// Each interval it sends one datagram of every sequence, evenly spaced: bursts
// could be aggregated into one frame by the Wi-Fi driver.
func Broadcast(ctx context.Context, conns []PacketWriter, seqs [][]Datagram, interval time.Duration, report func(Progress)) error {
	if len(conns) == 0 || len(seqs) == 0 {
		return errors.New("nothing to send")
	}
	gap := interval / time.Duration(len(seqs))
	pos := make([]int, len(seqs))
	buf := make([]byte, sizeV2)
	timer := time.NewTimer(0)
	defer timer.Stop()
	var p Progress
	var lastReport time.Time
	for {
		for k, seq := range seqs {
			select {
			case <-ctx.Done():
				report(p)
				return nil
			case <-timer.C:
			}
			d := seq[pos[k]]
			pos[k] = (pos[k] + 1) % len(seq)
			payload := buf[:d.Size]
			for i := range payload {
				payload[i] = byte(rand.IntN(128))
			}
			dst := net.UDPAddrFromAddrPort(netip.AddrPortFrom(d.Addr, Port))
			for _, c := range conns {
				if _, err := c.WriteTo(payload, dst); err != nil {
					p.Failed++
					p.LastErr = err
				} else {
					p.Sent++
				}
			}
			timer.Reset(gap)
		}
		if p.Sent == 0 && p.Failed >= giveUpAfter {
			return fmt.Errorf("%w: %w", ErrCannotSend, p.LastErr)
		}
		if time.Since(lastReport) >= time.Second {
			lastReport = time.Now()
			report(p)
		}
	}
}
