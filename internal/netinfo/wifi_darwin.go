package netinfo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// CurrentWiFi queries system_profiler, which takes a few seconds.
func CurrentWiFi(ctx context.Context) (WiFi, error) {
	out, err := exec.CommandContext(ctx, "system_profiler", "-json", "SPAirPortDataType").Output()
	if err != nil {
		return WiFi{}, fmt.Errorf("system_profiler: %w", err)
	}
	w, err := parseProfiler(out)
	if err != nil {
		return WiFi{}, err
	}
	w.IP = ipv4Of(w.Interface)
	return w, nil
}

// SavedNetworks lists the networks this computer has joined before, in the
// system's order of preference. Unlike the name of the current network, which
// needs the Location permission, macOS gives this list to any program.
func SavedNetworks(ctx context.Context, iface string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "networksetup", "-listpreferredwirelessnetworks", iface).Output()
	if err != nil {
		return nil, fmt.Errorf("networksetup: %w", err)
	}
	return parseSavedNetworks(string(out)), nil
}

// parseSavedNetworks reads a header line followed by names indented with a tab.
// Other spaces may belong to the name.
func parseSavedNetworks(out string) []string {
	var names []string
	for line := range strings.Lines(out) {
		if name, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "\t"); ok && name != "" {
			names = append(names, name)
		}
	}
	return names
}

func parseProfiler(out []byte) (WiFi, error) {
	var report struct {
		Data []struct {
			Interfaces []struct {
				Name    string `json:"_name"`
				Current struct {
					PHYMode string `json:"spairport_network_phymode"`
					Channel string `json:"spairport_network_channel"`
				} `json:"spairport_current_network_information"`
			} `json:"spairport_airport_interfaces"`
		} `json:"SPAirPortDataType"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return WiFi{}, fmt.Errorf("system_profiler: %w", err)
	}
	for _, d := range report.Data {
		for _, i := range d.Interfaces {
			// Virtual interfaces such as awdl0 have no PHY mode.
			if i.Current.PHYMode != "" {
				return WiFi{Interface: i.Name, PHYMode: i.Current.PHYMode, Channel: i.Current.Channel}, nil
			}
		}
	}
	return WiFi{}, errors.New("this computer is not connected to Wi-Fi")
}
