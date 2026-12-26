package conf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

func findFieldCI(fields map[string]json.RawMessage, target string) (string, json.RawMessage, bool) {
	for k, v := range fields {
		if strings.EqualFold(k, target) {
			return k, v, true
		}
	}
	return "", nil, false
}

// foldKey matches strings.EqualFold / encoding/json's Unicode simple case folding
// (including U+017F 'ſ' -> 's' and U+212A 'K' -> 'k') in O(len(s)) time.
func foldKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < utf8.RuneSelf {
			if 'A' <= r && r <= 'Z' {
				r += 'a' - 'A'
			}
			b.WriteRune(r)
			continue
		}
		minR := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			if next < minR {
				minR = next
			}
		}
		if minR < utf8.RuneSelf && 'A' <= minR && minR <= 'Z' {
			minR += 'a' - 'A'
		}
		b.WriteRune(minR)
	}
	return b.String()
}

func hasDuplicateKeyCI(fields map[string]json.RawMessage) (string, bool) {
	seen := make(map[string]struct{}, len(fields))
	for k := range fields {
		folded := foldKey(k)
		if _, exists := seen[folded]; exists {
			return k, true
		}
		seen[folded] = struct{}{}
	}
	return "", false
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
	if dup, ok := hasDuplicateKeyCI(root); ok {
		return nil, fmt.Errorf("duplicate %q", dup)
	}
	nestedKey, nested, ok := findFieldCI(root, key)
	if !ok {
		return data, nil
	}
	delete(root, nestedKey)
	var servers []map[string]json.RawMessage
	if err := json.Unmarshal(nested, &servers); err != nil || len(servers) != 1 || servers[0] == nil {
		return nil, fmt.Errorf("%s requires one server in %s", protocol, key)
	}
	server := servers[0]
	if dup, ok := hasDuplicateKeyCI(server); ok {
		return nil, fmt.Errorf("duplicate nested field %q", dup)
	}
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
			if dup, ok := hasDuplicateKeyCI(accounts[0]); ok {
				return nil, fmt.Errorf("duplicate nested user field %q", dup)
			}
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
