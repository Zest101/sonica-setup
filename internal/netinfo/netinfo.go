// Package netinfo finds the computer's Wi-Fi interface and its radio mode.
package netinfo

import (
	"errors"
	"net"
	"net/netip"
	"strings"
)

// ErrUnsupported means Wi-Fi detection is not implemented for this OS.
var ErrUnsupported = errors.New("Wi-Fi detection is not supported on this system")

// WiFi describes the current Wi-Fi connection.
type WiFi struct {
	Interface string
	IP        netip.Addr // invalid if not connected
	PHYMode   string     // for example "802.11ax"; empty if unknown
	Channel   string     // for example "36 (5GHz, 80MHz)"
}

// BlocksElian reports whether the radio mode prevents the speaker from hearing
// setup data: it cannot decode the frames of Wi-Fi 6 and later.
func (w WiFi) BlocksElian() bool {
	return strings.HasSuffix(w.PHYMode, "ax") || strings.HasSuffix(w.PHYMode, "be")
}

func ipv4Of(name string) netip.Addr {
	ifi, err := net.InterfaceByName(name)
	if err != nil {
		return netip.Addr{}
	}
	addrs, _ := ifi.Addrs()
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLinkLocalUnicast() {
			return p.Addr()
		}
	}
	return netip.Addr{}
}

// Address is an IPv4 address of a local network interface.
type Address struct {
	Interface string
	IP        netip.Addr
}

// Addresses lists candidates for sending when Wi-Fi cannot be detected.
func Addresses() []Address {
	var out []Address
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagBroadcast == 0 {
			continue
		}
		if ip := ipv4Of(i.Name); ip.IsValid() {
			out = append(out, Address{i.Name, ip})
		}
	}
	return out
}
