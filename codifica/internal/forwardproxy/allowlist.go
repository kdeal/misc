package forwardproxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Domain -> authenticated username (empty for anonymous access) -> ports.
type allowList map[string]map[string]allowedPorts

type allowedPorts struct {
	all   bool
	ports map[uint16]bool
}

func loadAllowList(path string, authenticated bool) (allowList, error) {
	file, err := openAccessFile(path)
	if err != nil {
		return nil, fmt.Errorf("open allow list: %w", err)
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read allow list %q: %w", path, err)
	}
	list, err := parseAllowList(data, authenticated)
	if err != nil {
		return nil, fmt.Errorf("allow list %q: %w", path, err)
	}
	return list, nil
}

func parseAllowList(data []byte, authenticated bool) (allowList, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("expected UTF-8 JSON")
	}
	var domains ruleObject
	if err := json.Unmarshal(data, &domains); err != nil {
		return nil, err
	}
	list := make(allowList, len(domains))
	for domain, raw := range domains {
		if !allowedHost(domain) {
			return nil, fmt.Errorf("invalid domain %q", domain)
		}
		host := normalizeHost(domain)
		if _, exists := list[host]; exists {
			return nil, fmt.Errorf("duplicate domain %q", domain)
		}
		var users ruleObject
		if authenticated {
			if err := json.Unmarshal(raw, &users); err != nil {
				return nil, fmt.Errorf("users for %q: %w", domain, err)
			}
		} else {
			users = ruleObject{"": raw}
		}
		list[host] = make(map[string]allowedPorts, len(users))
		for user, value := range users {
			if authenticated && !validUsername(user) {
				return nil, fmt.Errorf("invalid username for %q", domain)
			}
			ports, err := parsePorts(value)
			if err != nil {
				return nil, fmt.Errorf("domain %q, user %q: %w", domain, user, err)
			}
			list[host][user] = ports
		}
	}
	return list, nil
}

// Reject duplicate domains and usernames instead of silently replacing a rule.
// UnmarshalJSON receives one syntactically valid JSON value.
type ruleObject map[string]json.RawMessage

func (o *ruleObject) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return errors.New("expected a JSON object")
	}
	*o = make(ruleObject)
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		name := key.(string)
		if _, exists := (*o)[name]; exists {
			return fmt.Errorf("duplicate key %q", name)
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		(*o)[name] = raw
	}
	return nil
}

func parsePorts(raw json.RawMessage) (allowedPorts, error) {
	var wildcard string
	if raw[0] == '"' && json.Unmarshal(raw, &wildcard) == nil && wildcard == "*" {
		return allowedPorts{all: true}, nil
	}
	var numbers []uint16
	if err := json.Unmarshal(raw, &numbers); err != nil || numbers == nil {
		return allowedPorts{}, errors.New(`expected an array of ports (1–65535) or "*"`)
	}
	ports := make(map[uint16]bool, len(numbers))
	for _, n := range numbers {
		if n == 0 {
			return allowedPorts{}, errors.New("expected a port between 1 and 65535")
		}
		ports[n] = true
	}
	return allowedPorts{ports: ports}, nil
}

func (p *policy) allowsDestination(user, host, port string) bool {
	ports := p.allowList[normalizeHost(host)][user]
	n, _ := strconv.Atoi(port) // Already validated by serveHTTP.
	return ports.all || ports.ports[uint16(n)]
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}
