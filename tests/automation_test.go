//go:build e2e

package tests

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const automation = "../hack/e2e/automation/"

// managed is a fleet started by hand, with calls both ways, in which gpu can reach OpenBao through MilkyDNS.
func managed(t *testing.T) {
	t.Helper()
	needsTwoClusters(t)
	if exec.Command("kubectl", "get", "namespace", "openbao").Run() != nil {
		t.Skip("make e2e-automation first")
	}
	restore(t)
	bothWays(t, "GatewayAPI")
	forwardZoneIn(t, peer, peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.dnsAddress}"))
	kubectl(t, "-n", "openbao", "wait", "xserviceexport/openbao", "--for=condition=Protected", "--timeout=2m")
	t.Cleanup(func() { peer(t, "-n", "milkydns-system", "delete", "certificate,certificaterequest,issuer", "--all") })
}

// ask applies what hack/e2e/automation/renew.sh prints: cert-manager in gpu asks OpenBao for a certificate, and writes it to a Secret.
func ask(t *testing.T, secret string) {
	t.Helper()
	manifest, err := exec.Command(automation+"renew.sh", "gpu", "http://openbao.openbao.a.wxops.internal", secret).Output()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("kubectl", "--kubeconfig", filepath.Join(setup, "gpu.kubeconfig"), "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(string(manifest))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
}

// renewNow is what `cmctl renew` does: cert-manager issues again, whatever the dates say.
func renewNow(t *testing.T, cluster in, namespace, certificate string) {
	t.Helper()
	var c struct {
		Status struct{ Conditions []map[string]any }
	}
	if err := json.Unmarshal([]byte(cluster(t, "-n", namespace, "get", "certificate", certificate, "-o", "json")), &c); err != nil {
		t.Fatal(err)
	}
	conditions := []map[string]any{{"type": "Issuing", "status": "True", "reason": "ManuallyTriggered", "message": "renew now", "lastTransitionTime": time.Now().UTC().Format(time.RFC3339)}}
	for _, have := range c.Status.Conditions {
		if have["type"] != "Issuing" {
			conditions = append(conditions, have)
		}
	}
	b, _ := json.Marshal(map[string]any{"status": map[string]any{"conditions": conditions}})
	cluster(t, "-n", namespace, "patch", "certificate", certificate, "--subresource=status", "--type=merge", "-p", string(b))
}

// signedBy is who signed gpu's certificate, as its XCluster shows it.
func signedBy(t *testing.T) func() string {
	return func() string {
		about(t, "gpu", "Joined")()
		name := peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.certificate.signedBy}")
		if strings.HasPrefix(name, "openbao-") {
			return "OpenBao"
		}
		return name
	}
}

const theFleetCA = "wxops fleet CA"

// move is what the guide says: ask, renew at once, and look at who signed.
func move(t *testing.T) {
	t.Helper()
	ask(t, "milkydns-cluster-tls")
	peer(t, "-n", "milkydns-system", "wait", "certificate/milkydns-cluster-tls", "--for=condition=Ready", "--timeout=60s")
	renewNow(t, peer, "milkydns-system", "milkydns-cluster-tls")
	eventually(t, time.Minute, "OpenBao", signedBy(t))
}

func serialInUse(t *testing.T) string {
	return serialOf(t, []byte(secretCrt(t, "milkydns-cluster-tls")))
}

func secretCrt(t *testing.T, name string) string {
	t.Helper()
	return peer(t, "-n", "milkydns-system", "get", "secret", name, "-o", `go-template={{index .data "tls.crt" | base64decode}}`)
}

