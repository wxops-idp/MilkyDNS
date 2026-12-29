package callercheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func call(t *testing.T, allowed []string, verified bool, header string, ids ...string) (int, string) {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h, err := New(context.Background(), next, &Config{TrustDomain: "wxops.internal", AllowedClusters: allowed}, "test")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if header != "" {
		req.Header.Set("X-Forwarded-Tls-Client-Cert-Info", header)
	}
	if ids != nil {
		cert := &x509.Certificate{}
		for _, id := range ids {
			u, _ := url.Parse(id)
			cert.URIs = append(cert.URIs, u)
		}
		req.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
		if verified {
			req.TLS.VerifiedChains = [][]*x509.Certificate{{cert}}
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Header().Get(Refused)
}

func TestCallerCheck(t *testing.T) {
	const a, b = "spiffe://wxops.internal/cluster/a", "spiffe://wxops.internal/cluster/b"
	for name, tc := range map[string]struct {
		allowed  []string
		verified bool
		header   string
		ids      []string
		want     int
	}{
		"an allowed cluster gets in":                  {[]string{"a"}, true, "", []string{a}, 200},
		"a cluster that is not allowed is refused":    {[]string{"a"}, true, "", []string{b}, 403},
		"nobody gets in when no cluster is allowed":   {nil, true, "", []string{a}, 403},
		"no certificate is refused":                   {[]string{"a"}, false, "", nil, 403},
		"an unverified certificate is refused":        {[]string{"a"}, false, "", []string{a}, 403},
		"a forged certificate header is ignored":      {[]string{"a"}, true, `URI="` + a + `"`, []string{b}, 403},
		"a certificate with two names is refused":     {[]string{"a"}, true, "", []string{a, b}, 403},
		"another trust domain is refused":             {[]string{"a"}, true, "", []string{"spiffe://evil.internal/cluster/a"}, 403},
		"a longer path is not mistaken for a cluster": {[]string{"a"}, true, "", []string{a + "/ns/x"}, 403},
	} {
		t.Run(name, func(t *testing.T) {
			got, refused := call(t, tc.allowed, tc.verified, tc.header, tc.ids...)
			if got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
			if (refused == "caller-check") != (tc.want == http.StatusForbidden) {
				t.Errorf("a %d says %s: %q", got, Refused, refused)
			}
		})
	}
}

func TestInvalidConfigurationIsRejected(t *testing.T) {
	for name, c := range map[string]*Config{
		"no trust domain":             {AllowedClusters: []string{"a"}},
		"a wildcard is not a name":    {TrustDomain: "wxops.internal", AllowedClusters: []string{"*"}},
		"an empty name is not a name": {TrustDomain: "wxops.internal", AllowedClusters: []string{""}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(context.Background(), nil, c, "test"); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
