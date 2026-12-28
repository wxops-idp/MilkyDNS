//go:build e2e

package tests

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// pair is a certificate and its key, in PEM.
type pair struct{ crt, key []byte }

// fleetCA is the one of the set-up, with its key.
func fleetCA(t *testing.T) pair {
	return pair{[]byte(read(t, "certs", "fleet.crt")), []byte(read(t, "certs", "fleet.key"))}
}

// newFleetCA makes another one.
func newFleetCA(t *testing.T, name string) pair {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return inPEM(der, key)
}

// sign makes a cluster's certificate as ADR-007 describes it, valid from one time to another.
func (ca pair) sign(t *testing.T, cluster string, from, to time.Time) pair {
	t.Helper()
	issuer, err := tls.X509KeyPair(ca.crt, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := x509.ParseCertificate(issuer.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	id, _ := url.Parse("spiffe://wxops.internal/cluster/" + cluster)
	names := []string{"gw." + cluster + ".wxops.internal"}
	if cluster == "a" {
		names = append(names, "fleet.wxops.internal") // the hub
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: cluster}, NotBefore: from, NotAfter: to, URIs: []*url.URL{id}, DNSNames: names,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, parent, &key.PublicKey, issuer.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return inPEM(der, key)
}

// byHand signs one for a month.
func (ca pair) byHand(t *testing.T, cluster string) pair {
	return ca.sign(t, cluster, time.Now().Add(-time.Minute), time.Now().Add(30*24*time.Hour))
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	return n
}

func inPEM(der []byte, key *ecdsa.PrivateKey) pair {
	b, _ := x509.MarshalECPrivateKey(key)
	return pair{pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: b})}
}

// in runs kubectl in one of the two clusters: kubectl for a, peer for gpu.
type in func(t *testing.T, args ...string) string

func at(cluster string) in {
	if cluster == "gpu" {
		return peer
	}
	return kubectl
}

// store makes a certificate this cluster's own, as an administrator does.
func store(t *testing.T, cluster string, p pair) {
	t.Helper()
	at(cluster)(t, "-n", "milkydns-system", "patch", "secret", "milkydns-cluster-tls", "--type=merge", "-p",
		`{"data":{"tls.crt":"`+base64.StdEncoding.EncodeToString(p.crt)+`","tls.key":"`+base64.StdEncoding.EncodeToString(p.key)+`"}}`)
}

// trust sets the fleet CAs that a cluster trusts.
func trust(t *testing.T, cluster string, cas ...pair) {
	t.Helper()
	var bundle []byte
	for _, ca := range cas {
		bundle = append(bundle, ca.crt...)
	}
	at(cluster)(t, "-n", "milkydns-system", "patch", "configmap", "milkydns-fleet-ca", "--type=merge", "-p", fmt.Sprintf(`{"data":{"ca.crt":%q}}`, bundle))
}

// restore puts both clusters back to the certificates of the set-up when the test ends.
func restore(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		for _, c := range []string{"a", "gpu"} {
			trust(t, c, fleetCA(t))
			store(t, c, pair{[]byte(read(t, "certs", c+".crt")), []byte(read(t, "certs", c+".key"))})
		}
	})
}

// about is a condition of a cluster's XCluster: its status and reason. It makes Crossplane look now.
func about(t *testing.T, cluster, kind string) func() string {
	return func() string {
		t.Helper()
		if due(cluster) {
			at(cluster)(t, "annotate", "xcluster", cluster, "--overwrite", "test/nudge="+time.Now().Format(time.RFC3339Nano))
		}
		c := ".status.conditions[?(@.type=='" + kind + "')]"
		return at(cluster)(t, "get", "xcluster", cluster, "-o", "jsonpath={"+c+".status}{' '}{"+c+".reason}")
	}
}

