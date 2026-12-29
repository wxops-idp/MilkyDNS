package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/crossplane/function-sdk-go/errors"
)

const (
	pullTimeout = 5 * time.Second
	maxFile     = 1 << 20
)

// File is the member list, as fn-fleet writes it: its testdata/fleet.json is the contract between the two.
type File struct {
	Version     int    `json:"version"`
	Revision    string `json:"revision"`
	Zone        string `json:"zone"`
	TrustDomain string `json:"trustDomain"`
	HealthCheck struct {
		Timeout string `json:"timeout"`
	} `json:"healthCheck"`
	Clusters []Member `json:"clusters"`
}

// Member is one cluster of the fleet; without an address it only calls others.
type Member struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

// Pull fetches the list from the hub.
func Pull(ctx context.Context, id Identity, host, address string) (File, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/fleet.json", nil)
	if err != nil {
		return File{}, err
	}
	rsp, err := id.client(address, host, pullTimeout).Do(req)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = rsp.Body.Close() }()
	if rsp.StatusCode != http.StatusOK {
		return File{}, fmt.Errorf("the hub answers %s", rsp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(rsp.Body, maxFile+1))
	if err != nil {
		return File{}, err
	}
	if len(b) > maxFile {
		return File{}, errors.New("the list is larger than 1 MiB")
	}
	return ParseFile(b, host)
}

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,48}[a-z0-9])?$`)

// ParseFile accepts only a list this function can use safely: its names end up in routes and in DNS.
func ParseFile(b []byte, host string) (File, error) {
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return f, errors.Wrap(err, "the list is not valid")
	}
	if f.Version != 1 {
		return f, fmt.Errorf("the list has version %d, this MilkyDNS reads version 1", f.Version)
	}
	if host != "fleet."+f.Zone {
		return f, fmt.Errorf("the list is for zone %q, but the hub is called %s", f.Zone, host)
	}
	if f.Revision == "" || f.TrustDomain == "" {
		return f, errors.New("the list has no revision or no trust domain")
	}
	if _, err := time.ParseDuration(f.HealthCheck.Timeout); err != nil {
		return f, errors.Wrap(err, "the list has no valid health check timeout")
	}
	seen := map[string]bool{}
	for _, c := range f.Clusters {
		if !label.MatchString(c.Name) || c.Name == "fleet" {
			return f, fmt.Errorf("%q is not a cluster name", c.Name)
		}
		if seen[c.Name] {
			return f, fmt.Errorf("cluster %s is listed twice", c.Name)
		}
		seen[c.Name] = true
		if c.Address != "" {
			if _, err := netip.ParseAddr(c.Address); err != nil || strings.Contains(c.Address, "%") {
				return f, fmt.Errorf("the address of cluster %s is not an IP address: %q", c.Name, c.Address)
			}
		}
	}
	return f, nil
}

// Lists reports whether the cluster is a member.
func (f File) Lists(cluster string) bool {
	for _, c := range f.Clusters {
		if c.Name == cluster {
			return true
		}
	}
	return false
}
