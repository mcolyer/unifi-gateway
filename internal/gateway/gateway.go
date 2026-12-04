// Package gateway runs a read-only OPNsense gateway emulator.
package gateway

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mcolyer/unifi-gateway/internal/inform"
)

type Config struct {
	Controller      string `json:"controller"`
	LAN             string `json:"lan_interface"`
	WAN             string `json:"wan_interface"`
	StateFile       string `json:"state_file"`
	Hostname        string `json:"hostname"`
	Firmware        string `json:"firmware"`
	DHCP            string `json:"dhcp"`
	FirewallTraffic bool   `json:"firewall_traffic"`
}

type state struct {
	Key     string `json:"key"`
	GCM     bool   `json:"gcm"`
	Version string `json:"config_version"`
}

type Gateway struct {
	autoFirmware      bool
	nextFirmwareCheck time.Time
	config            Config
	lan, wan          *net.Interface
	state             state
	started           time.Time
	wanChanged        time.Time
	wanDown           bool
	rejections        int
	http              *http.Client
	firewallStates    map[string]firewallState
	firewallTraffic   map[string]traffic
}

func New(config Config) (*Gateway, error) {
	u, err := url.Parse(config.Controller)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("controller must be an HTTP(S) inform URL without credentials or fragments")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/inform"
	}
	config.Controller = u.String()
	if config.LAN == "" || config.WAN == "" || config.LAN == config.WAN || config.StateFile == "" {
		return nil, errors.New("configure distinct LAN and WAN interfaces and a state file")
	}
	if config.DHCP != "" && config.DHCP != "kea" && config.DHCP != "dnsmasq" {
		return nil, errors.New("dhcp must be kea, dnsmasq, or empty")
	}
	config.Firmware = strings.TrimSpace(config.Firmware)
	autoFirmware := config.Firmware == "" || strings.EqualFold(config.Firmware, "latest")
	if autoFirmware {
		config.Firmware = fallbackFirmware
	}
	if config.Hostname == "" {
		config.Hostname, err = os.Hostname()
		if err != nil {
			return nil, err
		}
	}
	lan, err := net.InterfaceByName(config.LAN)
	if err != nil {
		return nil, fmt.Errorf("LAN interface: %w", err)
	}
	if len(lan.HardwareAddr) != 6 {
		return nil, errors.New("LAN interface must have a six-byte MAC")
	}
	wan, err := net.InterfaceByName(config.WAN)
	if err != nil {
		return nil, fmt.Errorf("WAN interface: %w", err)
	}
	g := &Gateway{config: config, autoFirmware: autoFirmware, lan: lan, wan: wan, started: time.Now(), http: &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}}
	data, err := os.ReadFile(config.StateFile)
	if err == nil {
		if err := json.Unmarshal(data, &g.state); err != nil {
			return nil, fmt.Errorf("decode adoption state: %w", err)
		}
		if g.state.Key != "" && !validKey(g.state.Key) {
			return nil, errors.New("invalid key in adoption state")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read adoption state: %w", err)
	}
	return g, nil
}

func validKey(key string) bool {
	value, err := hex.DecodeString(key)
	return err == nil && len(value) == 16
}

func (g *Gateway) save(next state) error {
	tmp, err := os.CreateTemp(filepath.Dir(g.config.StateFile), ".unifi-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := json.NewEncoder(tmp).Encode(next); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), g.config.StateFile); err != nil {
		return err
	}
	g.state = next
	return nil
}

type interfaceReport struct {
	port
	IP      string `json:"ip,omitempty"`
	Netmask string `json:"netmask,omitempty"`
}