// presents is the serial number of the certificate that a cluster's gateway shows.
func presents(t *testing.T, cluster string) string {
	t.Helper()
	address := map[string]string{"a": "hub.address", "gpu": "gpu.address"}[cluster]
	own, err := tls.LoadX509KeyPair(filepath.Join(setup, "certs", "b.crt"), filepath.Join(setup, "certs", "b.key"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := tls.Dial("tcp", read(t, address)+":443", &tls.Config{ServerName: "gw." + cluster + ".wxops.internal", Certificates: []tls.Certificate{own}, InsecureSkipVerify: true}) //nolint:gosec // it only looks
	if err != nil {
		return err.Error()
	}
	defer func() { _ = conn.Close() }()
	return conn.ConnectionState().PeerCertificates[0].SerialNumber.String()
}

func serialOf(t *testing.T, crt []byte) string {
	t.Helper()
	block, _ := pem.Decode(crt)
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c.SerialNumber.String()
}

// bothWays makes a and gpu members that share a service each, with a pod in each that calls the other by name.
func bothWays(t *testing.T, routes string) {
	t.Helper()
	needsTwoClusters(t)
	inFleet(t, routes)
	if routes == "GatewayAPI" { // only then can a share
		apply(t, shop)
		apply(t, export("gpu"))
		eventually(t, 2*time.Minute, "True Refuses", exported(t, "Protected"))
		callFromPeer(t, "200", "web.shop.a.wxops.internal")
	}
}

// failedCalls calls both ways, about ten times a second each, while something changes, and counts what was not answered with 200.
func failedCalls(t *testing.T, routes string, change func()) (failed, all int) {
	t.Helper()
	loop := func(url string) []string {
		return []string{"sh", "-c", "rm -f /tmp/stop; while [ ! -e /tmp/stop ]; do curl -s -m 5 -o /dev/null -w '%{http_code}\\n' " + url + "; sleep 0.1; done"}
	}
	type caller struct {
		run in
		pod []string
		url string
	}
	callers := []caller{{kubectl, []string{"-n", "default", "exec", "app", "--"}, "http://whoami.demo.gpu.wxops.internal"}}
	if routes == "GatewayAPI" {
		callers = append(callers, caller{peer, []string{"-n", "demo", "exec", "caller", "--"}, "http://web.shop.a.wxops.internal"})
	}
	answers := make(chan string, len(callers))
	for _, c := range callers {
		go func() { answers <- c.run(t, append(append([]string{}, c.pod...), loop(c.url)...)...) }()
	}
	time.Sleep(2 * time.Second)
	change()
	time.Sleep(3 * time.Second)
	for _, c := range callers {
		c.run(t, append(append([]string{}, c.pod...), "touch", "/tmp/stop")...)
	}
	codes := map[string]int{}
	for range callers {
		for _, code := range strings.Fields(<-answers) {
			codes[code]++
			all++
			if code != "200" {
				failed++
			}
		}
	}
	t.Logf("calls while it changed: %v", codes)
	return failed, all
}

// answers is what the pod in each cluster gets from the other one: from a, then from gpu.
func answers(t *testing.T) string {
	t.Helper()
	return code(t, "whoami.demo.gpu") + " " + peer(t, "-n", "demo", "exec", "caller", "--", "curl", "-s", "-m", "5", "-o", "/dev/null", "-w", "%{http_code}", "http://web.shop.a.wxops.internal")
}

// reconnect restarts Traefik in both clusters. It keeps connections open and uses them again, and those do not notice a changed certificate: without
// this, a test would call something working that no new connection can do.
func reconnect(t *testing.T) {
	t.Helper()
	for _, c := range []string{"a", "gpu"} {
		at(c)(t, "-n", "traefik", "rollout", "restart", "deploy/traefik")
	}
	for _, c := range []string{"a", "gpu"} {
		at(c)(t, "-n", "traefik", "rollout", "status", "deploy/traefik", "--timeout=90s")
		// The old pod goes on for some seconds, with its open connections, and may still answer.
		eventually(t, time.Minute, "1", func() string {
			return fmt.Sprint(len(strings.Fields(at(c)(t, "-n", "traefik", "get", "pods", "-l", "app.kubernetes.io/name=traefik", "-o", "name"))))
		})
	}
}

func TestWarnsBeforeItsCertificateExpiresAndSaysWhenItHas(t *testing.T) {
	t.Cleanup(func() { certificate(t, "a") })
	inFleet(t, "GatewayAPI")
	eventually(t, time.Minute, "True Healthy", about(t, "a", "CertificateHealthy"))
	now := time.Now()
	store(t, "a", fleetCA(t).sign(t, "a", now.Add(-10*time.Hour), now.Add(2*time.Hour)))
	eventually(t, time.Minute, "False ExpiresSoon", about(t, "a", "CertificateHealthy"))
	eventually(t, time.Minute, "True Listed", about(t, "a", "Joined")) // a warning, not a failure
	store(t, "a", fleetCA(t).sign(t, "a", now.Add(-10*time.Hour), now.Add(-time.Minute)))
	eventually(t, time.Minute, "False Expired", about(t, "a", "CertificateHealthy"))
	eventually(t, time.Minute, "False BadCertificate", about(t, "a", "Joined"))
}

func TestTwoClustersJoinByFollowingTheGuide(t *testing.T) {
	needsTwoClusters(t)
	guide, err := os.ReadFile("../docs/docs/guides/join-a-cluster.md")
	if err != nil {
		t.Fatal(err)
	}
	var commands string
	for _, block := range regexp.MustCompile("(?s)```bash\n(.*?)```").FindAllStringSubmatch(string(guide), -1) {
		if strings.Contains(block[1], "openssl") {
			commands += block[1]
		}
	}
	ca, certificate, _ := strings.Cut(commands, "CLUSTER=gpu\n")
	run := func(dir, script string) {
		cmd := exec.Command("bash", "-ec", script)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	dir := t.TempDir()
	run(dir, strings.Replace(ca, "-days 3650", "-nodes -days 3650", 1)) // nobody is here to type a passphrase
	file := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	restore(t)
	for _, c := range []string{"a", "gpu"} {
		script := "CLUSTER=" + c + "\n" + certificate
		if c == "a" {
			script = strings.Replace(script, "DNS:gw.$CLUSTER.$ZONE", "DNS:gw.$CLUSTER.$ZONE,DNS:fleet.$ZONE", 1) // "For the hub, add"
		}
		run(dir, script)
		trust(t, c, pair{crt: file("fleet-ca.crt")})
		store(t, c, pair{file("cluster.crt"), file("cluster.key")})
	}
	inFleet(t, "GatewayAPI")
	for _, c := range []string{"a", "gpu"} {
		eventually(t, time.Minute, "True Healthy", about(t, c, "CertificateHealthy"))
	}
}

func TestRenewingByHandFailsNoCall(t *testing.T) {
	needsTwoClusters(t)
	restore(t)
	bothWays(t, "GatewayAPI")
	failed, all := failedCalls(t, "GatewayAPI", func() {
		for _, c := range []string{"gpu", "a", "gpu", "a"} {
			renewed := fleetCA(t).byHand(t, c)
			store(t, c, renewed)
			eventually(t, 20*time.Second, serialOf(t, renewed.crt), func() string { return presents(t, c) })
		}
	})
	if failed != 0 || all < 100 {
		t.Errorf("%d of %d calls failed", failed, all)
	}
	reconnect(t)
	eventually(t, 30*time.Second, "200 200", func() string { return answers(t) })
}

func TestAnExpiredCertificateCutsOffUntilANewOneIsStored(t *testing.T) {
	needsTwoClusters(t)
	restore(t)
	bothWays(t, "GatewayAPI")
	calls := func(want string) {
		t.Helper()
		eventually(t, time.Minute, want, func() string { return answers(t) })
	}
	calls("200 200")

	now := time.Now()
	store(t, "gpu", fleetCA(t).sign(t, "gpu", now.Add(-10*time.Hour), now.Add(2*time.Hour)))
	eventually(t, time.Minute, "False ExpiresSoon", about(t, "gpu", "CertificateHealthy"))
	calls("200 200") // a warning, not a failure

	store(t, "gpu", fleetCA(t).sign(t, "gpu", now.Add(-10*time.Hour), now.Add(-time.Minute)))
	eventually(t, time.Minute, "False Expired", about(t, "gpu", "CertificateHealthy"))
	eventually(t, time.Minute, "Unavailable its certificate is wrong", sees(t, "gpu"))
	reconnect(t) // connections that were open go on for a while
	for range 10 {
		if got := answers(t); strings.Contains(got, "200") {
			t.Errorf("an expired certificate still works, to gpu and from it: %s", got)
		}
	}

	store(t, "gpu", fleetCA(t).byHand(t, "gpu"))
	eventually(t, time.Minute, "True Healthy", about(t, "gpu", "CertificateHealthy"))
	calls("200 200")
	eventually(t, time.Minute, "Available", sees(t, "gpu"))
}

func TestAStolenCertificateIsWorthNothingOnceTheClusterHasANewName(t *testing.T) {
	bothWays(t, "GatewayAPI")
	kubectl(t, "-n", "shop", "patch", "xserviceexport", "web", "--type=merge", "-p", `{"spec":{"allowedClusters":["gpu","gpu2"]}}`)
	stolen := pair{[]byte(read(t, "certs", "gpu.crt")), []byte(read(t, "certs", "gpu.key"))}
	call := func(p pair) func() string {
		return func() string {
			nudge(t, "a")
			exported(t, "Protected")()
			c := as(t, "", read(t, "hub.address"))
			own, err := tls.X509KeyPair(p.crt, p.key)
			if err != nil {
				t.Fatal(err)
			}
			c.Transport.(*http.Transport).TLSClientConfig.Certificates = []tls.Certificate{own}
			rsp, err := c.Do(request(t, "https://gw.a.wxops.internal", "web.shop.a.wxops.internal"))
			if err != nil {
				return err.Error()
			}
			defer func() { _ = rsp.Body.Close() }()
			return strings.TrimSpace(rsp.Status + " " + rsp.Header.Get("X-Milkydns-Refused"))
		}
	}
	eventually(t, 30*time.Second, "200 OK", call(stolen))
	kubectl(t, "patch", "xfleet", "wxops", "--type=json", "-p", `[{"op":"replace","path":"/spec/clusters/1/name","value":"gpu2"}]`)
	eventually(t, 2*time.Minute, refusedByUs, call(stolen))
	eventually(t, time.Minute, "200 OK", call(fleetCA(t).byHand(t, "gpu2")))
}
