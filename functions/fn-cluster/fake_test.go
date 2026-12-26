package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

var now = time.Now()

// authority is a certificate authority made for one test.
type authority struct {
	t    *testing.T
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  []byte
}

func newAuthority(t *testing.T) authority {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fleet"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * 365 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return authority{t: t, cert: cert, key: key, pem: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

// sign makes a certificate and its key: for one SPIFFE name, some DNS names, and a life from an hour ago.
func (a authority) sign(id string, life time.Duration, dns ...string) (crt, key []byte) {
	a.t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(-time.Hour).Add(life), DNSNames: dns,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}}
	if id != "" {
		u, _ := url.Parse(id)
		tpl.URIs = []*url.URL{u}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, a.cert, &k.PublicKey, a.key)
	if err != nil {
		a.t.Fatal(err)
	}
	b, _ := x509.MarshalECPrivateKey(k)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: b})
}

const year = 365 * 24 * time.Hour

// gateway is a TLS server on 127.0.0.1 that proves the names given and asks for a certificate of the authority. It returns its port.
func (a authority) gateway(h http.Handler, dns ...string) string {
	a.t.Helper()
	return a.gatewayAt("127.0.0.1:0", a, h, dns...)
}

// gatewayAt is the same at a given address, and may ask for a certificate of another authority than its own.
func (a authority) gatewayAt(address string, asks authority, h http.Handler, dns ...string) string {
	a.t.Helper()
	l, err := net.Listen("tcp", address)
	if err != nil {
		a.t.Fatal(err)
	}
	crt, key := a.sign("", year, dns...)
	pair, err := tls.X509KeyPair(crt, key)
	if err != nil {
		a.t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(asks.cert)
	s := httptest.NewUnstartedServer(h)
	_ = s.Listener.Close()
	s.Listener = l
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS12}
	s.StartTLS()
	a.t.Cleanup(s.Close)
	_, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	return port
}

func serve(list string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/fleet.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, list)
	})
}

// scene is what the function sees: the XCluster, its certificate, the fleet CA and where the hub listens.
type scene struct {
	xr       string
	crt, key []byte
	ca       []byte
	port     string

	noTraefik bool
	observed  map[string]string
}

const (
	service = `{"apiVersion":"v1","kind":"Service","metadata":{"name":"traefik","namespace":"edge"},"spec":{"clusterIP":"10.96.0.7","selector":{"app":"traefik"},
  "ports":[{"name":"web","port":80,"targetPort":"web","protocol":"TCP"},{"name":"websecure","port":443,"targetPort":"websecure","protocol":"TCP"}]}}`
	endpoints = `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSlice","metadata":{"name":"traefik-x","namespace":"edge"},
  "ports":[{"name":"web","port":8000},{"name":"websecure","port":8443}]}`
)

func (s scene) run(t *testing.T) *fnv1.RunFunctionResponse {
	t.Helper()
	req := &fnv1.RunFunctionRequest{
		Observed:          &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(s.xr)}},
		Desired:           &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(s.xr)}},
		RequiredResources: map[string]*fnv1.Resources{caKey: {}},
		Credentials:       map[string]*fnv1.Credentials{},
	}
	if !s.noTraefik {
		req.RequiredResources[serviceKey] = &fnv1.Resources{Items: []*fnv1.Resource{{Resource: resource.MustStructJSON(service)}}}
		req.RequiredResources[slicesKey] = &fnv1.Resources{Items: []*fnv1.Resource{{Resource: resource.MustStructJSON(endpoints)}}}
	}
	req.Observed.Resources = map[string]*fnv1.Resource{}
	for n, o := range s.observed {
		req.Observed.Resources[n] = &fnv1.Resource{Resource: resource.MustStructJSON(o)}
	}
	if s.ca != nil {
		b, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "data": map[string]string{"ca.crt": string(s.ca)}})
		cm := resource.MustStructJSON(string(b))
		req.RequiredResources[caKey].Items = []*fnv1.Resource{{Resource: cm}}
	}
	if s.crt != nil {
		req.Credentials[tlsCredential] = &fnv1.Credentials{Source: &fnv1.Credentials_CredentialData{CredentialData: &fnv1.CredentialData{
			Data: map[string][]byte{"tls.crt": s.crt, "tls.key": s.key}}}}
	}
	f := &Function{log: logging.NewNopLogger(), now: func() time.Time { return now }, port: s.port}
	rsp, err := f.RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rsp.GetResults() {
		if r.GetSeverity() == fnv1.Severity_SEVERITY_FATAL {
			t.Fatalf("fatal: %s", r.GetMessage())
		}
	}
	return rsp
}
