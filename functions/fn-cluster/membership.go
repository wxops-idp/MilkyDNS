package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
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

// Identity is this cluster's certificate, and whom it trusts.
type Identity struct {
	Certificate tls.Certificate
	CA          *x509.CertPool
	TrustDomain string
	Expires     time.Time
	ExpiresSoon bool
}

// NewIdentity reads the certificate and refuses one that would not work: another cluster's, another CA's, or an expired one.
func NewIdentity(cluster string, crt, key, ca []byte, now time.Time) (Identity, error) {
	id := Identity{CA: x509.NewCertPool()}
	if !id.CA.AppendCertsFromPEM(ca) {
		return id, errors.New("the fleet CA is not a certificate")
	}
	pair, err := tls.X509KeyPair(crt, key)
	if err != nil {
		return id, errors.Wrap(err, "cannot read the certificate and its key")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return id, errors.Wrap(err, "cannot read the certificate")
	}
	id.Certificate, id.Expires = pair, leaf.NotAfter
	id.ExpiresSoon = leaf.NotAfter.Sub(now) < min(leaf.NotAfter.Sub(leaf.NotBefore)/3, 30*24*time.Hour)
	if now.After(leaf.NotAfter) {
		return id, fmt.Errorf("the certificate expired on %s: sign a new one", leaf.NotAfter.UTC().Format(time.RFC3339))
	}
	if len(leaf.URIs) != 1 {
		return id, fmt.Errorf("the certificate has %d URI names, it must have one: spiffe://<trust domain>/cluster/%s", len(leaf.URIs), cluster)
	}
	u := leaf.URIs[0]
	if u.Scheme != "spiffe" || u.Host == "" || u.Path != "/cluster/"+cluster {
		return id, fmt.Errorf("the certificate is for %s, not for cluster %s", u, cluster)
	}
	id.TrustDomain = u.Host
	between := x509.NewCertPool()
	for _, der := range pair.Certificate[1:] {
		if c, err := x509.ParseCertificate(der); err == nil {
			between.AddCert(c)
		}
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: id.CA, Intermediates: between, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return id, errors.Wrap(err, "the fleet CA did not sign this certificate")
	}
	return id, nil
}

// client calls one address, whatever the name, and accepts only a certificate for that name signed by the fleet CA.
func (id Identity) client(address, host string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig:   &tls.Config{Certificates: []tls.Certificate{id.Certificate}, RootCAs: id.CA, ServerName: host, MinVersion: tls.VersionTLS12},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, address)
			},
		},
	}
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

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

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
