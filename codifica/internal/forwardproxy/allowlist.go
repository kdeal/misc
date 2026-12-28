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

type allowListConfig map[string]map[string]domainRule

type domainRule struct {
	All   ruleField[bool]     `json:"all"`
	Ports ruleField[[]uint16] `json:"ports"`
}

// An omitted field is valid, but an explicit null must not be treated as
// missing when checking that a rule specifies exactly one field.
type ruleField[T any] struct {
	present bool
	value   T
}

func (f *ruleField[T]) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return errors.New("allow-list fields cannot be null")
	}
	// Repeated keys must replace the previous value, including slice elements.
	*f = ruleField[T]{present: true}
	return json.Unmarshal(data, &f.value)
}

// Username -> normalized domain -> allowed ports for request-time lookups.
type allowList map[string]map[string]allowedPorts

type allowedPorts struct {
	all   bool
	ports map[uint16]bool
}

func loadAllowList(path string) (allowList, error) {
	file, err := openAccessFile(path)
	if err != nil {
		return nil, fmt.Errorf("open allow list: %w", err)
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read allow list %q: %w", path, err)
	}
	list, err := parseAllowList(data)
	if err != nil {
		return nil, fmt.Errorf("allow list %q: %w", path, err)
	}
	return list, nil
}

func parseAllowList(data []byte) (allowList, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("expected UTF-8 JSON")
	}
	var config allowListConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&config); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after allow list")
	}
	return config.compile()
}

func (config allowListConfig) compile() (allowList, error) {
	if config == nil {
		return nil, errors.New("expected a JSON object for users")
	}
	list := make(allowList, len(config))
	for user, domains := range config {
		if !validServiceAccount(user) {
			return nil, errors.New("expected system:serviceaccount:<namespace>:<name>")
		}
		if domains == nil {
			return nil, fmt.Errorf("expected a domain map for %q", user)
		}
		rules := make(map[string]allowedPorts, len(domains))
		for domain, rule := range domains {
			if !allowedHost(domain) {
				return nil, fmt.Errorf("invalid domain %q for %q", domain, user)
			}
			host := normalizeHost(domain)
			if _, exists := rules[host]; exists {
				return nil, fmt.Errorf("duplicate domain %q for %q", domain, user)
			}
			ports, err := rule.compile()
			if err != nil {
				return nil, fmt.Errorf("user %q, domain %q: %w", user, domain, err)
			}
			rules[host] = ports
		}
		list[user] = rules
	}
	return list, nil
}

func (rule domainRule) compile() (allowedPorts, error) {
	if rule.All.present == rule.Ports.present {
		return allowedPorts{}, errors.New(`expected exactly one of "ports" or "all"`)
	}
	if rule.All.present {
		if !rule.All.value {
			return allowedPorts{}, errors.New(`"all" must be true`)
		}
		return allowedPorts{all: true}, nil
	}
	numbers := rule.Ports.value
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
