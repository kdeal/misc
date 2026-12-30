package main

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
)

type recordSet map[string]bool
type records map[string]recordSet

func (s recordSet) difference(other recordSet) []string {
	values := []string{}
	for value := range s {
		if !other[value] {
			values = append(values, value)
		}
	}
	slices.Sort(values)
	return values
}

func syncDNS(p *api, password string, desired records, dryRun bool) (err error) {
	u, err := url.Parse(p.base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid PIHOLE_BASE_URL")
	}
	if password != "" && u.Scheme != "https" {
		return errors.New("PIHOLE_BASE_URL must use HTTPS when a password is configured")
	}
	var login struct {
		Session struct {
			Valid bool
			SID   string
		}
	}
	if err := p.request("POST", "/api/auth", map[string]string{"password": password}, &login); err != nil {
		return err
	}
	if !login.Session.Valid || (password != "" && login.Session.SID == "") {
		return errors.New("Pi-hole authentication failed")
	}
	if login.Session.SID != "" {
		p.headers.Set("X-FTL-SID", login.Session.SID)
		defer func() {
			err = errors.Join(err, p.request("DELETE", "/api/auth", nil, nil))
			p.headers.Del("X-FTL-SID")
		}()
	}

	// Read both lists before writing. A missing field is not an empty list.
	keys := []string{"hosts", "cnameRecords"}
	current := records{}
	for _, key := range keys {
		var response struct {
			Config struct{ DNS map[string][]string }
		}
		if err := p.request("GET", "/api/config/"+url.PathEscape("dns/"+key), nil, &response); err != nil {
			return err
		}
		values := response.Config.DNS[key]
		if values == nil {
			return fmt.Errorf("Pi-hole response missing dns/%s", key)
		}
		current[key] = recordSet{}
		for _, v := range values {
			current[key][v] = true
		}
	}
	for _, key := range keys {
		if err := syncList(p, key, current[key], desired[key], dryRun); err != nil {
			return err
		}
	}
	return nil
}

func syncList(p *api, key string, current, desired recordSet, dryRun bool) error {
	element := "dns/" + key
	add, remove := desired.difference(current), current.difference(desired)
	fmt.Printf("%s: %d in Pi-hole, %d desired", element, len(current), len(desired))
	if len(add)+len(remove) == 0 {
		fmt.Println(", no changes needed")
		return nil
	}
	fmt.Printf(", %d to add, %d to remove\n", len(add), len(remove))
	changes := []struct {
		values                  []string
		method, action, preview string
	}{
		{add, "PUT", "Adding", "Would add"},
		{remove, "DELETE", "Removing", "Would remove"},
	}
	for _, change := range changes {
		action := change.action
		if dryRun {
			action = change.preview
		}
		for _, value := range change.values {
			fmt.Printf("%s %s: %s\n", action, element, value)
			if !dryRun && key == "hosts" {
				path := "/api/config/" + url.PathEscape(element) + "/" + url.PathEscape(value)
				if err := p.request(change.method, path, nil, nil); err != nil {
					return err
				}
			}
		}
	}
	// Replace CNAMEs together so a changed alias never has two targets.
	if !dryRun && key == "cnameRecords" {
		payload := map[string]any{"config": map[string]any{"dns": map[string][]string{key: desired.difference(nil)}}}
		return p.request("PATCH", "/api/config", payload, nil)
	}
	return nil
}
