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

[**Release 1.2.4**](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.4) includes source code based on [Xray-core `v26.12.22`](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) ([`cb0b20ee`](https://github.com/XTLS/Xray-core/commit/cb0b20ee851d7fd68a903756b0c6ae3cd6486349)). [Compare with 1.2.3 →](https://github.com/chami-vpn/chami-core/compare/v1.2.3...v1.2.4)

**1.2.4** delivers a comprehensive multi-pass security and stability audit: eliminates nil-deref panics and DoS vectors across `infra/conf` (`PortList`, `SplitHTTP` `sessionIDLength`, `O(V+E)` `dialerProxy` graph validation, `sendThrough` CIDR, `ReadCert`), adds side-effect-free `ValidateJSONConfig` and registry-free `geodata.ValidateIPRules`/`ValidateDomainRules`, hardens VLESS `testpre`, non-blocking TUN `t.raw.Control` + UDP `EAGAIN`/`ENOBUFS` drop, Hysteria2 ECH re-fetch, SplitHTTP HTTP/3 `clientCtx`, mKCP/MASQUE/gRPC buffer ownership, `QUICNameServer` (`DialSystem` + `DialerInterfaceGeneration`), `NewLocalDNSClient` timeout, `TimeoutWrapperReader`, `task.Periodic`, `app/log`/`common/log`, and expands CI with the full `./infra/conf` suite, cross-OS `go vet`, and `freebsd/amd64` builds. See the [changelog (RU)](CHANGELOG.md) for details.

## Quick start

If your Go project already imports Xray-core, run these commands in the main module directory.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@v1.2.4
go mod tidy
go list -m github.com/xtls/xray-core
```

Look for `=> github.com/chami-vpn/chami-core v1.2.4` in the output. Keep the original `github.com/xtls/xray-core` import path.

<details>
<summary><strong>Upgrading from 1.1.1 · Go API and JSON profiles</strong></summary>

JSON profiles stay fully compatible with 1.1.1: `network` continues to accept `tcp`/`raw` and `splithttp`/`xhttp`, and XHTTP/2 now supports `h2Params`. In Go APIs, XHTTP/2, DoH and REALITY moved to the internal `common/http2` package, `reality.UConn.SuppressCloseNotify` and `tls.UConn.SuppressCloseNotify` were removed because `CloseNotify` suppression is always active, and `tls.GeneraticUClient` was replaced by `tls.ChromeClient`. See the [integration notes (RU)](CHANGELOG.md).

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
| [UDP over TUN](proxy/tun/udp_fullcone.go) & [Freedom](proxy/freedom/tun_mapping.go) | Per-destination routing with per-flow queue bounds and LRU eviction; shared direct UDP ports use a single demux reader without duplicating FDs; `tun_android.go` validates FDs and never closes the caller's VPN FD. |
| [DNS](app/dns/negative_cache_test.go) | Empty replies without SOA and `SERVFAIL`/`REFUSED`/`FORMERR` are not cached for `DefaultTTL`; shared queries have a bounded deadline; DoH/QUIC/TCP/UDP release resources and serialize cache updates on cancellation; combined A/AAAA queries keep a valid family on partial failure. |
| [VLESS](proxy/vless/outbound), [Vision](proxy/proxy.go) & [REALITY](transport/internet/reality) | Cancellation interrupts retry delays; `testpre` backs off, waits for demand, and checks wall-clock expiry; Vision uses a lock-free fast path after TLS inspection; failed TLS/REALITY handshakes close sockets. |
| [XHTTP](transport/internet/splithttp) | Adapted to `common/http2` preserving `ConnectionState()` for ALPN and isolating `ALPNTransport` callers on cancel. In `packet-up`, tracks in-flight uploads across XMUX rotation, disables 3xx redirects, validates responses, and releases remainder buffers on error. |
| [Hysteria2](transport/internet/hysteria) & [mKCP](transport/internet/kcp) | `dialer.Close()` interrupts active Hysteria2 dials and preserves `draining` streams until replacement auth succeeds; mKCP synchronizes reads, buffers, and deadlines. |
| [gRPC](transport/internet/grpc) & [TLS](transport/internet/tls/config.go) | Defers dialing until the first RPC with cancellation guards; releases streams and pools cleanly; reloads TLS/OCSP certs atomically with automatic ticker cleanup. |
| [Core](core/runtime/instance.go), [Logger](app/log/log.go) & [Timeouts](common/signal/timer.go) | LIFO stacks for global `SystemDialer` and `logHandler` on `Close()` preserving `RestartLogger`, prevents double `Start()`, adds atomic `filesystem.SetFileReader`, and prevents superseded timers from closing active connections. |

## Build the CLI

Release 1.2.4 requires Git and [Go 1.27.5](go.mod). Check out the release and verify its dependencies.

```sh
git clone --branch v1.2.4 --depth 1 https://github.com/chami-vpn/chami-core.git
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

| Platform | Coverage for 1.2.4 |
| --- | --- |
| Linux | x86-64 and ARM64 builds; CI `go vet` and `-race` package/end-to-end tests across all 39 modified packages (including full `./infra/conf`, `app/dns`, `app/router`, `common/buf`, `common/net`, `common/signal/pubsub`, `common/geodata`, `common/http2`, `splithttp`, `proxy/tun`, `proxy/freedom`, `grpc`, `hysteria`, `kcp`, Vision and Shadowsocks UDP) |
| macOS | Cross-compilation for x86-64 and ARM64 and cross-OS `go vet` in CI; local `-race` test runs on macOS ARM64 |
| Windows | Cross-compilation for x86-64 and ARM64 and cross-OS `go vet` in CI |
| FreeBSD | Cross-compilation for x86-64 and cross-OS `go vet` in CI |
| Android | Cross-compilation for `android/arm64` (`-checklinkname=0`) and cross-OS `go vet` in CI; local `libv2ray` race tests and 4-ABI `libv2ray.aar` build |

The core handles traffic the OS sends to it. A `direct` rule intentionally bypasses the proxy. On Android, some requests can still go directly to the network after the OS reports a VPN connection and before traffic enters the tunnel. TCP and UDP requests in flight during a server switch may need a retry.

[CI runs](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) · [Local tests (RU)](CONTRIBUTING.md#проверка) · [Release notes](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.4)

## Contributing

[Report a bug or request a feature](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Contribution guide](CONTRIBUTING.md) · [Code of conduct](CODE_OF_CONDUCT.md)

If you suspect a leak or a routing bypass, [report it privately](https://github.com/chami-vpn/chami-core/security/advisories/new). Remove keys, server addresses and subscription URLs from examples.

## Credits and license

<a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MPL_2.0-46516A?style=flat-square"></a>

ChaMi Core builds on the work of [Project X](https://github.com/XTLS) and the [Xray-core](https://github.com/XTLS/Xray-core) contributors, with roots in [V2Ray](https://github.com/v2fly/v2ray-core).

The source code is available under the [Mozilla Public License 2.0](LICENSE). [Connect-IP](transport/internet/masque/connectip/LICENSE) and other third-party components retain their own licenses.
