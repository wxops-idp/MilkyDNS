package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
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
)

// This file is the same in fn-cluster and fn-export, and a test holds them together.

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
	return newAuthorityFor(t, 24*365*time.Hour)
}

// newAuthorityFor makes one with a life counted from an hour ago.
func newAuthorityFor(t *testing.T, life time.Duration) authority {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return authorityWith(t, key, life)
}

// authorityWith makes one with a given key: a renewal, if another authority has it too.
func authorityWith(t *testing.T, key *ecdsa.PrivateKey, life time.Duration) authority {
	t.Helper()
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fleet"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(-time.Hour).Add(life),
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
