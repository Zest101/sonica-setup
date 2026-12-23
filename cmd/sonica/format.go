package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Zest101/sonica-setup/internal/speaker"
)

// hiddenKeys are protocol details of no interest to the user.
var hiddenKeys = map[string]bool{"msgType": true, "connectId": true, "appHandle": true, "appSelectGroup": true, "msgId": true}

// noise are messages the speaker sends on every login.
var noise = []int{speaker.MsgSynchronizing, speaker.MsgAppTimeResult, speaker.MsgAppTimeFinish, speaker.MsgRegisteredApps}

// formatPush renders a push message for a human.
func formatPush(p speaker.Push, showPassword bool) string {
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(string(p.Data)))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return fmt.Sprintf("[%d %s] cannot decode: %v", p.Type, speaker.MsgName(p.Type), err)
	}
	if pwd, _ := m["pwd"].(string); pwd != "" && !showPassword {
		m["pwd"] = "(hidden, use --show-password)"
	}
	if p.Type == speaker.MsgAbout {
		if net, ok := m["networkInfo"].(map[string]any); ok {
			switch fmt.Sprint(net["networkConnection"]) {
			case "1":
				net["networkConnection"] = "1 (cable)"
			case "2":
				net["networkConnection"] = "2 (Wi-Fi)"
			}
		}
	}
	if p.Type == speaker.MsgVolumeList {
		// speakerMute is inverted: true means the sound is on.
		list, _ := m["speakerVolumeList"].([]any)
		for _, item := range list {
			if sp, ok := item.(map[string]any); ok {
				if on, ok := sp["speakerMute"].(bool); ok {
					delete(sp, "speakerMute")
					sp["muted"] = !on
				}
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%d %s]\n", p.Type, speaker.MsgName(p.Type))
	writeMap(&b, m, "  ")
	return strings.TrimRight(b.String(), "\n")
}

func writeMap(b *strings.Builder, m map[string]any, indent string) {
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !hiddenKeys[k] {
			writeValue(b, k, m[k], indent)
		}
	}
}

func writeValue(b *strings.Builder, key string, v any, indent string) {
	switch v := v.(type) {
	case map[string]any:
		fmt.Fprintf(b, "%s%s:\n", indent, key)
		writeMap(b, v, indent+"  ")
	case []any:
		fmt.Fprintf(b, "%s%s: (%d)\n", indent, key, len(v))
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				fmt.Fprintf(b, "%s  - %v\n", indent, item)
				continue
			}
			// Simple fields go on one line, nested ones below it.
			var line []string
			nested := map[string]any{}
			for _, k := range slices.Sorted(maps.Keys(m)) {
				switch m[k].(type) {
				case map[string]any, []any:
					nested[k] = m[k]
				default:
					line = append(line, fmt.Sprintf("%s=%v", k, m[k]))
				}
			}
			fmt.Fprintf(b, "%s  - %s\n", indent, strings.Join(line, "  "))
			writeMap(b, nested, indent+"    ")
		}
	default:
		fmt.Fprintf(b, "%s%s: %v\n", indent, key, v)
	}
}