func TestAClusterMovesToOpenBaoAndBackWithNoFailedCall(t *testing.T) {
	managed(t)
	before := serialInUse(t)

	// 1. Look first: a trial beside the real certificate.
	ask(t, "trial")
	t.Cleanup(func() { peer(t, "-n", "milkydns-system", "delete", "secret", "trial", "--ignore-not-found") })
	peer(t, "-n", "milkydns-system", "wait", "certificate/trial", "--for=condition=Ready", "--timeout=90s")
	block, rest := pem.Decode([]byte(secretCrt(t, "trial")))
	trial, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	roots, between := x509.NewCertPool(), x509.NewCertPool()
	roots.AppendCertsFromPEM(fleetCA(t).crt)
	between.AppendCertsFromPEM(rest)
	if _, err := trial.Verify(x509.VerifyOptions{Roots: roots, Intermediates: between, DNSName: "gw.gpu.wxops.internal"}); err != nil {
		t.Errorf("the trial does not lead to the fleet CA: %v", err)
	}
	if len(trial.URIs) != 1 || trial.URIs[0].String() != "spiffe://wxops.internal/cluster/gpu" {
		t.Errorf("names = %v", trial.URIs)
	}
	if serialInUse(t) != before {
		t.Error("the trial changed the certificate in use")
	}

	failed, all := failedCalls(t, "GatewayAPI", func() {
		// 2. and 3. Move, look again, and renew a few times: a is still signed by hand.
		move(t)
		healthy := peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.conditions[?(@.type=='CertificateHealthy')].lastTransitionTime}")
		for range 3 {
			last := serialInUse(t)
			renewNow(t, peer, "milkydns-system", "milkydns-cluster-tls")
			eventually(t, 30*time.Second, "another one", func() string {
				if now := serialInUse(t); now != last && presents(t, "gpu") == now {
					return "another one"
				}
				return "the same"
			})
		}
		eventually(t, 30*time.Second, "True Listed", about(t, "gpu", "Joined"))
		if got := peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.conditions[?(@.type=='CertificateHealthy')].lastTransitionTime}"); got != healthy {
			t.Error("a healthy renewal raised an alarm")
		}
		reconnected(t)

		// By the clock: one hour of life, renewed after five minutes.
		last := serialInUse(t)
		eventually(t, 7*time.Minute, "renewed by itself", func() string {
			time.Sleep(4 * time.Second)
			if serialInUse(t) != last {
				return "renewed by itself"
			}
			return "the same"
		})

		// 4. Back: cert-manager lets go, and the certificate signed by hand is stored again.
		peer(t, "-n", "milkydns-system", "delete", "certificate", "milkydns-cluster-tls")
		if serialInUse(t) == before {
			t.Error("cert-manager had not taken over")
		}
		store(t, "gpu", pair{[]byte(read(t, "certs", "gpu.crt")), []byte(read(t, "certs", "gpu.key"))})
		eventually(t, time.Minute, theFleetCA, signedBy(t))
	})
	if failed != 0 || all < 1000 {
		t.Errorf("%d of %d calls failed", failed, all)
	}
	reconnect(t)
	eventually(t, 30*time.Second, "200 200", func() string { return answers(t) })
}

// reconnected checks from outside that a new connection works with the certificate in use: restarting Traefik would fail the calls that are counted.
func reconnected(t *testing.T) {
	t.Helper()
	eventually(t, 30*time.Second, "the one in use", func() string { // Traefik reads a new Secret within seconds
		if got := presents(t, "gpu"); got != serialInUse(t) {
			return got
		}
		return "the one in use"
	})
	eventually(t, time.Minute, "Available", sees(t, "gpu")) // a opens a new connection for this
}

