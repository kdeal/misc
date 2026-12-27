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

// Username (empty for anonymous access) -> domain -> ports.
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
	if !authenticated {
		domains, err := parseDomains(data)
		if err != nil {
			return nil, err
		}
		return allowList{"": domains}, nil
	}
	var users ruleObject
	if err := json.Unmarshal(data, &users); err != nil {
		return nil, err
	}
	list := make(allowList, len(users))
	for user, raw := range users {
		if !validUsername(user) {
			return nil, errors.New("invalid username")
		}
		domains, err := parseDomains(raw)
		if err != nil {
			return nil, fmt.Errorf("domains for %q: %w", user, err)
		}
		list[user] = domains
	}
	return list, nil
}

func parseDomains(data []byte) (map[string]allowedPorts, error) {
	var domains ruleObject
	if err := json.Unmarshal(data, &domains); err != nil {
		return nil, err
	}
	rules := make(map[string]allowedPorts, len(domains))
	for domain, raw := range domains {
		if !allowedHost(domain) {
			return nil, fmt.Errorf("invalid domain %q", domain)
		}
		host := normalizeHost(domain)
		if _, exists := rules[host]; exists {
			return nil, fmt.Errorf("duplicate domain %q", domain)
		}
		ports, err := parsePorts(raw)
		if err != nil {
			return nil, fmt.Errorf("domain %q: %w", domain, err)
		}
		rules[host] = ports
	}
	return rules, nil
}

// Reject duplicate keys at every level instead of silently replacing a rule.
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
	var rule ruleObject
	if err := json.Unmarshal(raw, &rule); err != nil {
		return allowedPorts{}, err
	}
	if len(rule) != 1 || (rule["ports"] == nil && rule["all"] == nil) {
		return allowedPorts{}, errors.New(`expected exactly one of "ports" or "all"`)
	}
	if all, ok := rule["all"]; ok {
		if string(all) != "true" {
			return allowedPorts{}, errors.New(`"all" must be true`)
		}
		return allowedPorts{all: true}, nil
	}
	var numbers []uint16
	if err := json.Unmarshal(rule["ports"], &numbers); err != nil || numbers == nil {
		return allowedPorts{}, errors.New(`"ports" must be an array of integers from 1 to 65535`)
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
	ports := p.allowList[user][normalizeHost(host)]
	n, _ := strconv.Atoi(port) // Already validated by serveHTTP.
	return ports.all || ports.ports[uint16(n)]
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}
