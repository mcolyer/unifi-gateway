package gateway

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type port struct {
	Index     int       `json:"port_idx"`
	Name      string    `json:"name"`
	Interface string    `json:"ifname"`
	Group     string    `json:"networkgroup"`
	Type      string    `json:"type"`
	MAC       string    `json:"mac"`
	Up        bool      `json:"up"`
	Enabled   bool      `json:"enable"`
	RXBytes   uint64    `json:"rx_bytes"`
	TXBytes   uint64    `json:"tx_bytes"`
	RXPackets uint64    `json:"rx_packets"`
	TXPackets uint64    `json:"tx_packets"`
	Clients   *[]client `json:"mac_table,omitempty"`
	IPv6      []string  `json:"ipv6,omitempty"`
}

type client struct {
	MAC        string `json:"mac"`
	IP         string `json:"ip"`
	Hostname   string `json:"hostname,omitempty"`
	Authorized bool   `json:"authorized"`
	Expiry     int64  `json:"leaseExpiry,omitempty"`
	*traffic
}

func command(ctx context.Context, name string, args ...string) []byte {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, name, args...).Output()
	return out
}

func ipv4(iface *net.Interface) (string, string, *net.IPNet) {
	addrs, _ := iface.Addrs()
	for _, addr := range addrs {
		ip, network, err := net.ParseCIDR(addr.String())
		if err == nil && ip.To4() != nil {
			return ip.String(), net.IP(network.Mask).String(), network
		}
	}
	return "", "", nil
}

func interfaceAddresses(iface *net.Interface) (addresses, ipv6 []string) {
	addresses = []string{}
	all, _ := iface.Addrs()
	var global []string
	for _, addr := range all {
		prefix, err := netip.ParsePrefix(addr.String())
		if err != nil {
			continue
		}
		ip := prefix.Addr()
		if ip.Is4() {
			addresses = append(addresses, prefix.String())
		}
		if ip.Is6() && ip.IsGlobalUnicast() && !ip.IsPrivate() {
			ipv6 = append(ipv6, ip.String())
			global = append(global, prefix.String())
		}
	}
	return append(addresses, global...), ipv6
}

func counters(ctx context.Context, name string) (rxBytes, txBytes, rxPackets, txPackets uint64) {
	if runtime.GOOS == "linux" {
		raw, _ := os.ReadFile("/proc/net/dev")
		for _, line := range strings.Split(string(raw), "\n") {
			iface, data, ok := strings.Cut(line, ":")
			if fields := strings.Fields(data); ok && strings.TrimSpace(iface) == name && len(fields) >= 10 {
				return uintValue(fields[0]), uintValue(fields[8]), uintValue(fields[1]), uintValue(fields[9])
			}
		}
	} else if runtime.GOOS == "freebsd" {
		lines := strings.Split(string(command(ctx, "/usr/bin/netstat", "-ibdnW", "-I", name)), "\n")
		header := strings.Fields(lines[0])
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			if len(fields) < len(header) || len(fields) < 3 || fields[0] != name || !strings.HasPrefix(fields[2], "<Link#") {
				continue
			}
			value := func(key string) uint64 {
				if i := slices.Index(header, key); i >= 0 {
					return uintValue(fields[i])
				}
				return 0
			}
			return value("Ibytes"), value("Obytes"), value("Ipkts"), value("Opkts")
		}
	}
	return 0, 0, 0, 0
}

func uintValue(s string) uint64 {
	n, _ := strconv.ParseUint(s, 10, 64)
	return n
}

type configdLease struct {
	MAC             string          `json:"mac"`
	HardwareAddress string          `json:"hwaddr"`
	IP              string          `json:"ip"`
	Address         string          `json:"address"`
	Hostname        string          `json:"hostname"`
	ClientHostname  string          `json:"client_hostname"`
	Expiry          json.RawMessage `json:"expire"`
	State           json.RawMessage `json:"state"`
}

