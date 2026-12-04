package gateway

import (
	"context"
	"net"
	"runtime"
	"strings"
)

type traffic struct {
	TXBytes   uint64 `json:"tx_bytes"`
	RXBytes   uint64 `json:"rx_bytes"`
	TXPackets uint64 `json:"tx_packets"`
	RXPackets uint64 `json:"rx_packets"`
}

type firewallState struct {
	address string
	traffic
}

func stateAddress(value string) string {
	if strings.Count(value, ":") > 1 {
		address, _, _ := strings.Cut(value, "[")
		return address
	}
	address, _, _ := strings.Cut(value, ":")
	return address
}

// parseStates reads the directional counters of FreeBSD pfctl -vvs state.
func parseStates(data []byte, subnet *net.IPNet) map[string]firewallState {
	states := make(map[string]firewallState)
	var current firewallState
	var outbound bool
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if line == strings.TrimLeft(line, " \t") {
			current = firewallState{}
			if len(fields) < 6 {
				continue
			}
			switch fields[len(fields)-3] {
			case "->", "<-":
				// The right endpoint is the client source for incoming
				// states and the client destination for outgoing states.
				outbound = fields[len(fields)-3] == "->"
				ip := stateAddress(fields[len(fields)-2])
				if subnet.Contains(net.ParseIP(ip)) {
					current.address = ip
				}
			}
		} else if current.address != "" && fields[0] == "age" {
			for _, part := range strings.Split(line, ",") {
				pair := strings.Fields(part)
				if len(pair) != 2 {
					continue
				}
				left, right, ok := strings.Cut(pair[0], ":")
				if !ok {
					continue
				}
				sent, received := uintValue(left), uintValue(right)
				if outbound {
					sent, received = received, sent
				}
				if pair[1] == "bytes" {
					current.TXBytes, current.RXBytes = sent, received
				}
				if pair[1] == "pkts" {
					current.TXPackets, current.RXPackets = sent, received
				}
			}
		} else if current.address != "" && len(fields) >= 4 && fields[0] == "id:" {
			states[fields[1]+"/"+fields[3]] = current
			current = firewallState{}
		}
	}
	return states
}

func increase(now, before uint64) uint64 {
	return now - min(now, before)
}

func (g *Gateway) updateTraffic(ctx context.Context, subnet *net.IPNet, hosts []client) {
	if runtime.GOOS != "freebsd" || !g.config.FirewallTraffic {
		return
	}
	data := command(ctx, "/sbin/pfctl", "-vvs", "state")
	if data == nil {
		return
	}
	current := parseStates(data, subnet)
	if g.firewallTraffic == nil {
		g.firewallTraffic = make(map[string]traffic)
	}
	active := make(map[string]bool, len(hosts))
	for _, host := range hosts {
		active[host.IP] = true
	}
	for ip := range g.firewallTraffic {
		if !active[ip] {
			delete(g.firewallTraffic, ip)
		}
	}
	if g.firewallStates != nil {
		for id, now := range current {
			if !active[now.address] {
				continue
			}
			before := g.firewallStates[id]
			total := g.firewallTraffic[now.address]
			total.TXBytes += increase(now.TXBytes, before.TXBytes)
			total.RXBytes += increase(now.RXBytes, before.RXBytes)
			total.TXPackets += increase(now.TXPackets, before.TXPackets)
			total.RXPackets += increase(now.RXPackets, before.RXPackets)
			g.firewallTraffic[now.address] = total
		}
	}
	g.firewallStates = current
	for i := range hosts {
		counters := g.firewallTraffic[hosts[i].IP]
		hosts[i].traffic = &counters
	}
}