// bao runs OpenBao's own tool, as its administrator does.
func bao(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("kubectl", append([]string{"-n", "openbao", "exec", "-i", "openbao-0", "--", "env", "BAO_ADDR=http://127.0.0.1:8200", "BAO_TOKEN=root", "bao"}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// cutOffOpenBao takes its pod away from its Service, and waits until gpu cannot reach it any more. It returns how to undo it.
func cutOffOpenBao(t *testing.T) (undo func()) {
	t.Helper()
	to := func(selector string) {
		kubectl(t, "-n", "openbao", "patch", "service", "openbao", "--type=json", "-p", `[{"op":"replace","path":"/spec/selector/component","value":"`+selector+`"}]`)
	}
	reach := func(want string) {
		t.Helper()
		eventually(t, time.Minute, want, func() string {
			if peer(t, "-n", "demo", "exec", "caller", "--", "curl", "-s", "-m", "5", "-o", "/dev/null", "-w", "%{http_code}", "http://openbao.openbao.a.wxops.internal/v1/sys/health") == "200" {
				return "reached"
			}
			return "cut off"
		})
	}
	t.Cleanup(func() { to("server") })
	to("nobody")
	reach("cut off")
	return func() { to("server") }
}

// setUpOpenBao runs hack/e2e/automation/openbao.sh, which is safe to run again.
func setUpOpenBao(t *testing.T) {
	t.Helper()
	hub, _ := filepath.Abs(filepath.Join(setup, "hub.kubeconfig"))
	gpu, _ := filepath.Abs(filepath.Join(setup, "gpu.kubeconfig"))
	cmd := exec.Command(automation+"openbao.sh", hub, "a="+hub, "gpu="+gpu)
	cmd.Env = append(cmd.Environ(), "HUB_NAMES=fleet.wxops.internal")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
}

func TestJoiningAndLeavingWithOpenBao(t *testing.T) {
	managed(t)

	// Joining: the key and the request are made in the cluster, and the administrator lets OpenBao sign it. The fleet CA's key is not needed.
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id, _ := url.Parse("spiffe://wxops.internal/cluster/gpu")
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "gpu"}, DNSNames: []string{"gw.gpu.wxops.internal"}, URIs: []*url.URL{id}}, key)
	if err != nil {
		t.Fatal(err)
	}
	out, err := bao(t, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})), "write", "-format=json", "pki/sign/gpu", "csr=-", "ttl=720h")
	if err != nil {
		t.Fatal(out)
	}
	var signed struct {
		Data struct {
			Certificate string   `json:"certificate"`
			Chain       []string `json:"ca_chain"`
		}
	}
	if err := json.Unmarshal([]byte(out), &signed); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	own := inPEM(nil, key)
	own.crt = []byte(signed.Data.Certificate + "\n" + signed.Data.Chain[0] + "\n")
	store(t, "gpu", own)
	eventually(t, time.Minute, "OpenBao", signedBy(t))
	eventually(t, time.Minute, "True Listed", about(t, "gpu", "Joined"))
	reconnect(t)
	eventually(t, 30*time.Second, "200 200", func() string { return answers(t) })

	// Leaving: without its login and its role, the cluster gets no new certificate either.
	move(t)
	t.Cleanup(func() { setUpOpenBao(t) })
	for _, path := range []string{"pki/roles/gpu", "sys/auth/gpu"} {
		if out, err := bao(t, "", "delete", path); err != nil {
			t.Fatal(out)
		}
	}
	last := serialInUse(t)
	renewNow(t, peer, "milkydns-system", "milkydns-cluster-tls")
	time.Sleep(15 * time.Second)
	if serialInUse(t) != last {
		t.Error("a cluster that has left got a new certificate")
	}
}

func TestOpenBaoSignsOnlyAClustersOwnNames(t *testing.T) {
	managed(t)
	api := func(token, path, body string) string {
		args := []string{"-n", "demo", "exec", "caller", "--", "curl", "-s", "-m", "10", "-X", "POST", "-d", body, "-H", "X-Vault-Token: " + token, "http://openbao.openbao.a.wxops.internal/v1/" + path}
		return peer(t, args...)
	}
	token := func(account, audience string) string {
		peer(t, "-n", "milkydns-system", "create", "serviceaccount", "other", "--dry-run=client")
		return strings.TrimSpace(peer(t, "-n", "milkydns-system", "create", "token", account, "--audience="+audience, "--duration=10m"))
	}
	ask(t, "trial") // for its ServiceAccount
	const audience = "vault://milkydns-system/openbao"
	login := func(cluster, jwt string) string {
		return api("", "auth/"+cluster+"/login", `{"role":"renew","jwt":"`+jwt+`"}`)
	}

	var in struct {
		Auth struct {
			Token string `json:"client_token"`
		}
	}
	if err := json.Unmarshal([]byte(login("gpu", token("renew", audience))), &in); err != nil || in.Auth.Token == "" {
		t.Fatalf("gpu cannot log in as itself: %v", err)
	}
	request := func(role, cn, uri, dns string) string {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		id, _ := url.Parse(uri)
		der, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: cn}, DNSNames: []string{dns}, URIs: []*url.URL{id}}, key)
		b, _ := json.Marshal(map[string]string{"csr": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))})
		return api(in.Auth.Token, "pki/sign/"+role, string(b))
	}
	const gpu, a = "spiffe://wxops.internal/cluster/gpu", "spiffe://wxops.internal/cluster/a"
	if got := request("gpu", "gpu", gpu, "gw.gpu.wxops.internal"); !strings.Contains(got, "BEGIN CERTIFICATE") {
		t.Errorf("gpu does not get its own certificate: %s", got)
	}
	for what, got := range map[string]string{
		"gpu logs in as a":                login("a", token("renew", audience)),
		"another ServiceAccount logs in":  login("gpu", token("default", audience)),
		"a token made for something else": login("gpu", token("renew", "https://other")),
		"gpu asks to be a":                request("gpu", "gpu", a, "gw.gpu.wxops.internal"),
		"gpu asks for the hub's name":     request("gpu", "gpu", gpu, "fleet.wxops.internal"),
		"gpu asks for a name of its own":  request("gpu", "gpu", gpu, "localhost"),
		"gpu uses the role of a":          request("a", "a", a, "gw.a.wxops.internal"),
	} {
		if !strings.Contains(got, `"errors"`) || strings.Contains(got, "BEGIN CERTIFICATE") || strings.Contains(got, "client_token") {
			t.Errorf("%s: %s", what, got)
		}
	}
}

