//go:build e2e

// Helpers for the end-to-end tests, which run against the control plane of `make run`, after `make e2e-setup`.
package tests

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// setup is where `make e2e-setup` leaves the certificates, the peer's kubeconfig and both addresses.
const setup = "../_output/e2e"

// TestMain points every kubectl at the hub of the set-up: never at the current context, which may be a real cluster.
func TestMain(m *testing.M) {
	hub, err := filepath.Abs(filepath.Join(setup, "hub.kubeconfig"))
	if err == nil {
		_, err = os.Stat(hub)
	}
	if err == nil {
		err = os.Setenv("KUBECONFIG", hub)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "no test clusters: make e2e-basic-setup, or make e2e-setup, first:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// two says whether `make e2e-setup` made the second cluster, gpu. With `make e2e-basic-setup` there is only the hub, which is also cluster a: gpu is on the
// list then, but nobody is there, and a test calls with gpu's certificate itself.
func two() bool {
	_, err := os.Stat(filepath.Join(setup, "gpu.kubeconfig"))
	return err == nil
}

func needsTwoClusters(t *testing.T) {
	t.Helper()
	if !two() {
		t.Skip("needs two clusters: make e2e-setup")
	}
}

// gpuAddress is gpu's gateway; with one cluster it is a's own, which cannot prove gpu's name.
func gpuAddress(t *testing.T) string {
	t.Helper()
	if two() {
		return read(t, "gpu.address")
	}
	return read(t, "hub.address")
}

// kubectl runs kubectl against the hub and fails the test on an error.
func kubectl(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("kubectl", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// apply applies a manifest to the control plane, and deletes it when the test ends.
func apply(t *testing.T, manifest string) {
	t.Helper()
	pipe := func(args ...string) error {
		cmd := exec.Command("kubectl", args...)
		cmd.Stdin = strings.NewReader(manifest)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("kubectl %s: %s", strings.Join(args, " "), out)
		}
		return err
	}
	if err := pipe("apply", "-f", "-"); err != nil {
		t.Fatal(err)
	}
	// One of our kinds is gone only once everything it composed is: the next test creates the same objects.
	cascade := "--cascade=background"
	if strings.Contains(manifest, "wxops.cloud/") {
		cascade = "--cascade=foreground"
	}
	t.Cleanup(func() {
		if err := pipe("delete", "--ignore-not-found", cascade, "--timeout=90s", "-f", "-"); err != nil {
			t.Errorf("cannot clean up, the next test may fail: %v", err)
		}
	})
}

// eventually asks until the answer is the one wanted.
func eventually(t *testing.T, within time.Duration, want string, ask func() string) {
	t.Helper()
	got := ""
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(time.Second) {
		if got = ask(); got == want {
			return
		}
	}
	t.Fatalf("after %s: got %q, want %q", within, got, want)
}

// notServed asks like ask does, and says "not served" for every answer but 200.
func notServed(ask func() string) func() string {
	return func() string {
		if got := ask(); strings.HasPrefix(got, "200") {
			return got
		}
		return "not served"
	}
}

// joinPeer makes gpu a member, from its own cluster. It stays one: when a test's fleet is gone, it works on with the last list, as it should.
func joinPeer(t *testing.T) {
	t.Helper()
	cmd := exec.Command("kubectl", "--kubeconfig", filepath.Join(setup, "gpu.kubeconfig"), "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(xcluster(t, "gpu", "GatewayAPI"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	eventually(t, 3*time.Minute, "True Rendered", func() string { return peerReason(t, "RoutesReady") })
	peer(t, "-n", "demo", "wait", "xserviceexport", "--all", "--for=condition=Protected", "--timeout=2m")
}

// peerReason is a condition of gpu's XCluster: its status and reason. It makes Crossplane look now.
func peerReason(t *testing.T, kind string) string {
	t.Helper()
	if due("gpu") {
		peer(t, "annotate", "xcluster", "gpu", "--overwrite", "test/nudge="+time.Now().Format(time.RFC3339Nano))
	}
	at := ".status.conditions[?(@.type=='" + kind + "')]"
	return peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={"+at+".status}{' '}{"+at+".reason}")
}

// peer runs kubectl against the cluster gpu.
func peer(t *testing.T, args ...string) string {
	t.Helper()
	return kubectl(t, append([]string{"--kubeconfig", filepath.Join(setup, "gpu.kubeconfig")}, args...)...)
}

// nudge makes Crossplane run an XCluster's function now, where the test is not about how long that takes.
func nudge(t *testing.T, name string) {
	t.Helper()
	if due(name) {
		kubectl(t, "annotate", "xcluster", name, "--overwrite", "test/nudge="+time.Now().Format(time.RFC3339Nano))
	}
}

var nudged = map[string]time.Time{}

// due allows a nudge every few seconds: Crossplane throttles an object that changes more than about once a second for long.
func due(name string) bool {
	if time.Since(nudged[name]) < 4*time.Second {
		return false
	}
	nudged[name] = time.Now()
	return true
}

func field(t *testing.T, object, path string) func() string {
	return func() string {
		t.Helper()
		return kubectl(t, append(append([]string{"get"}, strings.Fields(object)...), "-o", "jsonpath={"+path+"}")...)
	}
}

func read(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{setup}, path...)...))
	if err != nil {
		t.Fatalf("make e2e-setup first: %v", err)
	}
	return string(b)
}

// as is an HTTP client with a cluster's certificate, or none for "", that reaches every name at one address.
func as(t *testing.T, certificate, address string) *http.Client {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(read(t, "certs", "fleet.crt")))
	c := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if certificate != "" {
		pair, err := tls.X509KeyPair([]byte(read(t, "certs", certificate+".crt")), []byte(read(t, "certs", certificate+".key")))
		if err != nil {
			t.Fatal(err)
		}
		c.Certificates = []tls.Certificate{pair}
	}
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: c, DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(address, "443"))
		}}}
}

// request asks for one name in TLS, and another in Host.
func request(t *testing.T, url, host string) *http.Request {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Host = host
	return r
}
