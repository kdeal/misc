package forwardproxy

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
)

type allowListEntry struct {
	user, host, port string
}

func loadAllowList(path string, authenticated bool) (map[allowListEntry]struct{}, error) {
	file, err := openAccessFile(path)
	if err != nil {
		return nil, fmt.Errorf("open allow list: %w", err)
	}
	defer file.Close()

	entries := make(map[allowListEntry]struct{})
	scanner := bufio.NewScanner(file)
	line := 0
	for scanner.Scan() {
		line++
		entry := strings.TrimSpace(scanner.Text())
		if entry == "" || strings.HasPrefix(entry, "#") {
			continue
		}
		var user string
		if authenticated {
			// Use the last bracket so usernames can contain spaces and brackets.
			end := strings.LastIndexByte(entry, ']')
			if entry[0] != '[' || end < 2 || end+1 >= len(entry) ||
				(entry[end+1] != ' ' && entry[end+1] != '\t') || !validUsername(entry[1:end]) {
				return nil, fmt.Errorf("allow list %q line %d: expected [username] hostname:ports", path, line)
			}
			user = entry[1:end]
			entry = strings.TrimSpace(entry[end+1:])
		}
		host, ports, err := net.SplitHostPort(entry)
		if err != nil || !allowedHost(host) {
			return nil, fmt.Errorf("allow list %q line %d: invalid destination %q (expected hostname:ports)", path, line, entry)
		}
		if ports == "*" {
			entries[allowListKey(user, host, "*")] = struct{}{}
			continue
		}
		for _, port := range strings.Split(ports, ",") {
			if !validPort(port) {
				return nil, fmt.Errorf("allow list %q line %d: invalid port %q", path, line, port)
			}
			entries[allowListKey(user, host, port)] = struct{}{}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read allow list %q: %w", path, err)
	}
	return entries, nil
}

// allowListKey is called only with * or a validated port.
func allowListKey(user, host, port string) allowListEntry {
	if port != "*" {
		n, _ := strconv.Atoi(port)
		port = strconv.Itoa(n)
	}
	return allowListEntry{user, normalizeHost(host), port}
}

func (p *policy) allowsDestination(user, host, port string) bool {
	_, anyPort := p.allowList[allowListKey(user, host, "*")]
	_, exactPort := p.allowList[allowListKey(user, host, port)]
	return anyPort || exactPort
}

func normalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(host, "."))
}
