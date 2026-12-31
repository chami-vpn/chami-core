<h1 align="center"><img src="docs/assets/chami-core-banner.png" alt="ChaMi Core" width="100%"></h1>

<p align="center">
  <a href="https://github.com/chami-vpn/chami-core/releases/tag/core-v26.12.22"><img alt="Chami-core v26.12.22" src="https://img.shields.io/badge/release-v26.12.22-5651E8?style=flat-square"></a>
  <a href="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush"><img alt="Checks on main" src="https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml/badge.svg?branch=main&amp;event=push"></a>
  <a href="go.mod"><img alt="Go 1.27.5" src="https://img.shields.io/badge/Go-1.27.5-087F99?style=flat-square"></a>
  <a href="LICENSE"><img alt="MPL 2.0" src="https://img.shields.io/badge/license-MPL_2.0-45536A?style=flat-square"></a>
</p>

<p align="center">
  <a href="README.md">Русский</a> · <strong>English</strong> &nbsp; | &nbsp; <a href="#build">Build</a> · <a href="#go-integration">Go integration</a> · <a href="CHANGELOG.md#english">Changes</a> · <a href="SECURITY.md#english">Security</a>
</p>

**ChaMi Core** is a cross-platform network engine written in Go. Embed it in an application or build the command-line program. The fork follows stable [Xray-core](https://github.com/XTLS/Xray-core) releases and focuses on UDP routing by destination, DNS recovery after temporary failures, and reconnection when the network or server changes.

**[Chami-core v26.12.22](https://github.com/chami-vpn/chami-core/releases/tag/core-v26.12.22)** · [Xray-core v26.12.22 baseline](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) · [Changes from upstream](https://github.com/chami-vpn/chami-core/compare/cb0b20ee851d7fd68a903756b0c6ae3cd6486349...core-v26.12.22)

> **Git and Go tag** · `core-v26.12.22`. The number follows the Xray release. The `core-` prefix lets Go resolve the tag while keeping the `github.com/xtls/xray-core` import path.

## Client behavior

| Area | Behavior |
| --- | --- |
| [TUN UDP](proxy/tun/udp_fullcone.go) | When an application sends packets to several destinations through one socket, the core selects a route for each destination. [Direct connections](proxy/freedom/tun_mapping.go) under the same fixed rule can share a source port. |
| [DNS](app/dns/negative_cache_test.go) | Temporary failures allow an early retry. If an A or AAAA lookup fails, the successful answer for the other address family remains available. |
| [VLESS Vision](proxy/vless/outbound) and [REALITY](transport/internet/reality) | Cancellation stops further connection attempts. A failed handshake closes the underlying socket. |
| [XHTTP](transport/internet/splithttp) and [HTTP/2](common/http2) | Connection cleanup accounts for pending streams. Canceling a request lets other clients finish protocol negotiation. |
| [Hysteria2](transport/internet/hysteria) | When an existing path stops responding, a new connection can use a separate session. |
| [gRPC](transport/internet/grpc/encoding) and [mKCP](transport/internet/kcp) | Closing a connection unblocks pending operations. mKCP honors deadline updates during a read. |

[Full release notes and compatibility](CHANGELOG.md#english) · [Upstream update process](CONTRIBUTING.md#обновление-базы-xray)

## Build

This is a source release. Install Git and [Go 1.27.5](go.mod).

```sh
git clone --branch core-v26.12.22 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
git describe --tags --exact-match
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

The `version` command reports the upstream version, `Xray 26.12.22`. Use the Git tag to identify the fork release. Run `./chami-core run -test -c config.json` to check your own configuration.

<details>
<summary><strong>Check the build offline</strong></summary>

On Linux or macOS, pass a minimal configuration over standard input.

```sh
printf '%s\n' '{"outbounds":[{"protocol":"freedom","settings":{"firewall":[{"action":"block"}]}}]}' |
  ./chami-core run -test -format json -c stdin:
```

`Configuration OK.` means the core accepted the configuration. This check does not connect to a server.

</details>

## Go integration

For projects that already import `github.com/xtls/xray-core`, run these commands in the main module. Keep your existing import paths.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@core-v26.12.22
go mod tidy
go list -m github.com/xtls/xray-core
go mod verify
```

Go records a pseudo-version in `go.mod`. In the output of `go list`, check that the replacement points to `github.com/chami-vpn/chami-core` and its suffix matches the first 12 characters of the release commit. Keep `go.mod` and `go.sum` in your project for reproducible builds.

- [Validate JSON](infra/conf/serial/loader.go) with `ValidateJSONConfig` without changing the process environment.
- Use [`SetFileReader`](common/platform/filesystem/file.go) to load assets through your application.
- [Nested profiles](infra/conf/nested_outbound_test.go) may use `settings.vnext` or `settings.servers` for a single server. Define separate outbounds for multiple servers.

> Check the [migration notes](CHANGELOG.md#english) before upgrading if you use `routing.rules[].userLevel`. The router in this release does not match rules by user level.

## Checks and contributions

[GitHub Actions](.github/workflows/core-ci.yml) runs Go race tests on Linux and builds the CLI for Linux, Windows and macOS on amd64 and arm64, Android on arm64, and FreeBSD on amd64. Cross-compilation verifies the build. Device testing is separate.

The core handles traffic delivered to it by the host. A `direct` rule allows a direct connection. Until the operating system establishes a tunnel, traffic may use the underlying network. Some requests may need a retry after an interruption.

[Run local checks](CONTRIBUTING.md#проверка) · [Report a bug](https://github.com/chami-vpn/chami-core/issues/new/choose) · [Report a vulnerability](SECURITY.md#english)

---

Built on the work of [Project X](https://github.com/XTLS) and the [Xray-core](https://github.com/XTLS/Xray-core) and [V2Ray](https://github.com/v2fly/v2ray-core) contributors. Released under the [Mozilla Public License 2.0](LICENSE). [Connect-IP](transport/internet/masque/connectip/LICENSE) and other third-party components retain their own licenses.
