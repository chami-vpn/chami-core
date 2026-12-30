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

**The development branch** builds on stable [Xray-core v26.12.22](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) (`cb0b20ee`). With each new stable release, we [retest our patches](CONTRIBUTING.md#обновление-базы-xray) and keep those required by clients or by reproducible core tests.

The release notes below describe the published version. This branch uses the routing interfaces and HTTP/2 settings from the official release. Later Xray additions such as the `userLevel` routing condition and separate Firefox and Safari HTTP/2 profiles are outside this baseline.

## [ChaMi Core v26.12.28](https://github.com/chami-vpn/chami-core/releases/tag/v26.12.28) · 28 December 2026

- **VLESS Vision** releases pending UDP reads on cancellation or close, including after a UDP/443 rejection.
- **Transparent proxying** retains the TLS server name and respects the original destination when traffic is redirected.
- **Hysteria2 servers** close QUIC connections when an account is removed. **XDrive** cleans up empty directories when deleting S3 sessions.

[Compare with v26.12.22](https://github.com/chami-vpn/chami-core/compare/v26.12.22...v26.12.28) · [Source code](https://github.com/chami-vpn/chami-core/tree/2e29d58f77ae1af03e0ec79947baaadd9ee14073) · [Release history (RU)](CHANGELOG.md) · [Release checks](https://github.com/chami-vpn/chami-core/actions/runs/52252466987)

## Quick start

**Building from source?** Use the `v26.12.28` tag in `chami-vpn/chami-core`. [Jump to the CLI build ↓](#build-the-cli)

**Embedding in Go?** Pin the release commit. If your project already imports Xray-core, run these commands in the main module directory.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@2e29d58f77ae
go mod tidy
go list -m github.com/xtls/xray-core
```

Go writes a pseudo-version to `go.mod`. Check that the replacement in the `go list` output points to `github.com/chami-vpn/chami-core` and ends in `-2e29d58f77ae`. Keep the original `github.com/xtls/xray-core` import path.

<details>
<summary><strong>Go API and JSON profiles</strong></summary>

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

Release `v26.12.28` requires Git and [Go 1.27.5](go.mod). Check out the release and verify its dependencies.

```sh
git clone --branch v26.12.28 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
git rev-parse --short=8 HEAD
go mod download
go mod verify
```

Check that `git rev-parse` printed `2e29d58f`. This release includes upstream Xray-core changes through [`cfae0322`](https://github.com/XTLS/Xray-core/commit/cfae0322b45a1b31e774499cd3acfdd1a45d5978).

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

The `version` command reports the upstream version, `Xray 26.12.22`. Identify this ChaMi Core release by its tag `v26.12.28` and commit `2e29d58f`.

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

[Release checks](https://github.com/chami-vpn/chami-core/actions/runs/52252466987) cover eight CLI builds and a separate race test job. The [CI workflow](.github/workflows/core-ci.yml) lists the packages covered by `go vet` and `go test -race`.

| Platform | CLI builds | Additional checks |
| --- | --- | --- |
| Linux | x86-64, ARM64 | Race tests including HTTP, gRPC, VLESS Vision and Shadowsocks UDP |
| macOS | x86-64, ARM64 | `go vet` for ARM64 and local race tests on ARM64 |
| Windows | x86-64, ARM64 | `go vet` for x86-64 |
| FreeBSD | x86-64 | `go vet` for x86-64 |
| Android | ARM64 | `go vet` for ARM64 and connection tests on a physical phone, a phone emulator and a TV emulator |

The core handles traffic the OS sends to it. A `direct` rule intentionally bypasses the proxy. On Android, some requests can still go directly to the network after the OS reports a VPN connection and before traffic enters the tunnel. TCP and UDP requests in flight during a server switch may need a retry.

[CI runs](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) · [Local tests (RU)](CONTRIBUTING.md#проверка) · [Release notes](https://github.com/chami-vpn/chami-core/releases/tag/v26.12.28)

## Contributing

[Report a bug or request a feature](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Contribution guide](CONTRIBUTING.md) · [Code of conduct](CODE_OF_CONDUCT.md)

If you suspect a leak or a routing bypass, [report it privately](https://github.com/chami-vpn/chami-core/security/advisories/new). Remove keys, server addresses and subscription URLs from examples.

## Credits and license

<a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MPL_2.0-46516A?style=flat-square"></a>

ChaMi Core builds on the work of [Project X](https://github.com/XTLS) and the [Xray-core](https://github.com/XTLS/Xray-core) contributors, with roots in [V2Ray](https://github.com/v2fly/v2ray-core).

The source code is available under the [Mozilla Public License 2.0](LICENSE). [Connect-IP](transport/internet/masque/connectip/LICENSE) and other third-party components retain their own licenses.
