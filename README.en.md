<h1 align="center"><img src="docs/assets/chami-core-banner.png" alt="ChaMi Core" width="100%"></h1>

<p align="center">
  <a href="https://github.com/chami-vpn/chami-core/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/chami-vpn/chami-core?style=flat-square&amp;label=release&amp;color=5651E8"></a>
  <a href="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush"><img alt="Build and tests" src="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml/badge.svg?branch=main&amp;event=push"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/chami-vpn/chami-core?style=flat-square&amp;label=go&amp;color=087F99"></a>
</p>

<p align="center">
  <a href="README.md">Русский</a> · <strong>English</strong> &nbsp; | &nbsp; <a href="#quick-start">Quick&nbsp;start</a> · <a href="#build-the-cli">Build&nbsp;the&nbsp;CLI</a> · <a href="CHANGELOG.md">Changelog</a> · <a href="SECURITY.md">Security</a>
</p>

**ChaMi Core** is a cross-platform Go networking engine forked from [Xray-core](https://github.com/XTLS/Xray-core). Embed it in an application or build the standalone CLI. The fork focuses on per-destination UDP routing, DNS caching and connection recovery.

[**Release 1.2.0**](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.0) includes source code based on [Xray-core `v26.12.22`](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) ([`cb0b20ee`](https://github.com/XTLS/Xray-core/commit/cb0b20ee847683e88463e6ff257df8eb8f90f452)). [Compare with 1.1.1 →](https://github.com/chami-vpn/chami-core/compare/v1.1.1...v1.2.0)

**1.2.0** rebases on Xray-core 26.12.22 with the internal `common/http2` stack (Chromium imitation, `h2Params`, ALPN negotiation), TURN finalmask, cross-write TLS record tracking in XTLS Vision, and a deterministic dial-error fix in XHTTP `OpenStream`. If you maintain a Go integration, review the [API changes](CHANGELOG.md) before upgrading.

## Quick start

If your Go project already imports Xray-core, run these commands in the main module directory.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@v1.2.0
go mod tidy
go list -m github.com/xtls/xray-core
```

Look for `=> github.com/chami-vpn/chami-core v1.2.0` in the output. Keep the original `github.com/xtls/xray-core` import path.

<details>
<summary><strong>Upgrading from 1.1.1 · Go API and JSON profiles</strong></summary>

JSON profiles stay fully compatible with 1.1.1: `tcp`/`raw` and `splithttp`/`xhttp` continue to work, and XHTTP/2 now supports `h2Params`. In Go APIs, XHTTP/2, DoH and REALITY moved to the internal `common/http2` package, and `reality.UConn.SuppressCloseNotify` was removed because `CloseNotify` suppression is now always active. See the [integration notes](CHANGELOG.md).

The core accepts flat Xray settings and [nested configurations](infra/conf/nested_outbound_test.go) for a single server.

| Protocol | Field | Supported layout |
| --- | --- | --- |
| VLESS, VMess | `settings.vnext` | One server with one user |
| HTTP, SOCKS | `settings.servers` | One server. If present, the `users` array must have one entry |
| Trojan, Shadowsocks | `settings.servers` | One server |

Use separate outbounds for multiple servers. Standard Xray validation applies after conversion.

</details>

## What the fork changes

| Area | Behavior |
| --- | --- |
| [UDP over TUN](proxy/tun/udp_fullcone.go) | The core selects a route for each destination. A socket can send to both direct and proxied destinations without carrying the first route over to the next destination. |
| [DNS](app/dns/negative_cache_test.go) | An empty reply without SOA allows a new lookup. For a combined A and AAAA query, the core can return a valid address immediately while refreshing an expired negative result for the other family. |
| [VLESS](proxy/vless/outbound) and [REALITY](transport/internet/reality) | Cancellation interrupts retry delays. Failed handshakes release their sockets. |
| [XHTTP](transport/internet/splithttp) | Adapted to `common/http2` while preserving `ConnectionState()` for ALPN negotiation. In `packet-up` mode, checks server responses and bounds concurrent uploads; shutdown cancels pending work and preserves dial errors in `OpenStream`. |
| [Hysteria2](transport/internet/hysteria) | When a QUIC session stops responding, new connections can use a replacement session while active streams finish. |
| [gRPC](transport/internet/grpc) | Closing a tunnel cancels its stream. Closing the outbound releases its connection pool. |
| [Timeouts](common/signal/timer.go) | A superseded timer can no longer interrupt an active connection after a timeout change. |

## Build the CLI

Release 1.2.0 requires Git and [Go 1.27.5](go.mod). Check out the release and verify its dependencies.

```sh
git clone --branch v1.2.0 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
go mod download
go mod verify
```

**Linux and macOS**

```sh
CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -ldflags='-buildid=' -o ./chami-core ./main
./chami-core version
```

**Windows · PowerShell**

```powershell
$env:CGO_ENABLED = "0"
go build -mod=readonly -trimpath -buildvcs=false -ldflags="-buildid=" -o .\chami-core.exe ./main
.\chami-core.exe version
```

The `version` command prints the upstream Xray version. In a clean release checkout, run `git describe --tags --exact-match` to identify the ChaMi Core tag.

<details>
<summary><strong>Validate a configuration without starting a server</strong></summary>

On Linux and macOS, pass this minimal configuration through standard input.

```sh
printf '%s\n' '{"outbounds":[{"protocol":"freedom","settings":{"firewall":[{"action":"block"}]}}]}' |
  ./chami-core run -test -format json -c stdin:
```

Expect `Configuration OK.`. To check your own file, run `./chami-core run -test -c config.json`. Check server reachability separately.

</details>

## Platforms and tests

| Platform | Coverage for 1.2.0 |
| --- | --- |
| Linux and macOS | x86-64 and ARM64 builds. Package and end-to-end tests with the Go race detector (including `common/http2`, `splithttp`, Vision and Shadowsocks UDP) |
| Windows | Cross-compilation for x86-64 and ARM64 |
| Android | Cross-compilation for `android/arm64` (`-checklinkname=0`), `libv2ray` race tests and validation of 57 real client configs via `run -test` |

The core handles traffic the OS sends to it. A `direct` rule intentionally bypasses the proxy. On Android, some requests can still go directly to the network after the OS reports a VPN connection and before traffic enters the tunnel. TCP and UDP requests in flight during a server switch may need a retry.

[CI runs](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) · [Local tests](CONTRIBUTING.md#проверка) · [Release notes](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.0)

## Contributing

[Report a bug or request a feature](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Contribution guide](CONTRIBUTING.md) · [Code of conduct](CODE_OF_CONDUCT.md)

If you suspect a leak or a routing bypass, [report it privately](https://github.com/chami-vpn/chami-core/security/advisories/new). Remove keys, server addresses and subscription URLs from examples.

## Credits and license

<a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MPL_2.0-46516A?style=flat-square"></a>

ChaMi Core builds on the work of [Project X](https://github.com/XTLS) and the [Xray-core](https://github.com/XTLS/Xray-core) contributors, with roots in [V2Ray](https://github.com/v2fly/v2ray-core).

The source code is available under the [Mozilla Public License 2.0](LICENSE). [Connect-IP](transport/internet/masque/connectip/LICENSE) and other third-party components retain their own licenses.
