// Package discover finds configured speakers on the local network. A speaker in
// setup mode is not on the network and cannot be found.
package discover

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/Zest101/sonica-setup/internal/speaker"
)

const (
	notifyPort = 7625
	notifyText = "NOTIFY OREMOTE LOGIN"
)

// localPrefixes returns the IPv4 networks of active broadcast interfaces; this
// leaves out loopback and VPN tunnels.
func localPrefixes() ([]netip.Prefix, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := ifi.Addrs()
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err == nil && p.Addr().Is4() && !p.Addr().IsLinkLocalUnicast() {
				out = append(out, p)
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("this computer is not connected to a local network")
	}
	return out, nil
}

func broadcastOf(p netip.Prefix) netip.Addr {
	a := p.Addr().As4()
	for i := p.Bits(); i < 32; i++ {
		a[i/8] |= 1 << (7 - i%8)
	}
	return netip.AddrFrom4(a)
}

// UDP asks speakers to report themselves, the way the original app does. It
// returns after timeout, or settle after the first answer.
func UDP(ctx context.Context, timeout, settle time.Duration) ([]speaker.Report, error) {
	prefixes, err := localPrefixes()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	answers := make(chan speaker.Report)
	type sender struct {
		conn net.PacketConn
		dst  net.Addr
	}
	var senders []sender
	for _, p := range prefixes {
		conn, err := net.ListenPacket("udp4", netip.AddrPortFrom(p.Addr(), 0).String())
		if err != nil {
			continue
		}
		defer conn.Close()
		senders = append(senders, sender{conn, net.UDPAddrFromAddrPort(netip.AddrPortFrom(broadcastOf(p), notifyPort))})
		go func() {
			for {
				r, err := speaker.ReadReport(conn) // answers come to the sending port
				if err != nil {
					return
				}
				select {
				case answers <- r:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	var found []speaker.Report
	var settled <-chan time.Time
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var sendErr error
		sent := false
		for _, s := range senders {
			if _, err := s.conn.WriteTo([]byte(notifyText), s.dst); err != nil {
				sendErr = err
			} else {
				sent = true
			}
		}
		if !sent {
			return nil, fmt.Errorf("cannot send a broadcast: %w", sendErr)
		}
	wait:
		for {
			select {
			case r := <-answers:
				if !slices.ContainsFunc(found, func(f speaker.Report) bool { return f.IP == r.IP }) {
					found = append(found, r)
				}
				if settled == nil {
					settled = time.After(settle)
				}
			case <-settled:
				return found, nil
			case <-ctx.Done():
				if errors.Is(ctx.Err(), context.Canceled) {
					return nil, ctx.Err()
				}
				return found, nil
			case <-tick.C:
				break wait
			}
		}
	}
}

// Sweep tries the control port of every address in the local /24 networks. It
// finds speakers that do not answer broadcasts.
func Sweep(ctx context.Context) ([]netip.Addr, error) {
	prefixes, err := localPrefixes()
	if err != nil {
		return nil, err
	}
	var (
		mu    sync.Mutex
		found []netip.Addr
		wg    sync.WaitGroup
		slots = make(chan struct{}, 128)
		seen  = map[netip.Addr]bool{}
	)
	dialer := net.Dialer{Timeout: 700 * time.Millisecond}
	for _, p := range prefixes {
		base := p.Addr().As4()
		for i := 1; i < 255; i++ {
			base[3] = byte(i)
			ip := netip.AddrFrom4(base)
			if seen[ip] {
				continue
			}
			seen[ip] = true
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				conn, err := dialer.DialContext(ctx, "tcp4", netip.AddrPortFrom(ip, speaker.ControlPort).String())
				if err != nil {
					return
				}
				conn.Close()
				mu.Lock()
				defer mu.Unlock()
				found = append(found, ip)
			})
		}
	}
	wg.Wait()
	slices.SortFunc(found, netip.Addr.Compare)
	return found, ctx.Err()
}
