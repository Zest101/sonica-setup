package speaker

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
)

// ReportPort is where a speaker announces itself after joining the network.
const ReportPort = 18800

// Report is a speaker's announcement.
type Report struct {
	Name string
	IP   netip.Addr
	MAC  string
}

// ListenReports opens the announcement port.
func ListenReports() (net.PacketConn, error) {
	conn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", ReportPort))
	if err != nil {
		return nil, fmt.Errorf("listen for speaker announcements: %w", err)
	}
	return conn, nil
}

// ReadReport returns the next announcement, skipping other datagrams. It fails
// when conn is closed or its deadline passes.
func ReadReport(conn net.PacketConn) (Report, error) {
	buf := make([]byte, 2048)
	for {
		n, _, err := conn.ReadFrom(buf)
		var ne net.Error
		if errors.Is(err, net.ErrClosed) || errors.As(err, &ne) && ne.Timeout() {
			return Report{}, err
		}
		if err != nil {
			continue // for example, an ICMP error caused by an earlier send
		}
		if r, ok := ParseReport(string(buf[:n])); ok {
			return r, nil
		}
	}
}

// ParseReport reads "<name> REPORT ADDRESS TO OREMOTE: <ip>:<port> <mac> BROADCASTTYPE:<n>".
func ParseReport(msg string) (Report, bool) {
	name, rest, ok := strings.Cut(strings.Trim(msg, "\x00 \r\n"), " REPORT ADDRESS TO OREMOTE:")
	fields := strings.Fields(rest)
	if !ok || len(fields) == 0 {
		return Report{}, false
	}
	host, _, _ := strings.Cut(fields[0], ":")
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return Report{}, false
	}
	r := Report{Name: strings.TrimSpace(name), IP: ip}
	if len(fields) > 1 && !strings.HasPrefix(fields[1], "BROADCASTTYPE") {
		r.MAC = fields[1]
	}
	return r, true
}
