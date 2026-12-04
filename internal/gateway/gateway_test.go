package gateway

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mcolyer/unifi-gateway/internal/inform"
)

func TestAdoptInformAndReannounce(t *testing.T) {
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	var loopback *net.Interface
	for _, iface := range ifaces {
		ip, _, _ := ipv4(&iface)
		if ip == "127.0.0.1" {
			loopback = &iface
			break
		}
	}
	if loopback == nil {
		t.Fatal("no IPv4 loopback interface")
	}
	const adoptedKey = "00112233445566778899aabbccddeeff"
	step := 0
	loopback.HardwareAddr, _ = net.ParseMAC("02:00:00:00:00:01")
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		step++
		isAdopted := step >= 3 && step <= 6
		if r.Method != http.MethodPost || r.URL.Path != "/inform" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		wire, _ := io.ReadAll(r.Body)
		keyText := inform.DiscoveryKey
		if isAdopted {
			keyText = adoptedKey
		}
		key, _ := hex.DecodeString(keyText)
		body, err := inform.Decode(key, wire)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var payload struct {
			Default       bool              `json:"default"`
			Adopted       bool              `json:"adopted"`
			State         int               `json:"state"`
			DefaultKey    bool              `json:"_default_key"`
			AuthKey       string            `json:"x_authkey"`
			ConfigVersion string            `json:"cfgversion"`
			InformIP      string            `json:"inform_ip"`
			Ports         []port            `json:"port_table"`
			Interfaces    []interfaceReport `json:"if_table"`
			Networks      []struct {
				LeaseCount *int   `json:"active_dhcp_lease_count"`
				Address    string `json:"address"`
			} `json:"network_table"`
		}
		if err := json.Unmarshal(body, &payload); err != nil || payload.Default == isAdopted || payload.Adopted != isAdopted {
			t.Errorf("invalid inform payload, error %v", err)
		}
		if len(payload.Ports) != 2 || payload.Ports[1].Clients == nil || payload.InformIP != "127.0.0.1" {
			t.Error("inform missing the LAN port client table or controller IP")
		}
		if len(payload.Interfaces) != 2 {
			t.Errorf("got %d interface reports, want 2", len(payload.Interfaces))
		}
		for _, iface := range payload.Interfaces {
			if iface.IP != "127.0.0.1" || iface.Netmask != "255.0.0.0" {
				t.Errorf("interface %s: unexpected IP %q or netmask %q", iface.Name, iface.IP, iface.Netmask)
			}
		}
		for _, network := range payload.Networks {
			if network.Address != "127.0.0.1/8" {
				t.Errorf("unexpected network address %q", network.Address)
			}
		}
		if len(payload.Networks) != 2 || payload.Networks[1].LeaseCount == nil || *payload.Networks[1].LeaseCount != 0 {
			t.Error("LAN network is missing the active DHCP lease count")
		}
		if isAdopted {
			if payload.State != 2 || payload.DefaultKey || payload.AuthKey != "" {
				t.Error("adopted inform has invalid state or factory-default fields")
			}
		} else if payload.State != 1 || !payload.DefaultKey ||
			payload.AuthKey != inform.DiscoveryKey || payload.ConfigVersion != "?" {
			t.Error("discovery inform is missing factory-default UXG fields")
		}
		switch step {
		case 1, 7:
			w.WriteHeader(http.StatusNotFound)
			return
		case 4, 5, 6:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		reply := []byte(`{"_type":"noop","interval":20}`)
		if step == 2 {
			reply = []byte(`{"_type":"setparam","mgmt_cfg":"authkey=` + adoptedKey + `\nuse_aes_gcm=true"}`)
		}
		packet, err := inform.Encode(loopback.HardwareAddr, key, reply, isAdopted)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(packet)
	}))
	defer controller.Close()
	g := &Gateway{
		config: Config{Controller: controller.URL + "/inform", StateFile: filepath.Join(t.TempDir(), "state.json")},
		lan:    loopback, wan: loopback, started: time.Now(), http: controller.Client(),
	}
	for i := 1; i <= 7; i++ {
		delay, err := g.exchange(context.Background())
		if wantError := i == 4 || i == 5; (err != nil) != wantError {
			t.Fatalf("exchange %d: %v", i, err)
		}
		if i == 3 && delay != 20*time.Second {
			t.Fatalf("interval = %v", delay)
		}
	}
	data, err := os.ReadFile(g.config.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	var saved state
	if err := json.Unmarshal(data, &saved); err != nil || saved != (state{}) || g.state != saved {
		t.Fatalf("state after rejection = %#v, error %v", saved, err)
	}
}

func TestParseConfigdLeases(t *testing.T) {
	input := []byte(`{"records":[
		{"hwaddr":"02:00:00:00:00:01","address":"192.0.2.10","hostname":"nas","expire":"1890000000","state":0},
		{"mac":"02:00:00:00:00:02","ip":"192.0.2.11","expire":1890000001,"state":"active"},
		{"mac":"02:00:00:00:00:03","state":"expired"}]}`)
	rows := parseLeases(input)
	if len(rows) != 2 || rows[0].Hostname != "nas" || rows[0].Expiry != 1890000000 || rows[1].Expiry != 1890000001 {
		t.Fatalf("unexpected leases: %#v", rows)
	}
}

func TestParseFirewallStates(t *testing.T) {
	_, subnet, _ := net.ParseCIDR("192.0.2.0/24")
	data := []byte(`all tcp 198.51.100.1:443 <- 192.0.2.2:50000 ESTABLISHED:ESTABLISHED
   age 00:01:02, expires in 23:59:58, 10:12 pkts, 1000:20000 bytes, rule 87
   id: 10 creatorid: abc
all tcp 203.0.113.3:61000 (192.0.2.2:50000) -> 198.51.100.1:443 ESTABLISHED:ESTABLISHED
   age 00:01:02, expires in 23:59:58, 10:12 pkts, 1000:20000 bytes, rule 12
   id: 11 creatorid: abc
all tcp 198.51.100.1:443 -> 192.0.2.3:50001 ESTABLISHED:ESTABLISHED
   age 00:00:01, expires in 23:59:58, 3:4 pkts, 200:500 bytes, rule 12
   id: 12 creatorid: abc
`)
	states := parseStates(data, subnet)
	if len(states) != 2 || states["10/abc"].TXBytes != 1000 || states["12/abc"].TXBytes != 500 {
		t.Fatalf("unexpected firewall states: %#v", states)
	}
}
