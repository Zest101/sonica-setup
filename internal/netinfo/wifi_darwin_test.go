package netinfo

import (
	"slices"
	"testing"
)

func TestParseSavedNetworks(t *testing.T) {
	got := parseSavedNetworks("Preferred networks on en0:\n\tHome\n\tCafé 5G \n\n")
	if want := []string{"Home", "Café 5G "}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := parseSavedNetworks("en7 is not a Wi-Fi interface.\n"); len(got) != 0 {
		t.Errorf("got %q", got)
	}
}

func TestParseProfiler(t *testing.T) {
	w, err := parseProfiler([]byte(`{"SPAirPortDataType":[{"spairport_airport_interfaces":[
		{"_name":"awdl0","spairport_current_network_information":{"spairport_network_type":"x"}},
		{"_name":"en0","spairport_current_network_information":{"spairport_network_phymode":"802.11ax","spairport_network_channel":"36 (5GHz, 80MHz)"}}]}]}`))
	if err != nil || w.Interface != "en0" || !w.BlocksElian() {
		t.Errorf("got %+v, %v", w, err)
	}
	if (WiFi{PHYMode: "802.11ac"}).BlocksElian() {
		t.Error("802.11ac must not block Elian")
	}
	if _, err := parseProfiler([]byte(`{"SPAirPortDataType":[{"spairport_airport_interfaces":[{"_name":"en0"}]}]}`)); err == nil {
		t.Error("a disconnected interface was accepted")
	}
}
