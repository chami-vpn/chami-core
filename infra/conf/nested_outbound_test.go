package conf

import (
	"encoding/json"
	"testing"

	"google.golang.org/protobuf/proto"
)

func TestChaMiOutboundCompatibility(t *testing.T) {
	const id = `"id":"00000000-0000-4000-8000-000000000001"`
	const endpoint = `"address":"127.0.0.1","port":443`
	for _, tc := range []struct {
		protocol, key, fields string
		user                  bool
	}{
		{"vless", "vnext", id + `,"encryption":"none","flow":"xtls-rprx-vision"`, true},
		{"vmess", "vnext", id + `,"security":"auto"`, true},
		{"http", "servers", `"user":"fixture","pass":"test"`, true},
		{"socks", "servers", `"user":"fixture","pass":"test"`, true},
		{"trojan", "servers", `"password":"test"`, false},
		{"shadowsocks", "servers", `"method":"aes-128-gcm","password":"test"`, false},
	} {
		t.Run(tc.protocol, func(t *testing.T) {
			build := func(s string) proto.Message {
				raw := json.RawMessage(s)
				cfg := OutboundDetourConfig{Protocol: tc.protocol, Settings: &raw}
				out, err := cfg.Build()
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			flat := build("{" + endpoint + "," + tc.fields + "}")
			body := tc.fields
			if tc.user {
				body = `"users":[{` + body + `}]`
			}
			nested := build(`{"` + tc.key + `":[{` + endpoint + "," + body + `}]}`)
			if !proto.Equal(flat, nested) {
				t.Fatal("outbound differs after conversion")
			}
		})
	}
}

func TestChaMiInvalidNestedOutbound(t *testing.T) {
	const peer = `{"address":"8.8.8.8","port":443,"users":[{"id":"00000000-0000-4000-8000-000000000001","encryption":"none"}]}`
	for _, s := range []string{
		`{"vnext":[]}`, `{"vnext":[null]}`, `{"vnext":[` + peer + "," + peer + `]}`,
		`{"address":"localhost","vnext":[` + peer + `]}`, `{"vnext":[{"address":"127.0.0.1","port":443,"users":[{"address":"localhost"}]}]}`,
	} {
		if _, err := normalizeOutbound("vless", []byte(s)); err == nil {
			t.Fatal("accepted ambiguous input", s)
		}
	}
	raw := json.RawMessage(`{"vnext":[` + peer + `]}`)
	cfg := OutboundDetourConfig{Protocol: "vless", Settings: &raw}
	if _, err := cfg.Build(); err == nil {
		t.Fatal("accepted plaintext public VLESS")
	}
}