func parseLeases(data []byte) []client {
	var result struct {
		Records []configdLease `json:"records"`
	}
	if json.Unmarshal(data, &result) != nil {
		return nil
	}
	clients := make([]client, 0, len(result.Records))
	for _, row := range result.Records {
		switch strings.ToLower(strings.Trim(string(row.State), "\"")) {
		case "", "active", "0", "null":
		default:
			continue
		}
		expiry, _ := strconv.ParseInt(strings.Trim(string(row.Expiry), "\""), 10, 64)
		clients = append(clients, client{MAC: first(row.HardwareAddress, row.MAC),
			IP: first(row.Address, row.IP), Hostname: first(row.Hostname, row.ClientHostname),
			Expiry: expiry, Authorized: true})
	}
	return clients
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" && value != "*" {
			return value
		}
	}
	return ""
}

func clientsOnLAN(ctx context.Context, iface, ownMAC, ownIP string, subnet *net.IPNet, dhcp string) ([]client, []client) {
	hosts := make(map[string]client)
	leases := make([]client, 0)
	accept := func(row *client) bool {
		mac, err := net.ParseMAC(row.MAC)
		if err != nil || len(mac) != 6 || subnet == nil || !subnet.Contains(net.ParseIP(row.IP)) {
			return false
		}
		row.MAC = mac.String()
		return row.MAC != ownMAC && row.IP != ownIP
	}
	if runtime.GOOS == "freebsd" {
		for _, line := range strings.Split(string(command(ctx, "/usr/sbin/arp", "-an")), "\n") {
			f := strings.Fields(line)
			if len(f) >= 6 && f[2] == "at" && f[4] == "on" && f[5] == iface {
				row := client{MAC: f[3], IP: strings.Trim(f[1], "()"), Authorized: true}
				if accept(&row) {
					hosts[row.MAC] = row
				}
			}
		}
		var rows []client
		switch dhcp {
		case "kea":
			rows = parseLeases(command(ctx, "/usr/local/sbin/configctl", "kea", "list", "leases4"))
		case "dnsmasq":
			rows = parseLeases(command(ctx, "/usr/local/sbin/configctl", "dnsmasq", "list", "leases"))
		}
		for _, row := range rows {
			if !accept(&row) || (row.Expiry > 0 && row.Expiry <= time.Now().Unix()) {
				continue
			}
			leases = append(leases, row)
			current, exists := hosts[row.MAC]
			if exists {
				row.IP = current.IP
			}
			hosts[row.MAC] = row
		}
	} else if runtime.GOOS == "linux" {
		data, _ := os.ReadFile("/proc/net/arp")
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) == 6 && f[2] == "0x2" && f[5] == iface {
				row := client{MAC: f[3], IP: f[0], Authorized: true}
				if accept(&row) {
					hosts[row.MAC] = row
				}
			}
		}
	}
	result := make([]client, 0, len(hosts))
	for _, row := range hosts {
		result = append(result, row)
	}
	slices.SortFunc(result, func(a, b client) int { return strings.Compare(a.MAC, b.MAC) })
	return result, leases
}

func defaultGateway(ctx context.Context, iface string) string {
	if runtime.GOOS == "freebsd" {
		for _, line := range strings.Split(string(command(ctx, "/usr/bin/netstat", "-rn", "-f", "inet")), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 4 && fields[0] == "default" && net.ParseIP(fields[1]).To4() != nil && slices.Contains(fields[3:], iface) {
				return fields[1]
			}
		}
	}
	return ""
}

type monitorStatus struct {
	Address   string `json:"address"`
	Interface string `json:"interface"`
	Status    string `json:"status"`
	Monitor   string `json:"monitor"`
	Delay     string `json:"delay"`
	Loss      string `json:"loss"`
}

func wanStatus(ctx context.Context, iface, gateway string) (monitorStatus, bool) {
	if runtime.GOOS != "freebsd" {
		return monitorStatus{}, false
	}
	var monitors map[string]monitorStatus
	if json.Unmarshal(command(ctx, "/usr/local/sbin/configctl", "interface", "gateways", "status"), &monitors) != nil {
		return monitorStatus{}, false
	}
	var names []string
	for name := range monitors {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		m := monitors[name]
		if (m.Address == gateway && gateway != "") || m.Interface == iface {
			if m.Status == "down" || leadingNumber(m.Delay) >= 0 {
				return m, true
			}
		}
	}
	return monitorStatus{}, false
}

func leadingNumber(value string) float64 {
	value = strings.TrimSpace(value)
	end := strings.IndexFunc(value, func(r rune) bool { return !(r >= '0' && r <= '9' || r == '.') })
	if end >= 0 {
		value = value[:end]
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return -1
	}
	return number
}
