package conf_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/xtls/xray-core/infra/conf"
	"github.com/xtls/xray-core/infra/conf/serial"
)

func TestMalformedConfigsRejectWithoutPanic(t *testing.T) {
	cases := []struct {
		name string
		json string
	}{
		{
			name: "nil dns server entry",
			json: `{"dns":{"servers":[null]},"outbounds":[{"protocol":"freedom"}]}`,
		},
		{
			name: "dns server missing address",
			json: `{"dns":{"servers":[{}]},"outbounds":[{"protocol":"freedom"}]}`,
		},
		{
			name: "nil dns host value",
			json: `{"dns":{"hosts":{"example.com":null}},"outbounds":[{"protocol":"freedom"}]}`,
		},
		{
			name: "nil dns host array element",
			json: `{"dns":{"hosts":{"example.com":[null]}},"outbounds":[{"protocol":"freedom"}]}`,
		},
		{
			name: "nil fakedns pool element",
			json: `{"fakedns":[null],"outbounds":[{"protocol":"freedom"}]}`,
		},
		{
			name: "nil balancer entry",
			json: `{"routing":{"balancers":[null]},"outbounds":[{"protocol":"freedom"}]}`,
		},
		{
			name: "nil freedom noise",
			json: `{"outbounds":[{"protocol":"freedom","settings":{"noises":[null]}}]}`,
		},
		{
			name: "nil freedom firewall",
			json: `{"outbounds":[{"protocol":"freedom","settings":{"firewall":[null]}}]}`,
		},
		{
			name: "nil dns outbound rule",
			json: `{"outbounds":[{"protocol":"dns","settings":{"rules":[null]}}]}`,
		},
		{
			name: "nil tls certificate",
			json: `{"outbounds":[{"protocol":"freedom","streamSettings":{"security":"tls","tlsSettings":{"certificates":[null]}}}]}`,
		},
		{
			name: "nil customSockopt",
			json: `{"outbounds":[{"protocol":"freedom","streamSettings":{"sockopt":{"customSockopt":[null]}}}]}`,
		},
		{
			name: "nil wireguard peer",
			json: `{"outbounds":[{"protocol":"wireguard","settings":{"secretKey":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","peers":[null]}}]}`,
		},
		{
			name: "invalid reality spiderX percent escape",
			json: `{"outbounds":[{"protocol":"vless","settings":{"address":"1.2.3.4","port":443,"id":"11111111-1111-1111-1111-111111111111"},"streamSettings":{"security":"reality","realitySettings":{"serverName":"example.com","publicKey":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","spiderX":"/%zz"}}}]}`,
		},
		{
			name: "invalid sendThrough CIDR",
			json: `{"outbounds":[{"protocol":"freedom","sendThrough":"not-an-ip/999"}]}`,
		},
		{
			name: "invalid router attribute regex",
			json: `{"routing":{"rules":[{"attrs":{":path":"[unclosed"},"outboundTag":"direct"}]},"outbounds":[{"tag":"direct","protocol":"freedom"}]}`,
		},
		{
			name: "splithttp sessionIDLength maxInt32 overflow",
			json: `{"outbounds":[{"protocol":"freedom","streamSettings":{"network":"xhttp","xhttpSettings":{"sessionIDTable":"a","sessionIDLength":"2147483647"}}}]}`,
		},
		{
			name: "splithttp sessionIDLength huge OOM",
			json: `{"outbounds":[{"protocol":"freedom","streamSettings":{"network":"xhttp","xhttpSettings":{"sessionIDTable":"hex","sessionIDLength":"100000000"}}}]}`,
		},
		{
			name: "splithttp sessionIDLength negative",
			json: `{"outbounds":[{"protocol":"freedom","streamSettings":{"network":"xhttp","xhttpSettings":{"sessionIDTable":"hex","sessionIDLength":"-1000000-0"}}}]}`,
		},
		{
			name: "dialerProxy self cycle",
			json: `{"outbounds":[{"tag":"a","protocol":"freedom","streamSettings":{"sockopt":{"dialerProxy":"a"}}}]}`,
		},
		{
			name: "dialerProxy two-node cycle",
			json: `{"outbounds":[{"tag":"a","protocol":"freedom","streamSettings":{"sockopt":{"dialerProxy":"b"}}},{"tag":"b","protocol":"freedom","streamSettings":{"sockopt":{"dialerProxy":"a"}}}]}`,
		},
		{
			name: "nested outbound unicode long-s duplicate",
			json: `{"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"1.2.3.4","addre\u017f\u017f":"5.6.7.8","port":443,"users":[{"id":"11111111-1111-1111-1111-111111111111"}]}]}}]}`,
		},
		{
			name: "hysteria client port zero without udphop",
			json: `{"outbounds":[{"protocol":"hysteria","settings":{"version":2,"address":"example.com"}}]}`,
		},
		{
			name: "hysteria server nil user",
			json: `{"inbounds":[{"protocol":"hysteria","port":443,"settings":{"version":2,"users":[null]}}]}`,
		},
		{
			name: "trojan server nil user",
			json: `{"inbounds":[{"protocol":"trojan","port":443,"settings":{"clients":[null]}}]}`,
		},
		{
			name: "vless server nil fallback",
			json: `{"inbounds":[{"protocol":"vless","port":443,"settings":{"clients":[],"decryption":"none","fallbacks":[null]}}]}`,
		},
		{
			name: "shadowsocks server nil user",
			json: `{"inbounds":[{"protocol":"shadowsocks","port":443,"settings":{"users":[null]}}]}`,
		},
		{
			name: "shadowsocks 2022 nil relay",
			json: `{"inbounds":[{"protocol":"shadowsocks","port":443,"settings":{"method":"2022-blake3-aes-128-gcm","password":"YXN5bnRoZXRpY2tleTEyMw==","clients":[null]}}]}`,
		},
		{
			name: "socks server nil account",
			json: `{"inbounds":[{"protocol":"socks","port":1080,"settings":{"auth":"password","accounts":[null]}}]}`,
		},
		{
			name: "masque server nil user",
			json: `{"inbounds":[{"protocol":"masque","port":443,"settings":{"users":[null]}}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var cfg conf.Config
			if err := json.Unmarshal([]byte(tc.json), &cfg); err != nil {
				return // rejected during JSON decode
			}
			if _, err := cfg.BuildWithoutEnv(); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestValidateJSONConfigDoesNotMutateEnv(t *testing.T) {
	const key = "CHAMI_TEST_VALIDATE_NO_ENV_MUTATION"
	t.Cleanup(func() {
		_ = os.Unsetenv(key)
		_ = os.Unsetenv("HYSTERIA_BBR_DEBUG")
		_ = os.Unsetenv("HYSTERIA_BRUTAL_DEBUG")
	})
	_ = os.Unsetenv(key)
	_ = os.Unsetenv("HYSTERIA_BBR_DEBUG")
	_ = os.Unsetenv("HYSTERIA_BRUTAL_DEBUG")

	raw := `{"env":{"` + key + `":"leaked"},"outbounds":[{"protocol":"freedom","streamSettings":{"finalmask":{"quicParams":{"debug":true}}}}]}`
	if err := serial.ValidateJSONConfig(strings.NewReader(raw)); err != nil {
		t.Fatalf("ValidateJSONConfig failed: %v", err)
	}
	if got := os.Getenv(key); got != "" {
		t.Fatalf("ValidateJSONConfig mutated env %s=%q", key, got)
	}
	if got := os.Getenv("HYSTERIA_BBR_DEBUG"); got != "" {
		t.Fatalf("ValidateJSONConfig mutated HYSTERIA_BBR_DEBUG=%q", got)
	}
	if got := os.Getenv("HYSTERIA_BRUTAL_DEBUG"); got != "" {
		t.Fatalf("ValidateJSONConfig mutated HYSTERIA_BRUTAL_DEBUG=%q", got)
	}

	// Even Build() must not mutate HYSTERIA_*_DEBUG or c.Env when config validation fails.
	badRaw := `{"env":{"` + key + `":"rolled-back"},"outbounds":[{"protocol":"freedom","streamSettings":{"finalmask":{"quicParams":{"debug":true,"congestion":"invalid"}}}}]}`
	if _, err := serial.LoadJSONConfig(strings.NewReader(badRaw)); err == nil {
		t.Fatal("expected invalid quicParams congestion to fail")
	}
	if got := os.Getenv(key); got != "" {
		t.Fatalf("failed Build leaked env %s=%q", key, got)
	}
	if got := os.Getenv("HYSTERIA_BBR_DEBUG"); got != "" {
		t.Fatalf("failed Build mutated HYSTERIA_BBR_DEBUG=%q", got)
	}
}

func TestHysteriaClientPortZeroAllowedWithUDPHop(t *testing.T) {
	raw := `{"outbounds":[{"protocol":"hysteria","settings":{"version":2,"address":"example.com","port":0},"streamSettings":{"network":"hysteria","finalmask":{"udp":[{"type":"udphop","settings":{"mode":"intervalremote","remotePorts":"20000-20010"}}]}}}]}`
	if err := serial.ValidateJSONConfig(strings.NewReader(raw)); err != nil {
		t.Fatalf("expected hysteria port 0 with udphop remotePorts to succeed, got: %v", err)
	}
	// intervallocal does not override remote port, so port 0 must be rejected.
	badLocal := `{"outbounds":[{"protocol":"hysteria","settings":{"version":2,"address":"example.com","port":0},"streamSettings":{"network":"hysteria","finalmask":{"udp":[{"type":"udphop","settings":{"mode":"intervallocal","remotePorts":"20000-20010"}}]}}}]}`
	if err := serial.ValidateJSONConfig(strings.NewReader(badLocal)); err == nil {
		t.Fatal("expected hysteria port 0 with intervallocal udphop to fail")
	}
}

func TestFlatClientPortZeroValidation(t *testing.T) {
	rejected := []struct {
		name string
		raw  string
	}{
		{"vless_port_zero", `{"outbounds":[{"protocol":"vless","settings":{"address":"example.com","port":0,"id":"00000000-0000-4000-8000-000000000001","encryption":"none"}}]}`},
		{"vmess_port_zero", `{"outbounds":[{"protocol":"vmess","settings":{"address":"example.com","port":0,"id":"00000000-0000-4000-8000-000000000001"}}]}`},
		{"socks_port_zero", `{"outbounds":[{"protocol":"socks","settings":{"address":"example.com","port":0}}]}`},
		{"http_port_zero", `{"outbounds":[{"protocol":"http","settings":{"address":"example.com","port":0}}]}`},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if err := serial.ValidateJSONConfig(strings.NewReader(tc.raw)); err == nil {
				t.Fatalf("expected %s to fail validation", tc.name)
			}
		})
	}

	allowed := []struct {
		name string
		raw  string
	}{
		{"vless_unix_socket", `{"outbounds":[{"protocol":"vless","settings":{"address":"/tmp/vless.sock","port":0,"id":"00000000-0000-4000-8000-000000000001","encryption":"none"},"streamSettings":{"security":"tls"}}]}`},
		{"vless_abstract_unix", `{"outbounds":[{"protocol":"vless","settings":{"address":"@vless-sock","port":0,"id":"00000000-0000-4000-8000-000000000001","encryption":"none"},"streamSettings":{"security":"tls"}}]}`},
		{"socks_unix_socket", `{"outbounds":[{"protocol":"socks","settings":{"address":"/tmp/socks.sock","port":0}}]}`},
		{"vless_srv_port", `{"outbounds":[{"protocol":"vless","settings":{"address":"_vless._tcp.example.com","port":0,"id":"00000000-0000-4000-8000-000000000001","encryption":"none"},"streamSettings":{"security":"tls","sockopt":{"addressPortStrategy":"srvPortOnly"}}}]}`},
		{"vless_xdrive_port_zero", `{"outbounds":[{"protocol":"vless","settings":{"address":"googleapis.com","id":"00000000-0000-4000-8000-000000000001","encryption":"mlkem768x25519plus.native.0rtt.XKbaq1BuzJKKKPxZbwgRpn-gYQbnhrYketgezASCL1I"},"streamSettings":{"network":"xdrive","security":"tls","xdriveSettings":{"remoteFolder":"/tmp/xdrive","service":"local"}}}]}`},
		{"hysteria_xicmp_port_zero", `{"outbounds":[{"protocol":"hysteria","settings":{"version":2,"address":"1.2.3.4"},"streamSettings":{"network":"hysteria","finalmask":{"udp":[{"type":"xicmp","settings":{"ips":["1.2.3.4"]}}]}}}]}`},
		{"freedom_reversed_rand_noise", `{"outbounds":[{"protocol":"freedom","settings":{"noises":[{"type":"rand","packet":"20-10"}]}}]}`},
	}
	for _, tc := range allowed {
		t.Run(tc.name, func(t *testing.T) {
			if err := serial.ValidateJSONConfig(strings.NewReader(tc.raw)); err != nil {
				t.Fatalf("expected %s to succeed, got: %v", tc.name, err)
			}
		})
	}
}

func TestControlAuditAntiDoSAndHardening(t *testing.T) {
	rejected := []struct {
		name string
		raw  string
	}{
		{"portlist_uint32_max_qtype", `{"outbounds":[{"protocol":"dns","settings":{"rules":[{"action":"drop","qType":4294967295}]}}]}`},
		{"portlist_uint32_max_udphop", `{"outbounds":[{"protocol":"freedom","streamSettings":{"finalmask":{"udp":[{"type":"udphop","settings":{"mode":"intervalremote","remotePorts":4294967295}}]}}}]}`},
		{"portlist_reversed_range", `{"outbounds":[{"protocol":"dns","settings":{"rules":[{"action":"drop","qType":"100-10"}]}}]}`},
		{"ech_sockopt_dialerproxy_cycle", `{"outbounds":[{"tag":"a","protocol":"freedom","streamSettings":{"security":"tls","tlsSettings":{"echConfigList":"example.com+https://1.1.1.1/dns-query","echSockopt":{"dialerProxy":"a"}}}}]}`},
		{"leastload_nil_cost", `{"routing":{"balancers":[{"tag":"b","selector":["a"],"strategy":{"type":"leastLoad","settings":{"costs":[null]}}}]}}`},
		{"download_settings_missing_addr", `{"outbounds":[{"protocol":"freedom","streamSettings":{"network":"xhttp","xhttpSettings":{"downloadSettings":{"network":"xhttp"}}}}]}`},
		{"download_settings_wrong_network", `{"outbounds":[{"protocol":"freedom","streamSettings":{"network":"xhttp","xhttpSettings":{"downloadSettings":{"address":"127.0.0.1","port":443,"network":"raw"}}}}]}`},
		{"freedom_negative_fragment_length", `{"outbounds":[{"protocol":"freedom","settings":{"fragment":{"packets":"tlshello","length":"-10--5","interval":"10"}}}]}`},
		{"freedom_negative_firewall_delay", `{"outbounds":[{"protocol":"freedom","settings":{"firewall":[{"action":"block","delay":"-10-10"}]}}]}`},
		{"fragment_negative_packets", `{"outbounds":[{"protocol":"freedom","streamSettings":{"finalmask":{"tcp":[{"type":"fragment","settings":{"packets":"-5--1","length":"10-20","delay":"1-2"}}]}}}]}`},
		{"noise_negative_reset", `{"outbounds":[{"protocol":"freedom","streamSettings":{"finalmask":{"udp":[{"type":"noise","settings":{"reset":"-5-10","noise":[{"rand":"10-20"}]}}]}}}]}`},
		{"xdns_ech_dialerproxy_cycle", `{"outbounds":[{"tag":"a","protocol":"freedom","streamSettings":{"finalmask":{"udp":[{"type":"xdns","settings":{"domains":[{"names":["example.com"]}],"resolvers":[{"addrs":["https://1.1.1.1/dns-query"],"tlsConfig":{"echConfigList":"example.com+https://1.1.1.1/dns-query","echSockopt":{"dialerProxy":"a"}}}]}}]}}}]}`},
		{"freedom_huge_noise_rand", `{"outbounds":[{"protocol":"freedom","settings":{"noises":[{"type":"rand","packet":"1000000000"}]}}]}`},
		{"policy_buffer_size_overflow", `{"policy":{"levels":{"0":{"bufferSize":2097152}}}}`},
		{"env_empty_key", `{"env":{"":"val"},"outbounds":[{"protocol":"freedom"}]}`},
		{"env_equals_in_key", `{"env":{"A=B":"val"},"outbounds":[{"protocol":"freedom"}]}`},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if err := serial.ValidateJSONConfig(strings.NewReader(tc.raw)); err == nil {
				t.Fatalf("expected %s to fail validation", tc.name)
			}
		})
	}

	// Duplicate-tag dialerProxy DAG of depth 7 with 20 duplicates per layer must finish in O(V+E), not 20^7.
	var sb strings.Builder
	sb.WriteString(`{"outbounds":[`)
	first := true
	for layer := range 7 {
		for range 20 {
			if !first {
				sb.WriteByte(',')
			}
			first = false
			sb.WriteString(`{"tag":"L`)
			sb.WriteByte(byte('0' + layer))
			sb.WriteString(`","protocol":"freedom","streamSettings":{"sockopt":{"dialerProxy":"L`)
			sb.WriteByte(byte('1' + layer))
			sb.WriteString(`"}}}`)
		}
	}
	sb.WriteString(`,{"tag":"L7","protocol":"freedom"}]}`)
	if err := serial.ValidateJSONConfig(strings.NewReader(sb.String())); err != nil {
		t.Fatalf("valid duplicate-tag DAG failed: %v", err)
	}
}

// The result must not depend on which tag the graph traversal visits first.
func TestDialerProxyDepth(t *testing.T) {
	for hops := 8; hops <= 9; hops++ {
		var chain []string
		for i := 0; i < hops; i++ {
			chain = append(chain, fmt.Sprintf(`{"tag":"n%d","protocol":"freedom","streamSettings":{"sockopt":{"dialerProxy":"n%d"}}}`, i, i+1))
		}
		chain = append(chain, fmt.Sprintf(`{"tag":"n%d","protocol":"freedom"}`, hops))
		err := serial.ValidateJSONConfig(strings.NewReader(`{"outbounds":[` + strings.Join(chain, ",") + `]}`))
		if (err == nil) != (hops == 8) {
			t.Fatalf("%d proxy hops: %v", hops, err)
		}
	}
}
