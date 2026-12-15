# ChaMi Core changelog

## 1.0.0 (unreleased)

First planned standalone release of the ChaMi VPN core. Changes are relative to [XTLS/Xray-core at ea4ba94d](https://github.com/XTLS/Xray-core/commit/ea4ba94dc7e678920fbd9ead8ce0b0194ff7a4e2). The upstream version reported by Xray and the ChaMi release number are independent.

### Routing and connections

- Route traffic from a shared TUN UDP socket by destination. Keep compatible direct mappings without reusing a direct path for a proxied destination.
- Close failed TCP/TLS and REALITY connections and limit the lifetime of REALITY follow-up requests.
- Prevent an old activity timer from canceling a connection after its timeout changes.

### XHTTP

- Check HTTP/1.1 packet upload responses, bound concurrent uploads and cancel pending requests and delays when a connection closes.
- Release the outbound's own connection pools during shutdown, including HTTP/2 sockets with unfinished responses.
- Keep regression tests for packet upload size ranges and QUIC congestion checks from [upstream #7564](https://github.com/XTLS/Xray-core/pull/7564).

### Hysteria2

- Reject missing and blank server addresses before dialing to prevent a crash on the first connection ([upstream #7557](https://github.com/XTLS/Xray-core/issues/7557)).
- Recover from stalled QUIC sessions, detach stalled UDP flows and preserve working streams when selecting a replacement session.
- Allow room for the Hysteria header on full-size UDP payloads. Use the upstream fragment count limit from [upstream #7591](https://github.com/XTLS/Xray-core/pull/7591).

### Server TLS

- Publish certificate and OCSP updates atomically so concurrent handshakes can finish with their original certificate. Keep the last working certificate when the new key does not match.

### Compatibility and maintenance

- Convert single-server `settings.vnext` and `settings.servers` from ChaMi to the current outbound format before validation. Keep the Android log registration API.
- Use upstream tag cache synchronization and upstream changes for [incomplete TLS ClientHello records](https://github.com/XTLS/Xray-core/pull/7544), [timer activity reset](https://github.com/XTLS/Xray-core/pull/7519), [XDNS upload length checks](https://github.com/XTLS/Xray-core/pull/7507) and [BLAKE3](https://github.com/XTLS/Xray-core/pull/7498).
- Require Go 1.27.5 and update `golang.org/x/net` to v0.64.0, `golang.org/x/crypto` to v0.60.0 and indirect Pion DTLS to v3.1.14.
- Synchronize the periodic task test counter and adopt the UDP test server shutdown change from [upstream #7594](https://github.com/XTLS/Xray-core/pull/7594).
