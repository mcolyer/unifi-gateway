# UniFi Gateway Emulator

## Go daemon for OPNsense

The Go daemon runs directly on the router, reports as a UniFi Gateway Pro
(UXG Pro), and keeps its adoption key in a separate state file. It reads LAN
clients, DHCP leases, interface counters and available WAN monitor status.
Optional per-client traffic reporting reads local firewall state counters.
Router configuration stays under OPNsense control.

### Install on OPNsense or Linux

Download the binary and `unifi-gateway-go-SHA256SUMS` from the
[GitHub releases](https://github.com/mcolyer/unifi-gateway/releases). Choose
`unifi-gateway-go-freebsd-amd64` on OPNsense or
`unifi-gateway-go-linux-amd64` on Linux. Run the following from the download
directory. Installing to `/usr/local/sbin` requires administrator privileges:

```sh
binary=unifi-gateway-go-freebsd-amd64
expected=$(awk -v name="$binary" '$2 == name { print $1 }' unifi-gateway-go-SHA256SUMS)
if command -v sha256 >/dev/null 2>&1; then
  actual=$(sha256 -q "$binary")
else
  actual=$(sha256sum "$binary" | awk '{ print $1 }')
fi
test -n "$expected" && test "$actual" = "$expected" &&
  install -m 0755 "$binary" /usr/local/sbin/unifi-gateway
```

On Linux, substitute the Linux binary filename. Linux supports interface and
ARP reporting. OPNsense-specific lease, WAN monitor, and firewall-state
collection requires OPNsense.

To build from source with Go 1.26 or newer, run
`go build -o unifi-gateway ./cmd/unifi-gateway`.

### Configure and adopt

Create a JSON configuration at `/usr/local/etc/unifi-gateway.json`:

```json
{
  "controller": "http://unifi.example.net:8080/inform",
  "lan_interface": "igc1",
  "wan_interface": "igc0",
  "state_file": "/var/db/unifi-gateway/adoption.json",
  "dhcp": "kea",
  "firewall_traffic": false
}
```

Use the router's actual interface names and create the state directory with
write access for the daemon account. Set `dhcp` to `kea` or `dnsmasq` to
read leases via OPNsense configd, or omit it to use ARP alone.
`firewall_traffic` requires read access to `pfctl -vvs state`. Run one daemon
per state file. Use a controller on a network you administer and a trusted
HTTPS endpoint where your setup supports it.

Run the installed binary in the foreground with
`/usr/local/sbin/unifi-gateway -config /usr/local/etc/unifi-gateway.json`,
then adopt the gateway in UniFi Network. The daemon keeps polling during
adoption. On restart it reuses the saved key. To adopt against a different
controller, use a separate state file. The Go binary is suitable for
supervision by a local service manager and exits on SIGTERM.

### Upgrade from the Python version

Stop the old service before starting the Go daemon. Keep a copy of the old
INI config for rollback, then create the JSON config above and adopt the Go
daemon in UniFi Network. If the controller already has a gateway entry from
the old service, remove that entry before re-adopting. The Go daemon writes
its own adoption state. Use your local service manager to supervise the new
binary after confirming it works in the foreground.

See [port.md](port.md) for upstream commits and coverage.
Go development checks are `go vet ./...` and `go test -race ./...`.
