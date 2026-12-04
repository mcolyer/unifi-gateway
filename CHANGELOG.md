# Changelog

## v0.3.0

- Replace the Python emulator with a Go daemon for OPNsense, with Linux support
  for basic interface and ARP reporting.
- Report as a UniFi Gateway Pro. Persist adoption state across restarts and
  resume discovery after repeated controller rejection.
- Report OPNsense LAN clients, Kea or dnsmasq leases, WAN monitor status, global
  IPv6 addresses, and optional per-client firewall traffic counters.
- Publish static FreeBSD and Linux amd64 binaries with SHA-256 checksums.
- Replace the legacy package and container workflows with binary installation.
  Upgrades require a new JSON configuration and re-adoption in UniFi Network.