func TestWhenOpenBaoIsGoneAHandSignedCertificateTakesOver(t *testing.T) {
	managed(t)
	move(t)
	failed, _ := failedCalls(t, "GatewayAPI", func() {
		undo := cutOffOpenBao(t)
		last := serialInUse(t)
		renewNow(t, peer, "milkydns-system", "milkydns-cluster-tls")
		time.Sleep(15 * time.Second)
		if serialInUse(t) != last {
			t.Error("renewed without OpenBao")
		}
		store(t, "gpu", fleetCA(t).byHand(t, "gpu"))
		eventually(t, time.Minute, theFleetCA, signedBy(t))
		time.Sleep(20 * time.Second) // cert-manager would like its own back, and cannot have it
		if got := signedBy(t)(); got != theFleetCA {
			t.Errorf("signed by %s", got)
		}
		reconnected(t)
		undo()
		eventually(t, 3*time.Minute, "OpenBao", signedBy(t))
	})
	if failed != 0 {
		t.Errorf("%d calls failed", failed)
	}
}

func TestAnOpenBaoThatForgotEverythingIsSetUpAgain(t *testing.T) {
	managed(t)
	move(t)
	t.Cleanup(func() { setUpOpenBao(t) })
	old := peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.certificate.signedBy}")
	failed, _ := failedCalls(t, "GatewayAPI", func() {
		kubectl(t, "-n", "openbao", "delete", "pod", "openbao-0")
		kubectl(t, "-n", "openbao", "wait", "pod/openbao-0", "--for=condition=Ready", "--timeout=90s")
		if out, _ := bao(t, "", "secrets", "list"); strings.Contains(out, "pki/") {
			t.Error("dev mode remembers")
		}
		setUpOpenBao(t) // another CA, under the same fleet CA: nobody has to change whom it trusts
		renewNow(t, peer, "milkydns-system", "milkydns-cluster-tls")
		eventually(t, 2*time.Minute, "another CA", func() string {
			about(t, "gpu", "Joined")()
			if now := peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.certificate.signedBy}"); now != old && strings.HasPrefix(now, "openbao-") {
				return "another CA"
			}
			return "the old one"
		})
		reconnected(t)
	})
	if failed != 0 {
		t.Errorf("%d calls failed", failed)
	}
}

func TestAnExpiredClusterCannotHealItselfButOneHandSignedCertificateStartsItAgain(t *testing.T) {
	managed(t)
	move(t)
	undo := cutOffOpenBao(t) // or cert-manager would renew at once, over a connection that is still open
	now := time.Now()
	store(t, "gpu", fleetCA(t).sign(t, "gpu", now.Add(-2*time.Hour), now.Add(-time.Hour)))
	eventually(t, time.Minute, "False Expired", about(t, "gpu", "CertificateHealthy"))
	reconnect(t)
	undo()
	time.Sleep(45 * time.Second) // OpenBao is well again, but gpu cannot get there
	if got := about(t, "gpu", "CertificateHealthy")(); got != "False Expired" {
		t.Fatalf("it healed itself: %s", got)
	}
	store(t, "gpu", fleetCA(t).byHand(t, "gpu"))
	eventually(t, time.Minute, "True Healthy", about(t, "gpu", "CertificateHealthy"))
	renewNow(t, peer, "milkydns-system", "milkydns-cluster-tls")
	eventually(t, 2*time.Minute, "OpenBao", signedBy(t))
}

