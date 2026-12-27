package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"regexp"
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

var ephemeral = regexp.MustCompile(`\S+->\S+: |Get "[^"]*": `)

// plain is an error without what differs from one call to the next: a status that always changes would never let Crossplane rest.
func plain(err error) string { return ephemeral.ReplaceAllString(err.Error(), "") }
