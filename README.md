# ChaMi Core

ChaMi Core is the [Xray-core](https://github.com/XTLS/Xray-core) fork maintained for [ChaMi VPN](https://chama.cc). The main use case is an embedded VPN client that switches servers, stops and reconnects without restarting the application.

[Changelog](CHANGELOG.md) · [Project X documentation](https://xtls.github.io/) · [Upstream releases](https://github.com/XTLS/Xray-core/releases)

## Differences from upstream

The comparison starts at [Xray-core ea4ba94d](https://github.com/XTLS/Xray-core/commit/ea4ba94dc7e678920fbd9ead8ce0b0194ff7a4e2). See the [changelog](CHANGELOG.md) for their origin.

| Area | Client behaviour |
| --- | --- |
| [TUN UDP](proxy/tun/udp_fullcone.go) | Evaluate routing per destination when one socket sends to multiple destinations. Reuse direct mappings only for compatible routes. |
| [TCP](transport/internet/tcp/dialer.go) and [REALITY](transport/internet/reality/reality.go) | Release connections after failed handshakes and bound follow-up requests after a certificate mismatch. |
| [XHTTP](transport/internet/splithttp) | Cancel pending uploads and streams when the caller stops. Closing an outbound releases its HTTP/2 sockets even when responses are still pending. |
| [Hysteria2](transport/internet/hysteria) | Replace unresponsive QUIC sessions while preserving live streams. Reserve header space for full-size [UDP payloads](proxy/hysteria). |
| [Timeouts](common/signal/timer.go) | Ignore stale timer callbacks after a timeout change. |

The Android integration accepts a single nested endpoint for VLESS, VMess, Trojan, Shadowsocks, SOCKS and HTTP. Profiles with multiple servers or multiple users per outbound require separate outbounds.

The Android client supplies the routing rules and controls the VPN interface. A direct route intentionally uses the underlying network. The core alone cannot enforce routing before the operating system has established the VPN.

## Build and test

Use Go 1.27.5 to reproduce the reference CLI build. From a clean checkout, run the commands below with a POSIX shell. The first build needs access to the modules in [go.mod](go.mod).

```sh
go mod download
go mod verify
CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -ldflags='-buildid=' -o ./chami-core ./main
./chami-core version
```

For a byte comparison, use the same source revision, Go toolchain, operating system, architecture and build flags. The CLI retains the upstream Xray version string. Record the ChaMi commit separately with `git rev-parse HEAD`.

Run focused regression tests on a platform with Go race detector support, a C compiler and local socket access.

```sh
go test -race -count=1 ./common/signal ./app/proxyman/outbound ./proxy/tun ./proxy/hysteria ./transport/internet/reality ./transport/internet/tcp ./transport/internet/splithttp ./transport/internet/hysteria
```

## Embed in a Go project

The module path remains `github.com/xtls/xray-core`. Keep the upstream import paths and use a replacement in the consuming module. For a local checkout next to that module, run the following from the consuming project.

```sh
go mod edit -replace=github.com/xtls/xray-core=../chami-core
go mod tidy
```

For a distributed build, pin the replacement to a reviewed revision of `github.com/chami-vpn/chami-core`. The client and core have independent release cycles.

## Attribution and license

Xray-core is developed by [Project X](https://github.com/XTLS) and its contributors. [Xray-core v1.0.0](https://github.com/XTLS/Xray-core/releases/tag/v1.0.0) was forked from [v2ray-core](https://github.com/v2fly/v2ray-core/commit/9a03cc5c98d04cc28320fcee26dbc236b3291256).

ChaMi Core retains the [Mozilla Public License 2.0](LICENSE). The [Connect-IP license](transport/internet/masque/connectip/LICENSE) and the licenses of third-party dependencies also apply to their respective components.

The upstream Xray-core ZIP packages for Windows include the optional runtime-loaded [Wintun](https://www.wintun.net/) driver for TUN inbound. The official prebuilt, signed `wintun.dll` is distributed unmodified under the Wintun Prebuilt Binaries License (PBL). Copyright (C) 2018–2021 WireGuard LLC. All Rights Reserved. See the [upstream redistribution notice](https://github.com/XTLS/Xray-core#bundled-third-party-components-redistribution) for details.
