package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	firmwareURL      = "https://fw-update.ubnt.com/api/firmware-latest?filter=eq~~platform~~UXGPROV2&filter=eq~~channel~~release&filter=eq~~product~~unifi-firmware"
	fallbackFirmware = "5.1.26.33914"
)

var firmwareVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([.+][0-9]+)?$`)

func latestFirmware(ctx context.Context, client *http.Client, endpoint string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("firmware API returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		Embedded struct {
			Firmware []struct {
				Version string `json:"version"`
			} `json:"firmware"`
		} `json:"_embedded"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return "", err
	}
	if len(result.Embedded.Firmware) == 0 || !firmwareVersion.MatchString(result.Embedded.Firmware[0].Version) {
		return "", fmt.Errorf("firmware API returned no valid UXG Pro version")
	}
	version := strings.TrimPrefix(result.Embedded.Firmware[0].Version, "v")
	return strings.Replace(version, "+", ".", 1), nil
}

func (g *Gateway) refreshFirmware(ctx context.Context) {
	if !g.autoFirmware || time.Now().Before(g.nextFirmwareCheck) {
		return
	}
	version, err := latestFirmware(ctx, g.http, firmwareURL)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("could not look up latest UXG Pro firmware", "error", err, "reporting", g.config.Firmware)
		}
		g.nextFirmwareCheck = time.Now().Add(time.Hour)
		return
	}
	g.nextFirmwareCheck = time.Now().Add(24 * time.Hour)
	if version != g.config.Firmware {
		g.config.Firmware = version
		slog.Info("reporting UXG Pro firmware", "version", version)
	}
}
