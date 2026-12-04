# Upstream port tracker

The Go daemon incorporates selected behaviors from the Python repository
network. The revisions below are review checkpoints. They identify the
source trees reviewed for v0.3.0.

| Source | Branch | Last reviewed |
| --- | --- | --- |
| [amd989/unifi-gateway](https://github.com/amd989/unifi-gateway) | `master` | [95170d605836](https://github.com/amd989/unifi-gateway/commit/95170d60583605cefa75bf167d78986ec77c5d04) |
| [rtm516/os-unifi-gateway](https://github.com/rtm516/os-unifi-gateway) | `master` | [e308ac235220](https://github.com/rtm516/os-unifi-gateway/commit/e308ac23522097d6a1b1269c263bcab989badb77) |
| [laurensprimusz/unifi-gateway-upstream](https://github.com/laurensprimusz/unifi-gateway-upstream) | `opnsense-api-collector` | [0b6b6231638d](https://github.com/laurensprimusz/unifi-gateway-upstream/commit/0b6b6231638d2813d52d9d6898f8e0e93b981628) |

## Ported in v0.3.0

| Upstream change | Go coverage |
| --- | --- |
| [22a0fc7](https://github.com/amd989/unifi-gateway/commit/22a0fc7) | SIGTERM cancellation and atomic adoption state writes |
| [95170d6](https://github.com/amd989/unifi-gateway/commit/95170d6) | UniFi OS gateway reporting, adapted to the UXG Pro model |
| [80f413e](https://github.com/rtm516/os-unifi-gateway/commit/80f413e), [727a07a](https://github.com/rtm516/os-unifi-gateway/commit/727a07a) | On-router collection, UXG Pro port assignments, routes, and reporting fields |
| [9b8994a](https://github.com/rtm516/os-unifi-gateway/commit/9b8994a), [ec4e577](https://github.com/rtm516/os-unifi-gateway/commit/ec4e577) | Local DHCP lease expiry and hostnames, and LAN ARP clients in the port MAC table |
| [556367c](https://github.com/rtm516/os-unifi-gateway/commit/556367c) | WAN monitor latency, loss, uptime, and downtime |
| [9f5027b](https://github.com/rtm516/os-unifi-gateway/commit/9f5027b) | Discovery restarts after repeated rejection by the controller |
| [e308ac2](https://github.com/rtm516/os-unifi-gateway/commit/e308ac2) | Optional per-client traffic deltas from local PF state counters |
| [0b6b623](https://github.com/laurensprimusz/unifi-gateway-upstream/commit/0b6b623) | Global IPv6 reporting using local interface addresses |

Open items include remote OPNsense REST collection
([ebefa56](https://github.com/laurensprimusz/unifi-gateway-upstream/commit/ebefa56)),
native OPNsense plugin packaging, controller-driven ping and speed tests,
and the fork's fuller hostname and PPPoE handling.

## Follow-up changes

| Upstream change | Go coverage |
| --- | --- |
| [138622e](https://github.com/rtm516/os-unifi-gateway/commit/138622e) | Latest stable UXG Pro firmware lookup with a manual override |
| [0b6b623](https://github.com/laurensprimusz/unifi-gateway-upstream/commit/0b6b623) | LAN network metadata includes the active DHCP lease count used for lease refreshes |

## Review new changes

Fetch the branch to inspect, then compare it to the recorded checkpoint:

```sh
git fetch --no-tags https://github.com/rtm516/os-unifi-gateway.git master
git log --reverse --oneline e308ac23522097d6a1b1269c263bcab989badb77..FETCH_HEAD
git diff --stat e308ac23522097d6a1b1269c263bcab989badb77...FETCH_HEAD
```

Repeat with the URL, branch, and checkpoint for each source. Review relevant
commits with `git show <sha>`, translate the behavior to Go, and add regression
coverage. Record the upstream commit and its Go coverage here, then advance the
review checkpoint once the new commits have been triaged.
