# Changelog

## v0.3.2

- Include LAN and WAN IP addresses and netmasks in gateway interface reports,
  and CIDR addresses in network reports.
- Simplify binary installation and provide a downloadable OPNsense service script.
- Enable Go build caching and cancel superseded pull-request runs.
- Publish GitHub release notes for the tagged version only.

## v0.3.1

- Fix OPNsense adoption by sending the full factory-default UXG inform.
- Report the latest stable UXG Pro firmware when available and include the
  active DHCP lease count so UniFi can refresh its lease list.
- Document configuration values, adoption state setup, and running the daemon
  as an OPNsense service.
- Add Go build, formatting, module, vet, race, and coverage checks to CI.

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
