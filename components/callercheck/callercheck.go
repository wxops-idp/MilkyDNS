// Package callercheck is a Traefik middleware: it lets a request in only when the verified client certificate names an allowed cluster.
package callercheck

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// Refused marks an answer that comes from here, not from the service behind.
const Refused = "X-Milkydns-Refused"

// Config is the middleware's configuration.
type Config struct {
	TrustDomain     string   `json:"trustDomain,omitempty"`
	AllowedClusters []string `json:"allowedClusters,omitempty"`
}

// CreateConfig returns the default configuration, which allows nobody.
func CreateConfig() *Config { return &Config{} }

type callerCheck struct {
	next    http.Handler
	prefix  string
	allowed map[string]bool
}

// New builds the middleware.
func New(_ context.Context, next http.Handler, config *Config, _ string) (http.Handler, error) {
	if config.TrustDomain == "" {
		return nil, errors.New("trustDomain is required")
	}
	allowed := map[string]bool{}
	for _, c := range config.AllowedClusters {
		if c == "" || strings.ContainsAny(c, "/*") {
			return nil, errors.New("allowedClusters: not a cluster name: " + c)
		}
		allowed[c] = true
	}
	return &callerCheck{next: next, prefix: "spiffe://" + config.TrustDomain + "/cluster/", allowed: allowed}, nil
}

func (c *callerCheck) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	if !c.allowed[c.caller(req)] {
		rw.Header().Set(Refused, "caller-check")
		http.Error(rw, "this cluster may not call this service", http.StatusForbidden)
		return
	}
	c.next.ServeHTTP(rw, req)
}

// caller is the cluster named by the certificate Traefik verified in the TLS handshake, or "" — never a header.
func (c *callerCheck) caller(req *http.Request) string {
	if req.TLS == nil || len(req.TLS.VerifiedChains) == 0 || len(req.TLS.PeerCertificates) == 0 {
		return ""
	}
	uris := req.TLS.PeerCertificates[0].URIs
	if len(uris) != 1 {
		return ""
	}
	id := uris[0].String()
	if !strings.HasPrefix(id, c.prefix) {
		return ""
	}
	return strings.TrimPrefix(id, c.prefix)
}
