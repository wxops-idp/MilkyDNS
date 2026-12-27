package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/crossplane/function-sdk-go/errors"
)

// What this cluster knows of a peer, ADR-008.
const (
	available   = "Available"
	unavailable = "Unavailable"
	noGateway   = "NoGateway"

	enough = 2 // failures in a row, before a peer that was available is not
)

// Peer is one other cluster, as seen from here.
type Peer struct {
	Name     string
	State    string
	Reason   string
	Since    string // when the state last changed
	Failures int    // in a row, counted up to enough
}

// checkPeers calls the gateway of every other member, all at once. problem says why this cluster can call nobody, if so.
func checkPeers(ctx context.Context, id *Identity, problem, cluster, port string, f File, before map[string]Peer, now time.Time) []Peer {
	timeout, err := time.ParseDuration(f.HealthCheck.Timeout)
	if err != nil {
		timeout = 2 * time.Second
	}
	out := []Peer{}
	for _, c := range f.Clusters {
		if c.Name != cluster {
			out = append(out, Peer{Name: c.Name, State: noGateway})
		}
	}
	var wg sync.WaitGroup
	i := 0
	for _, c := range f.Clusters {
		if c.Name == cluster {
			continue
		}
		p := &out[i]
		i++
		if c.Address == "" {
			continue
		}
		wg.Go(func() {
			why := problem
			if why == "" {
				why = call(ctx, *id, "gw."+c.Name+"."+f.Zone, net.JoinHostPort(c.Address, port), timeout)
			}
			*p = next(before[c.Name], c.Name, why)
		})
	}
	wg.Wait()
	for i := range out {
		p, last := &out[i], before[out[i].Name]
		p.Since = last.Since
		if p.State != last.State || last.Since == "" {
			p.Since = now.UTC().Format(time.RFC3339)
		}
	}
	return out
}

// next is a peer's state after one more call: a single failure does not take an available peer away.
func next(last Peer, name, why string) Peer {
	if why == "" {
		return Peer{Name: name, State: available}
	}
	p := Peer{Name: name, State: unavailable, Reason: why, Failures: min(last.Failures+1, enough)}
	if last.State == available && p.Failures < enough {
		p.State = available
	}
	return p
}

// call says why a gateway cannot be used, or "". Any HTTP answer is a good one: to give it, the peer was reachable, proved its name, and
// accepted this cluster's certificate.
func call(ctx context.Context, id Identity, host, address string, timeout time.Duration) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
	if err != nil {
		return err.Error()
	}
	rsp, err := id.client(address, host, timeout).Do(req)
	if err == nil {
		_ = rsp.Body.Close()
		return ""
	}
	var (
		theirs  *tls.CertificateVerificationError
		name    x509.HostnameError
		timeOut net.Error
	)
	switch {
	case errors.As(err, &theirs), errors.As(err, &name):
		return "its certificate is wrong: " + plain(err)
	case strings.Contains(err.Error(), "remote error: tls:"):
		return "it refuses this cluster's certificate: " + plain(err)
	case errors.As(err, &timeOut) && timeOut.Timeout():
		return fmt.Sprintf("no answer within %s", timeout)
	}
	return "no connection: " + plain(err)
}

var ephemeral = regexp.MustCompile(`\S+->\S+: |Get "[^"]*": `)

// plain is an error without what differs from one call to the next: a status that always changes would never let Crossplane rest.
func plain(err error) string { return ephemeral.ReplaceAllString(err.Error(), "") }
