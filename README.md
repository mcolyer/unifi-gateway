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

#### Configuration reference

| Field | Type | Default | Supported values |
| --- | --- | --- | --- |
| `controller` | String | Required | UniFi Network inform URL using `http://` or `https://`. A URL with no path or with just `/` uses `/inform`. Leave credentials and URL fragments out of the URL. |
| `lan_interface` | String | Required | Name of an existing local LAN interface, such as `igc1` or `bridge0`. It must have an IPv4 address and a six-byte MAC address. |
| `wan_interface` | String | Required | Name of an existing local WAN interface, such as `igc0` or `pppoe0`. Use a different interface from the LAN. |
| `state_file` | String | Required | Path to the file where the daemon saves adoption state. Relative paths resolve from the configuration file's directory. Create the parent directory with write access for the daemon account and run one daemon per state file. |
| `hostname` | String | Local system hostname | Hostname to report to UniFi Network. Omit it or use `""` to use the default. |
| `firmware` | String | `"latest"` | Omit the field, use `""`, or use `"latest"` to look up the latest stable UXG Pro firmware at startup and daily. Set a specific version to report it without a lookup. |
| `dhcp` | String | `""` | Use `"kea"` or `"dnsmasq"` for read-only IPv4 lease reporting through OPNsense configd. Omit the field or use `""` for ARP-only client discovery. Linux uses ARP. |
| `firewall_traffic` | Boolean | `false` | Set to `true` on OPNsense to report per-client byte and packet counts from PF connection states. The daemon account must be able to run `/sbin/pfctl -vvs state`. |

With `firewall_traffic` enabled, the daemon uses its first PF state sample
as a baseline. Subsequent samples report increases in bytes and packets
sent and received by discovered IPv4 LAN clients. The command reads the
state table without changing firewall rules. Linux ignores this option.

Firmware lookup requires HTTPS access to `fw-update.ubnt.com`. If it fails,
the daemon keeps its last successful value for that process, or reports
`5.1.26.33914` if no lookup has succeeded. This setting only changes the
reported version.

Both dynamic leases and active leases assigned to reserved addresses are
reported when the configured DHCP backend returns them and they belong to
the configured LAN's IPv4 subnet. For dnsmasq, compare the leases listed by
`/usr/local/sbin/configctl dnsmasq list leases` on the router with the LAN
configured in the daemon.

Use `-config /path/to/config.json` to load a different configuration file.
Unknown JSON fields cause a startup error.

Before starting the daemon, create the parent directory of `state_file`.
For the example configuration and a daemon running as root, run:

```sh
install -d -m 0700 /var/db/unifi-gateway
```

If you use a different state path or service account, create the corresponding
directory and give that account write access. A missing directory causes
`persist adoption state: ... no such file or directory` even after the
controller sends an adoption key. If you see this error, stop the daemon,
create the directory, and start it again. Click **Adopt** again if UniFi still
offers it. The log message `updated device adoption state` confirms the key
was saved.

Run the installed binary in the foreground with
`/usr/local/sbin/unifi-gateway -config /usr/local/etc/unifi-gateway.json`,
then adopt the gateway in UniFi Network. The daemon keeps polling during
adoption. On restart it reuses the saved key. To adopt against a different
controller, use a separate state file. The Go binary is suitable for
supervision by a local service manager and exits on SIGTERM.

### Run as a service on OPNsense

After confirming adoption in the foreground, stop that process with
**Ctrl+C**. Run the following as root to install a local FreeBSD service.
The script uses the installed binary and default configuration path above.

```sh
install -d -m 0755 /usr/local/etc/rc.d
cat > /usr/local/etc/rc.d/unifi_gateway <<'EOF'
#!/bin/sh

# PROVIDE: unifi_gateway
# REQUIRE: LOGIN
# KEYWORD: shutdown

. /etc/rc.subr

name="unifi_gateway"
rcvar="unifi_gateway_enable"
load_rc_config "$name"
: "${unifi_gateway_enable:=NO}"

command="/usr/sbin/daemon"
procname="/usr/local/sbin/unifi-gateway"
pidfile="/var/run/unifi_gateway.pid"
required_files="/usr/local/etc/unifi-gateway.json"
command_args="-p ${pidfile} -S -T ${name} ${procname} -config ${required_files}"

run_rc_command "$1"
EOF
chmod 0555 /usr/local/etc/rc.d/unifi_gateway
sysrc unifi_gateway_enable=YES
service unifi_gateway start
service unifi_gateway status
```

The service starts at boot and sends its output to syslog with the
`unifi_gateway` tag. Use `service unifi_gateway restart` after changing the
configuration or replacing the binary. Use `service unifi_gateway stop` to
stop it and `sysrc unifi_gateway_enable=NO` to disable startup at boot.

### Upgrade from the Python version

Stop the old service before starting the Go daemon. Keep a copy of the old
INI config for rollback, then create the JSON config above and adopt the Go
daemon in UniFi Network. If the controller already has a gateway entry from
the old service, remove that entry before re-adopting. The Go daemon writes
its own adoption state. Use your local service manager to supervise the new
binary after confirming it works in the foreground.

See [port.md](port.md) for upstream commits and coverage.
Go development checks are `go vet ./...` and `go test -race ./...`.
