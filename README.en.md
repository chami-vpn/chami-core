<h1 align="center"><img src="docs/assets/chami-core-banner.png" alt="ChaMi Core" width="100%"></h1>

<p align="center">
  <a href="https://github.com/chami-vpn/chami-core/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/chami-vpn/chami-core?style=flat-square&amp;label=release&amp;color=5651E8"></a>
  <a href="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush"><img alt="Build and tests" src="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml/badge.svg?branch=main&amp;event=push"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/chami-vpn/chami-core?style=flat-square&amp;label=go&amp;color=087F99"></a>
</p>

<p align="center">
  <a href="README.md">Русский</a> · <strong>English</strong> &nbsp; | &nbsp; <a href="#quick-start">Quick&nbsp;start</a> · <a href="#build-the-cli">Build&nbsp;the&nbsp;CLI</a> · <a href="CHANGELOG.md">Changelog</a> · <a href="SECURITY.md">Security</a>
</p>

**ChaMi Core** is a cross-platform fork of [Xray-core](https://github.com/XTLS/Xray-core). Embed it in a Go application or build the standalone CLI. The fork stays close to upstream and includes fixes for per-destination UDP routing, DNS and connection recovery.

## [Xray-core v26.12.22](https://github.com/chami-vpn/chami-core/releases/tag/v26.12.22) · 28 December 2026

This release adds Firefox and Safari HTTP/2 profiles for XHTTP and routing rules based on `userLevel`. It also fixes a premature mKCP timeout when data arrives during a timer tick.

[Fork source](https://github.com/chami-vpn/chami-core/tree/229a2fe291ee87a0791841ac8d76fbb5e473e53f) · [Compare with 1.2.4](https://github.com/chami-vpn/chami-core/compare/v1.2.4...v26.12.22) · [Release checks](https://github.com/chami-vpn/chami-core/actions/runs/52241124679)

## Quick start

**Building from source?** Use the `v26.12.22` tag in `chami-vpn/chami-core`. [Jump to the CLI build ↓](#build-the-cli)

**Embedding in Go?** Use the pseudo-version for commit [`229a2fe2`](https://github.com/chami-vpn/chami-core/commit/229a2fe291ee87a0791841ac8d76fbb5e473e53f). The module path has no `/v26` suffix, so Go rejects the `v26.12.22` tag in a `replace` directive. If your project already imports Xray-core, run these commands in the main module directory.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@v1.2.5-0.20261228050422-229a2fe291ee
go mod tidy
go list -m github.com/xtls/xray-core
```

Look for `=> github.com/chami-vpn/chami-core v1.2.5-0.20261228050422-229a2fe291ee` in the output. Keep the original `github.com/xtls/xray-core` import path.

<details>
<summary><strong>Upgrading from 1.2.4 · Go API and JSON profiles</strong></summary>

If you call `Router.PickRoute` directly, use `router.ContextFromSession` to create the context. Check the returned error before reading `route.OutboundTag` and `route.RuleTag`. Use `dns.New` with an empty server list for system DNS. The gRPC constructors `NewHunkConn` and `NewMultiHunkConn` now return a connection without a separate cleanup function. [Go API changes (RU)](CHANGELOG.md#go-api)

JSON profiles accept `tcp` and `raw` as well as `splithttp` and `xhttp` in the `network` field. XHTTP over HTTP/2 supports `h2Params`.

The core accepts flat Xray settings and [nested configurations](infra/conf/nested_outbound_test.go) for a single server.

| Protocol | Field | Supported layout |
| --- | --- | --- |
| VLESS, VMess | `settings.vnext` | One server with one user |
| HTTP, SOCKS | `settings.servers` | One server. If non-empty, the `users` array must have one entry |
| Trojan, Shadowsocks | `settings.servers` | One server |

Use separate outbounds for multiple servers. Standard Xray validation applies after conversion.

</details>

## What the fork changes

| Area | Behavior |
| --- | --- |
| [UDP over TUN](proxy/tun/udp_fullcone.go) and [Freedom](proxy/freedom/tun_mapping.go) | Each destination gets its own routing decision, even on a shared socket. Direct flows matching one rule can share an external port. |
| [DNS](app/dns/negative_cache_test.go) | A successful A or AAAA result remains available when the other lookup fails. The resolver limits query time and respects negative response lifetimes. |
| [VLESS](proxy/vless/outbound), [Vision](proxy/proxy.go) and [REALITY](transport/internet/reality) | Cancellation interrupts retry delays. A failed TLS or REALITY handshake closes the socket. |
| [XHTTP](transport/internet/splithttp) | XMUX rotation accounts for active `packet-up` requests. Cancelling one caller during ALPN negotiation leaves other callers running. |
| [Hysteria2](transport/internet/hysteria) and [mKCP](transport/internet/kcp) | New Hysteria2 connections can use a fresh session when outgoing packets go unanswered. mKCP synchronizes reads, deadlines and buffer cleanup. |
| [gRPC](transport/internet/grpc) and [TLS](transport/internet/tls/config.go) | gRPC clients dial on the first RPC and serialize sends with stream closure. TLS certificate reloads are synchronized with reads. |
| [Core](core/runtime/instance.go), [logging](app/log/log.go) and [timers](common/signal/timer.go) | Closing a temporary instance restores the previous dialer and log handler. Replacing a timeout invalidates the previous check. |

## Build the CLI

Release `v26.12.22` requires Git and [Go 1.27.5](go.mod). Check out the release and verify its dependencies.

```sh
git clone --branch v26.12.22 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
git rev-parse --short=8 HEAD
go mod download
go mod verify
```

The fork and XTLS use the same tag name. Check that `git rev-parse` printed `229a2fe2`. This release builds on upstream commit [`567dbc26`](https://github.com/XTLS/Xray-core/commit/567dbc26c253677025992068fdbb42521bb3b0c9).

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

The first line of output starts with `Xray 26.12.22`.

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

[Release checks](https://github.com/chami-vpn/chami-core/actions/runs/52241124679) cover eight CLI builds and a separate race test job. The [CI workflow](.github/workflows/core-ci.yml) lists the packages covered by `go vet` and `go test -race`.

| Platform | CLI builds | Additional checks |
| --- | --- | --- |
| Linux | x86-64, ARM64 | Race tests including HTTP, gRPC, VLESS Vision and Shadowsocks UDP |
| macOS | x86-64, ARM64 | `go vet` for ARM64 and local race tests on ARM64 |
| Windows | x86-64, ARM64 | `go vet` for x86-64 |
| FreeBSD | x86-64 | `go vet` for x86-64 |
| Android | ARM64 | `go vet` for ARM64 and connection tests on a physical phone, a phone emulator and a TV emulator |

The core handles traffic the OS sends to it. A `direct` rule intentionally bypasses the proxy. On Android, some requests can still go directly to the network after the OS reports a VPN connection and before traffic enters the tunnel. TCP and UDP requests in flight during a server switch may need a retry.

[CI runs](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) · [Local tests (RU)](CONTRIBUTING.md#проверка) · [Release notes](https://github.com/chami-vpn/chami-core/releases/tag/v26.12.22)

## Contributing

[Report a bug or request a feature](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Contribution guide](CONTRIBUTING.md) · [Code of conduct](CODE_OF_CONDUCT.md)

If you suspect a leak or a routing bypass, [report it privately](https://github.com/chami-vpn/chami-core/security/advisories/new). Remove keys, server addresses and subscription URLs from examples.

## Credits and license

<a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MPL_2.0-46516A?style=flat-square"></a>

ChaMi Core builds on the work of [Project X](https://github.com/XTLS) and the [Xray-core](https://github.com/XTLS/Xray-core) contributors, with roots in [V2Ray](https://github.com/v2fly/v2ray-core).

The source code is available under the [Mozilla Public License 2.0](LICENSE). [Connect-IP](transport/internet/masque/connectip/LICENSE) and other third-party components retain their own licenses.
