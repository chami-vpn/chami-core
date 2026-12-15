package conf_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xtls/xray-core/infra/conf"
	"github.com/xtls/xray-core/proxy/hysteria"
)

func TestHysteriaClientAddress(t *testing.T) {
	t.Setenv("XRAY_TEST_HY_ADDR", "")
	for _, tc := range []struct{ name, field, want string }{
		{"missing", "", ""},
		{"null", `,"address":null`, ""},
		{"empty", `,"address":""`, ""},
		{"spaces", `,"address":"   "`, ""},
		{"empty environment variable", `,"address":"env:XRAY_TEST_HY_ADDR"`, ""},
		{"IPv4", `,"address":"127.0.0.1"`, "127.0.0.1"},
		{"IPv6", `,"address":"::1"`, "[::1]"},
		{"domain", `,"address":"example.org"`, "example.org"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg conf.HysteriaClientConfig
			if err := json.Unmarshal([]byte(`{"version":2,"port":443`+tc.field+`}`), &cfg); err != nil {
				t.Fatal(err)
			}
			msg, err := cfg.Build()
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), "address") || msg != nil {
					t.Fatalf("expected an address error, got %v, %v", msg, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			server := msg.(*hysteria.ClientConfig).Server
			if server.Address.AsAddress().String() != tc.want || server.Port != 443 {
				t.Fatalf("unexpected server: %v", server)
			}
		})
	}
}