func (g *Gateway) payload(ctx context.Context) (map[string]any, error) {
	lan, err := net.InterfaceByName(g.lan.Name)
	if err != nil {
		return nil, err
	}
	ip, mask, subnet := ipv4(lan)
	if ip == "" {
		return nil, errors.New("LAN interface has no IPv4 address")
	}
	uptime := int64(time.Since(g.started).Seconds())
	adopted := g.state.Key != ""
	p := map[string]any{
		"hostname": g.config.Hostname, "mac": g.lan.HardwareAddr.String(), "ip": ip,
		"model": "UXGPRO", "model_display": "UniFi Gateway Pro", "version": g.config.Firmware,
		"inform_url": g.config.Controller, "uptime": uptime, "state": 0, "default": !adopted,
	}
	wan, err := net.InterfaceByName(g.wan.Name)
	if err != nil {
		return nil, err
	}
	hosts, leases := clientsOnLAN(ctx, lan.Name, g.lan.HardwareAddr.String(), ip, subnet, g.config.DHCP)
	g.updateTraffic(ctx, subnet, hosts)
	ports := make([]port, 0, 2)
	interfaces := make([]interfaceReport, 0, 2)
	networks := make([]map[string]any, 0, 2)
	assignments := make([]map[string]any, 0, 2)
	for i, iface := range []*net.Interface{wan, lan} {
		group := []string{"WAN", "LAN"}[i]
		name := fmt.Sprintf("eth%d", i)
		addr, netmask, networkPrefix := ipv4(iface)
		addresses, ipv6 := interfaceAddresses(iface)
		rx, tx, rxPackets, txPackets := counters(ctx, iface.Name)
		entry := port{Index: i + 1, Name: name, Interface: name, Group: group, Type: "wire",
			MAC: iface.HardwareAddr.String(), Up: iface.Flags&net.FlagRunning != 0, Enabled: true,
			RXBytes: rx, TXBytes: tx, RXPackets: rxPackets, TXPackets: txPackets, IPv6: ipv6}
		if i == 1 {
			entry.Clients = &hosts
		}
		ports = append(ports, entry)
		interfaces = append(interfaces, interfaceReport{port: entry, IP: addr, Netmask: netmask})
		network := map[string]any{"name": name, "ip": addr, "netmask": netmask,
			"networkgroup": group, "ifname": name, "port_idx": i + 1, "is_uplink": i == 0, "addresses": addresses}
		if networkPrefix != nil {
			prefixBits, _ := networkPrefix.Mask.Size()
			network["address"] = fmt.Sprintf("%s/%d", addr, prefixBits)
		}
		if i == 1 {
			network["active_dhcp_lease_count"] = len(leases)
		}
		networks = append(networks, network)
		assignments = append(assignments, map[string]any{"ifname": name, "port_idx": i + 1,
			"networkgroup": group, "role": strings.ToLower(group), "enable": true})
	}
	p["state"], p["adopted"], p["type"] = 2, adopted, "uxg"
	p["inform_ip"] = g.informIP(ctx)
	p["connect_request_ip"] = ip
	p["connect_request_port"] = "36424"
	p["serial"] = strings.ToUpper(strings.ReplaceAll(g.lan.HardwareAddr.String(), ":", ""))
	p["netmask"], p["uplink"] = mask, "eth0"
	p["time"], p["time_ms"] = time.Now().Unix(), time.Now().UnixMilli()
	p["cfgversion"] = g.state.Version
	p["port_table"], p["if_table"], p["network_table"] = ports, interfaces, networks
	p["num_port"] = len(ports)
	p["config_port_table"], p["ethernet_overrides"] = assignments, assignments
	p["ipv4_active_leases"] = leases
	p["udapi_version"] = map[string]any{"version": 48, "versionDetail": map[string]int{"interfaces": 40, "routes/tables": 1}}
	p["gw_caps"] = map[string]any{}
	p["fw2_caps"] = 2
	p["config_network_wan"] = map[string]string{"type": "dhcp"}
	routes := []map[string]any{{"pfx": subnet.String(), "nh": []map[string]string{{"intf": "eth1", "t": "C>*"}}}}
	upstream := defaultGateway(ctx, wan.Name)
	if upstream != "" {
		routes = append(routes, map[string]any{"pfx": "0.0.0.0/0",
			"nh": []map[string]string{{"intf": "eth0", "metric": "1/0", "t": "S>*", "via": upstream}}})
	}
	p["routes"] = routes
	if monitor, found := wanStatus(ctx, wan.Name, upstream); found {
		p["uptime_stats"] = map[string]any{"WAN": g.wanReport(monitor)}
	}
	if !adopted {
		// Match the factory-default UXG payload from the OPNsense fork.
		p["state"] = 1
		p["cfgversion"] = "?"
		p["_default_key"] = true
		p["x_authkey"] = inform.DiscoveryKey
	}
	return p, nil
}

