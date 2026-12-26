package conf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

func findFieldCI(fields map[string]json.RawMessage, target string) (string, json.RawMessage, bool) {
	for k, v := range fields {
		if strings.EqualFold(k, target) {
			return k, v, true
		}
	}
	return "", nil, false
}

func isNullJSON(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// normalizeOutbound accepts the single-server forms used in subscription profiles.
// Run it before the usual config and transport checks.
func normalizeOutbound(protocol string, data []byte) ([]byte, error) {
	proto := strings.ToLower(protocol)
	key := "servers"
	switch proto {
	case "vless", "vmess":
		key = "vnext"
	case "trojan", "shadowsocks", "http", "socks":
	default:
		return data, nil
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	nestedKey, nested, ok := findFieldCI(root, key)
	if !ok {
		return data, nil
	}
	delete(root, nestedKey)
	if _, _, dup := findFieldCI(root, key); dup {
		return nil, fmt.Errorf("duplicate %q", key)
	}
	var servers []map[string]json.RawMessage
	if err := json.Unmarshal(nested, &servers); err != nil || len(servers) != 1 || servers[0] == nil {
		return nil, fmt.Errorf("%s requires one server in %s", protocol, key)
	}
	server := servers[0]
	var address string
	var port uint16
	_, addrRaw, hasAddr := findFieldCI(server, "address")
	_, portRaw, hasPort := findFieldCI(server, "port")
	if !hasAddr || json.Unmarshal(addrRaw, &address) != nil || strings.TrimSpace(address) == "" ||
		!hasPort || json.Unmarshal(portRaw, &port) != nil || port == 0 {
		return nil, fmt.Errorf("invalid %s endpoint", key)
	}
	usersKey, users, hasUsers := findFieldCI(server, "users")
	if hasUsers {
		delete(server, usersKey)
		if _, _, dup := findFieldCI(server, "users"); dup {
			return nil, fmt.Errorf("duplicate nested field %q", "users")
		}
	}
	if key == "vnext" || (hasUsers && !isNullJSON(users)) {
		var accounts []map[string]json.RawMessage
		if err := json.Unmarshal(users, &accounts); err != nil {
			return nil, fmt.Errorf("expected one user in %s", key)
		}
		// Unauthenticated legacy http/socks configs often emit "users": [].
		if len(accounts) == 0 && (proto == "http" || proto == "socks") {
			accounts = nil
		} else if len(accounts) != 1 || accounts[0] == nil {
			return nil, fmt.Errorf("expected one user in %s", key)
		}
		if len(accounts) == 1 {
			for field, value := range accounts[0] {
				switch strings.ToLower(field) {
				case "id", "encryption", "flow", "level", "email", "security", "alterid", "seed", "reverse", "testpre", "testseed", "multiplex", "user", "pass", "experiments":
				default:
					return nil, fmt.Errorf("unsupported nested user field %q", field)
				}
				if _, _, exists := findFieldCI(server, field); exists {
					return nil, fmt.Errorf("duplicate nested field %q", field)
				}
				server[field] = value
			}
		}
	}
	for field, value := range root {
		allow := strings.EqualFold(field, "multiplex") || (proto == "http" && strings.EqualFold(field, "headers"))
		if !allow {
			return nil, fmt.Errorf("cannot mix %s with %q", key, field)
		}
		if _, _, exists := findFieldCI(server, field); exists {
			return nil, fmt.Errorf("duplicate %q", field)
		}
		server[field] = value
	}
	return json.Marshal(server)
}
