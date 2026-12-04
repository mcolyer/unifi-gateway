package inform

import (
	"bytes"
	"encoding/hex"
	"net"
	"testing"
)

func TestPacketRoundTrip(t *testing.T) {
	key, _ := hex.DecodeString(DiscoveryKey)
	mac, _ := net.ParseMAC("02:00:00:00:00:01")
	message := []byte(`{"_type":"noop"}`)
	for name, gcm := range map[string]bool{"CBC": false, "GCM": true} {
		t.Run(name, func(t *testing.T) {
			packet, err := Encode(mac, key, message, gcm)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Decode(key, packet)
			if err != nil || !bytes.Equal(got, message) {
				t.Fatalf("decoded %q, error %v", got, err)
			}
			if _, err := Decode(key, packet[:len(packet)-1]); err == nil {
				t.Fatal("accepted truncated packet")
			}
			if gcm {
				packet[len(packet)-1] ^= 1
				if _, err := Decode(key, packet); err == nil {
					t.Fatal("accepted modified GCM packet")
				}
			}
		})
	}
}