func (g *Gateway) informIP(ctx context.Context) string {
	controller, _ := url.Parse(g.config.Controller) // validated by New
	host := controller.Hostname()
	if net.ParseIP(host) != nil {
		return host
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err == nil {
		for _, ip := range addresses {
			if ip.To4() != nil {
				return ip.String()
			}
		}
		if len(addresses) > 0 {
			return addresses[0].String()
		}
	}
	return host
}

func (g *Gateway) wanReport(status monitorStatus) map[string]any {
	down := status.Status == "down"
	if g.wanChanged.IsZero() || g.wanDown != down {
		g.wanChanged = time.Now()
		g.wanDown = down
	}
	availability := 100 - min(100, max(0, leadingNumber(status.Loss)))
	elapsed := int64(time.Since(g.wanChanged).Seconds())
	if down {
		availability = 0
	}
	target := status.Monitor
	if net.ParseIP(target) == nil {
		target = status.Address
	}
	latency := int(max(0, leadingNumber(status.Delay)))
	check := map[string]any{"availability": availability, "latency_average": latency, "target": target, "type": "icmp"}
	report := map[string]any{"availability": availability, "latency_average": latency, "downtime": 0,
		"monitors": []any{check}, "alerting_monitors": []any{check}}
	if down {
		report["downtime"] = elapsed
	} else {
		report["uptime"] = max(1, elapsed)
	}
	return report
}

type response struct {
	Type       string `json:"_type"`
	Interval   int    `json:"interval"`
	Management string `json:"mgmt_cfg"`
}

func (g *Gateway) exchange(ctx context.Context) (time.Duration, error) {
	const defaultInterval = 10 * time.Second
	payload, err := g.payload(ctx)
	if err != nil {
		return defaultInterval, err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return defaultInterval, err
	}
	key, _ := hex.DecodeString(first(g.state.Key, inform.DiscoveryKey))
	packet, err := inform.Encode(g.lan.HardwareAddr, key, data, g.state.GCM)
	if err != nil {
		return defaultInterval, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.config.Controller, bytes.NewReader(packet))
	if err != nil {
		return defaultInterval, err
	}
	req.Header.Set("Content-Type", "application/x-binary")
	req.Header.Set("User-Agent", "AirControl Agent v1.0")
	res, err := g.http.Do(req)
	if err != nil {
		return defaultInterval, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound && g.state.Key == "" {
		slog.Debug("waiting for adoption in UniFi Network")
		return defaultInterval, nil
	}
	if res.StatusCode == http.StatusBadRequest && g.state.Key != "" {
		g.rejections++
		if g.rejections >= 3 {
			if err := g.save(state{}); err != nil {
				return defaultInterval, fmt.Errorf("clear rejected adoption state: %w", err)
			}
			g.rejections = 0
			slog.Info("controller repeatedly rejected the device; restarting discovery")
			return time.Second, nil
		}
		return defaultInterval, fmt.Errorf("controller rejected adopted inform (%d of 3)", g.rejections)
	}
	g.rejections = 0
	if res.StatusCode != http.StatusOK {
		if g.state.Key == "" {
			return defaultInterval, fmt.Errorf("controller returned HTTP %d during discovery or adoption", res.StatusCode)
		}
		return defaultInterval, fmt.Errorf("controller returned HTTP %d for adopted inform", res.StatusCode)
	}
	const limit = inform.MaxPayload + 64*1024
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return defaultInterval, err
	}
	if len(body) > limit {
		return defaultInterval, errors.New("controller response exceeds size limit")
	}
	decoded, err := inform.Decode(key, body)
	if err != nil {
		return defaultInterval, fmt.Errorf("decode controller response: %w", err)
	}
	var reply response
	if err := json.Unmarshal(decoded, &reply); err != nil {
		return defaultInterval, err
	}
	switch reply.Type {
	case "setparam":
		next := g.state
		for _, line := range strings.Split(reply.Management, "\n") {
			name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
			if !ok {
				continue
			}
			switch name {
			case "authkey":
				if !validKey(value) {
					return defaultInterval, errors.New("controller returned an invalid adoption key")
				}
				next.Key = value
			case "cfgversion":
				next.Version = value
			case "use_aes_gcm":
				switch strings.ToLower(value) {
				case "false", "0", "disabled", "no":
					next.GCM = false
				default:
					next.GCM = true
				}
			}
		}
		if next.Key == "" {
			return defaultInterval, errors.New("adoption response is missing an auth key")
		}
		if next != g.state {
			if err := g.save(next); err != nil {
				return defaultInterval, fmt.Errorf("persist adoption state: %w", err)
			}
			slog.Info("updated device adoption state")
		}
	case "setdefault":
		if err := g.save(state{}); err != nil {
			return defaultInterval, fmt.Errorf("reset adoption state: %w", err)
		}
	case "noop":
	default:
		slog.Debug("ignored controller response", "type", reply.Type)
	}
	if reply.Interval > 0 && reply.Interval <= 300 {
		return time.Duration(reply.Interval) * time.Second, nil
	}
	return defaultInterval, nil
}

func (g *Gateway) Run(ctx context.Context) {
	for ctx.Err() == nil {
		g.refreshFirmware(ctx)
		delay, err := g.exchange(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Warn("inform failed", "error", err)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
