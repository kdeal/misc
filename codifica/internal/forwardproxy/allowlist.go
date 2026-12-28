package forwardproxy

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type domainRule struct {
	All   *bool    `json:"all"`
	Ports []uint16 `json:"ports"`
}

type allowedPorts struct {
	all   bool
	ports map[uint16]bool
}

type destinations map[string]allowedPorts

func compileDomains(domains map[string]domainRule) (destinations, error) {
	if domains == nil {
		return nil, errors.New("missing allowList")
	}
	rules := make(destinations, len(domains))
	for domain, rule := range domains {
		if !allowedHost(domain) {
			return nil, fmt.Errorf("invalid domain %q", domain)
		}
		host := normalizeHost(domain)
		if _, exists := rules[host]; exists {
			return nil, fmt.Errorf("duplicate domain %q", domain)
		}
		if (rule.All == nil) == (rule.Ports == nil) {
			return nil, fmt.Errorf("%q requires exactly one of ports or all", domain)
		}
		if rule.All != nil {
			if !*rule.All {
				return nil, fmt.Errorf("%q requires all to be true", domain)
			}
			rules[host] = allowedPorts{all: true}
			continue
		}
		ports := make(map[uint16]bool, len(rule.Ports))
		for _, port := range rule.Ports {
			if port == 0 {
				return nil, fmt.Errorf("invalid port for %q", domain)
			}
			ports[port] = true
		}
		rules[host] = allowedPorts{ports: ports}
	}
	return rules, nil
}

func (p *policy) allowsDestination(user, host, port string) bool {
	ports := p.allowList[user][normalizeHost(host)]
	n, _ := strconv.Atoi(port) // Already validated by serveHTTP.
	return ports.all || ports.ports[uint16(n)]
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}
