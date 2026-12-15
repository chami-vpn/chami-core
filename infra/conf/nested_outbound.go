package conf

import (
	"encoding/json"
	"fmt"
	"strings"
)

// normalizeOutbound accepts the single-server forms emitted by ChaMi and
// subscription panels. Run it before the usual config and transport checks.
func normalizeOutbound(protocol string, data []byte) ([]byte, error) {
	key := "servers"
	switch strings.ToLower(protocol) {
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
	nested, ok := root[key]
	if !ok {
		return data, nil
	}
	delete(root, key)
	var servers []map[string]json.RawMessage
	if err := json.Unmarshal(nested, &servers); err != nil || len(servers) != 1 || servers[0] == nil {
		return nil, fmt.Errorf("%s requires one server in %s", protocol, key)
	}
	server := servers[0]
	var address string
	var port uint16
	if json.Unmarshal(server["address"], &address) != nil || strings.TrimSpace(address) == "" || json.Unmarshal(server["port"], &port) != nil || port == 0 {
		return nil, fmt.Errorf("invalid %s endpoint", key)
	}
	users, hasUsers := server["users"]
	delete(server, "users")
	if key == "vnext" || hasUsers {
		var accounts []map[string]json.RawMessage
		if json.Unmarshal(users, &accounts) != nil || len(accounts) != 1 || accounts[0] == nil {
			return nil, fmt.Errorf("expected one user in %s", key)
		}
		for field, value := range accounts[0] {
			switch field {
			case "id", "encryption", "flow", "level", "email", "security", "alterId", "seed", "reverse", "testpre", "testseed", "multiplex", "user", "pass":
			default:
				return nil, fmt.Errorf("unsupported nested user field %q", field)
			}
			if _, exists := server[field]; exists {
				return nil, fmt.Errorf("duplicate nested field %q", field)
			}
			server[field] = value
		}
	}
	for field, value := range root {
		if field != "multiplex" {
			return nil, fmt.Errorf("cannot mix %s with %q", key, field)
		}
		if _, exists := server[field]; exists {
			return nil, fmt.Errorf("duplicate %q", field)
		}
		server[field] = value
	}
	return json.Marshal(server)
}
