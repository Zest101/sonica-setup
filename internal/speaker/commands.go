package speaker

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// Push messages that answer commands.
const (
	MsgScanResult     = 1000
	MsgJoinResult     = 1001
	MsgGroupList      = 1205
	MsgVolumeList     = 1501
	MsgBluetoothInfo  = 2101
	MsgAbout          = 2370
	MsgIndicatorInfo  = 2380
	MsgSoundEffect    = 2504
	MsgSetupInfo      = 2580
	MsgVersion        = 3013
	MsgSynchronizing  = 3019
	MsgElianData      = 3300
	MsgAppTimeResult  = 3502
	MsgAppTimeFinish  = 3503
	MsgRegisteredApps = 3504
)

// Target names a speaker the way commands need it.
type Target struct {
	Name  string // full name, "<visible name>/<timestamp>"
	MAC   string // 00-22-DE-..., always the Ethernet one
	Group string
}

// ResetLevel says how much a reset erases. Every level erases the network.
type ResetLevel int

const (
	ResetNetwork ResetLevel = iota
	ResetSettings
	ResetFactory
)

func (c *Client) setup(ctx context.Context, event string, params map[string]any) error {
	params["setupEventType"] = event
	return c.Send(ctx, "/setupcommand", params)
}

// RequestInfo asks for data with a setup event such as "getAboutInfo".
func (c *Client) RequestInfo(ctx context.Context, t Target, event string) error {
	return c.setup(ctx, event, map[string]any{"speakerName": t.Name, "speakerMac": t.MAC})
}

// RequestSetupInfo asks for MsgSetupInfo.
func (c *Client) RequestSetupInfo(ctx context.Context) error {
	return c.setup(ctx, "getSetupInfo", map[string]any{})
}

// RequestVolumes asks for MsgVolumeList.
func (c *Client) RequestVolumes(ctx context.Context, t Target) error {
	return c.Send(ctx, "/soundeventcommand", map[string]any{"soundEventType": "getSpeakerVolumeList", "groupName": t.Group})
}

// SetVolume sets the volume, 0 to 100.
func (c *Client) SetVolume(ctx context.Context, t Target, volume int) error {
	return c.Send(ctx, "/soundeventcommand", map[string]any{
		"soundEventType": "setSingleSpeakerVolume", "speakerMac": t.MAC, "groupName": t.Group,
		"speakerVolume": json.RawMessage(strconv.Itoa(volume) + ".0"), // the app sends a float
		"flag":          strconv.FormatInt(time.Now().UnixMilli(), 10), "itemType": "0",
	})
}

// SetMute mutes or unmutes the speaker.
func (c *Client) SetMute(ctx context.Context, t Target, mute bool) error {
	event := "speakerUnMute"
	if mute {
		event = "speakerSetMute"
	}
	return c.Send(ctx, "/soundeventcommand", map[string]any{"soundEventType": event, "speakerMac": t.MAC, "groupName": t.Group})
}

// Ring makes the speaker play a sound.
func (c *Client) Ring(ctx context.Context) error {
	if c.Log != nil {
		c.Log("/speakerringeventcommand")
	}
	return c.get(ctx, "/speakerringeventcommand", "")
}

// Rename changes the visible name and returns the new full one.
func (c *Client) Rename(ctx context.Context, t Target, name string) (string, error) {
	full := fmt.Sprintf("%s/%d", name, time.Now().UnixMilli())
	return full, c.Send(ctx, "/speakergroupeventcommand", map[string]any{
		"speakerGroupEventType": "changeSpeakerGroupName", "changeSpeakerCount": 1,
		"baseGroupOldName": t.Group, "baseGroupNewName": full, "isChangeGroupName": true,
		"changeSpeakerList": []any{map[string]any{
			"speakerMac": t.MAC, "speakerName": full, "groupOldName": t.Group, "groupNewName": full, "isStereo": false,
		}},
	})
}

// Restart restarts the speaker, keeping its settings.
func (c *Client) Restart(ctx context.Context, t Target) error {
	return c.setup(ctx, "restartSpeakerMulti", map[string]any{
		"speakerMacList": []string{t.MAC}, "groupName": t.Group, "sceneMode": "none"})
}

// Reset erases settings. The speaker leaves the network and enters setup mode.
func (c *Client) Reset(ctx context.Context, t Target, level ResetLevel) error {
	return c.setup(ctx, "resetSpeakerMulti", map[string]any{
		"speakerMacList": []string{t.MAC}, "type": int(level), "groupName": t.Group, "sceneMode": "none"})
}

// ScanWiFi asks for MsgScanResult.
func (c *Client) ScanWiFi(ctx context.Context) error {
	return c.sendSoftAP(ctx, "/scanwirelessap", nil)
}

// JoinWiFi moves the speaker to another network.
func (c *Client) JoinWiFi(ctx context.Context, ssid, password string) error {
	auth := 0
	if password != "" {
		auth = 1
	}
	return c.sendSoftAP(ctx, "/connectwirelessap", map[string]any{"ssid": ssid, "auth": auth, "password": password})
}

// RequestElian asks for MsgElianData, which contains the Wi-Fi password in
// clear text.
func (c *Client) RequestElian(ctx context.Context) error {
	return c.sendSoftAP(ctx, "/getelian", nil)
}
