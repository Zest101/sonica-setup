//go:build !darwin

package netinfo

import "context"

// CurrentWiFi is not implemented here yet.
func CurrentWiFi(context.Context) (WiFi, error) { return WiFi{}, ErrUnsupported }

// SavedNetworks is not implemented here yet.
func SavedNetworks(context.Context, string) ([]string, error) { return nil, ErrUnsupported }
