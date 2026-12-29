package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/crossplane/function-sdk-go/errors"
)

// This file is the same in fn-cluster and fn-export, and a test holds them together: each function is built on its own.

// Identity is this cluster's certificate, and whom it trusts.
type Identity struct {
	Certificate tls.Certificate
	CA          *x509.CertPool
	TrustDomain string
	Expires     time.Time
	ExpiresSoon bool
	SignedBy    string // the CA that signed it: the fleet CA, or one under it
	Root        string // the fingerprint of the fleet CA it leads to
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
	id.Certificate, id.Expires, id.SignedBy = pair, leaf.NotAfter, leaf.Issuer.CommonName
	id.ExpiresSoon = soonOver(leaf, now, 30*24*time.Hour)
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
	chains, err := leaf.Verify(x509.VerifyOptions{Roots: id.CA, Intermediates: between, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	if err != nil {
		return id, errors.Wrap(err, "the fleet CA did not sign this certificate")
	}
	// A renewed fleet CA has the same key as the old one: while both are trusted, the certificate leads to both, and the one that lasts longer counts.
	root := chains[0][len(chains[0])-1]
	for _, c := range chains {
		if last := c[len(c)-1]; last.NotAfter.After(root.NotAfter) {
			root = last
		}
	}
	id.Root = fingerprint(root)
	return id, nil
}

// soonOver warns when a quarter of a certificate's life is left, or a fixed time if that is less. Automation renews when a third is left, so a warning
// means that it did not.
func soonOver(c *x509.Certificate, now time.Time, atMost time.Duration) bool {
	return c.NotAfter.Sub(now) < min(c.NotAfter.Sub(c.NotBefore)/4, atMost)
}

// fingerprint tells certificates apart that have the same name: the start of the SHA-256 that `openssl x509 -fingerprint -sha256` shows.
func fingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	return strings.ToUpper(hex.EncodeToString(sum[:8]))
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

var ephemeral = regexp.MustCompile(`\S+->\S+: |Get "[^"]*": `)

// plain is an error without what differs from one call to the next: a status that always changes would never let Crossplane rest.
func plain(err error) string { return ephemeral.ReplaceAllString(err.Error(), "") }
