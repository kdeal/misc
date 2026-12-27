package forwardproxy

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
)

func loadAllowList(path string) (map[string]struct{}, error) {
	file, err := openAccessFile(path)
	if err != nil {
		return nil, fmt.Errorf("open allow list: %w", err)
	}
	defer file.Close()

	hosts := make(map[string]struct{})
	scanner := bufio.NewScanner(file)
	line := 0
	for scanner.Scan() {
		line++
		host := strings.TrimSpace(scanner.Text())
		if host == "" || strings.HasPrefix(host, "#") {
			continue
		}
		entry := host
		host, ports, err := net.SplitHostPort(entry)
		if err != nil || !allowedHost(host) {
			return nil, fmt.Errorf("allow list %q line %d: invalid destination %q (expected hostname:ports)", path, line, entry)
		}
		if ports == "*" {
			hosts[allowListKey(host, "*")] = struct{}{}
			continue
		}
		for _, port := range strings.Split(ports, ",") {
			if !validPort(port) {
				return nil, fmt.Errorf("allow list %q line %d: invalid port %q", path, line, port)
			}
			hosts[allowListKey(host, port)] = struct{}{}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read allow list %q: %w", path, err)
	}
	return hosts, nil
}

// allowListKey is called only with * or a validated port.
func allowListKey(host, port string) string {
	if port == "*" {
		return net.JoinHostPort(normalizeHost(host), "*")
	}
	n, _ := strconv.Atoi(port)
	return net.JoinHostPort(normalizeHost(host), strconv.Itoa(n))
}

func (p *policy) allowsDestination(host, port string) bool {
	_, anyPort := p.allowList[allowListKey(host, "*")]
	_, exactPort := p.allowList[allowListKey(host, port)]
	return anyPort || exactPort
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}