func TestMovingByFollowingTheGuide(t *testing.T) {
	managed(t)
	guide, err := os.ReadFile("../docs/docs/guides/managed-certificates.md")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	put := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script, err := os.ReadFile(automation + "jwks-to-pem.py")
	if err != nil {
		t.Fatal(err)
	}
	put("jwks-to-pem.py", script)
	put("fleet-ca.crt", fleetCA(t).crt)
	put("fleet-ca.key", fleetCA(t).key)
	gpu, _ := filepath.Abs(filepath.Join(setup, "gpu.kubeconfig"))

	// OpenBao as somebody has just installed it, and as the set-up leaves it afterwards.
	t.Cleanup(func() {
		newOpenBaoCA(t)
		peer(t, "-n", "milkydns-system", "delete", "secret", "trial", "--ignore-not-found")
	})
	for _, args := range [][]string{{"secrets", "disable", "pki"}, {"auth", "disable", "gpu"}, {"policy", "delete", "sign-gpu"}} {
		if out, err := bao(t, "", args...); err != nil {
			t.Fatal(out)
		}
	}

	// Its commands in one shell, as a reader has them; and after each part, who signed the certificate in use.
	commands := "GPU=" + gpu + `
bao() { kubectl -n openbao exec -i openbao-0 -- env BAO_ADDR=http://127.0.0.1:8200 BAO_TOKEN=root bao "$@"; }
signed() { sleep 8; kubectl --kubeconfig $GPU -n milkydns-system get secret milkydns-cluster-tls -o jsonpath='{.data.tls\.crt}' | base64 -d | openssl x509 -noout -issuer > $1; }
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=gpu" -addext "subjectAltName=URI:spiffe://wxops.internal/cluster/gpu,DNS:gw.gpu.wxops.internal" -keyout cluster.key -out cluster.csr
`
	for _, section := range strings.Split(string(guide), "\n## ")[1:] {
		title, _, _ := strings.Cut(section, "\n")
		for _, block := range regexp.MustCompile("(?s)```bash\n(.*?)```").FindAllStringSubmatch(section, -1) {
			commands += block[1]
			if strings.HasPrefix(title, "Join") && strings.Contains(block[1], "pki/sign") {
				commands = strings.TrimSuffix(commands, "\n") + " > joined.json\n"
			}
		}
		switch {
		case strings.HasPrefix(title, "Step 6"):
			commands += "signed moved\n"
		case strings.HasPrefix(title, "Go back"):
			commands += "signed back\n"
		}
	}
	cmd := exec.Command("bash", "-ec", commands)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(string(out), "trial.crt: OK") {
		t.Errorf("no word of the trial:\n%s", out)
	}
	for file, want := range map[string]string{"moved": "OpenBao", "back": theFleetCA, "joined.json": "BEGIN CERTIFICATE"} {
		if got, err := os.ReadFile(filepath.Join(dir, file)); err != nil || !strings.Contains(string(got), want) {
			t.Errorf("%s = %q, %v; want %s", file, got, err, want)
		}
	}
	if out, err := bao(t, "", "read", "pki/roles/gpu"); err == nil {
		t.Errorf("the cluster has left, and its role is still there: %s", out)
	}
}

func TestTheHubRenewsFromItsOwnOpenBao(t *testing.T) {
	managed(t)
	manifest, err := exec.Command(automation+"renew.sh", "a", "http://openbao.openbao:8200", "milkydns-cluster-tls", "fleet.wxops.internal").Output()
	if err != nil {
		t.Fatal(err)
	}
	apply(t, string(manifest))
	kubectl(t, "-n", "milkydns-system", "wait", "certificate/milkydns-cluster-tls", "--for=condition=Ready", "--timeout=60s")
	failed, _ := failedCalls(t, "GatewayAPI", func() {
		renewNow(t, kubectl, "milkydns-system", "milkydns-cluster-tls")
		eventually(t, time.Minute, "OpenBao", func() string {
			about(t, "a", "Joined")()
			if strings.HasPrefix(kubectl(t, "get", "xcluster", "a", "-o", "jsonpath={.status.certificate.signedBy}"), "openbao-") {
				return "OpenBao"
			}
			return "by hand"
		})
		eventually(t, time.Minute, "True Pulled", about(t, "gpu", "HubReachable")) // it proves the hub's own name too
	})
	if failed != 0 {
		t.Errorf("%d calls failed", failed)
	}
}
