//go:build e2e

package tests

import (
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"
	"time"
)

// fingerprints are the fleet CAs a cluster trusts, and the one its certificate leads to, as its XCluster shows them.
func fingerprints(t *testing.T, cluster string) (trusted, leadsTo string) {
	t.Helper()
	about(t, cluster, "Joined")()
	return at(cluster)(t, "get", "xcluster", cluster, "-o", "jsonpath={.status.fleetCAs[*].fingerprint}"), at(cluster)(t, "get", "xcluster", cluster, "-o", "jsonpath={.status.certificate.fleetCA}")
}

// inEveryCluster waits until every cluster says the same: the check between two steps.
func inEveryCluster(t *testing.T, what string, ask func(cluster string) bool) {
	t.Helper()
	for _, c := range []string{"a", "gpu"} {
		eventually(t, 2*time.Minute, "yes", func() string {
			if ask(c) {
				return "yes"
			}
			return "not yet: " + c + " " + what
		})
	}
}

// managedCA is the fleet CA that cert-manager holds on the hub, as it is now.
func managedCA(t *testing.T) pair {
	t.Helper()
	get := func(key string) []byte {
		b, err := base64.StdEncoding.DecodeString(kubectl(t, "-n", "fleet-ca", "get", "secret", "fleet-ca", "-o", `jsonpath={.data.tls\.`+key+`}`))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	return pair{get("crt"), get("key")}
}

func publicKeyOf(t *testing.T, ca pair) *ecdsa.PublicKey {
	t.Helper()
	block, _ := pem.Decode(ca.crt)
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c.PublicKey.(*ecdsa.PublicKey)
}

// renewCA lets cert-manager renew the fleet CA, and waits for the new one.
func renewCA(t *testing.T) pair {
	t.Helper()
	old := managedCA(t)
	renewNow(t, kubectl, "fleet-ca", "fleet-ca")
	eventually(t, time.Minute, "a new one", func() string {
		if serialOf(t, managedCA(t).crt) != serialOf(t, old.crt) {
			return "a new one"
		}
		return "the old one"
	})
	return managedCA(t)
}

// keepFleetCA puts the fleet CA of the set-up back into cert-manager when the test ends, and OpenBao under it.
func keepFleetCA(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		kubectl(t, "-n", "fleet-ca", "patch", "certificate", "fleet-ca", "--type=merge", "-p", `{"spec":{"privateKey":{"rotationPolicy":"Never"}}}`)
		ca := fleetCA(t)
		kubectl(t, "-n", "fleet-ca", "patch", "secret", "fleet-ca", "--type=merge", "-p", `{"data":{"tls.crt":"`+base64.StdEncoding.EncodeToString(ca.crt)+`","ca.crt":"`+
			base64.StdEncoding.EncodeToString(ca.crt)+`","tls.key":"`+base64.StdEncoding.EncodeToString(ca.key)+`"}}`)
		newOpenBaoCA(t)
	})
}

// newOpenBaoCA gives OpenBao a CA signed by the fleet CA as cert-manager holds it now.
func newOpenBaoCA(t *testing.T) {
	t.Helper()
	if out, err := bao(t, "", "secrets", "disable", "pki"); err != nil {
		t.Fatal(out)
	}
	setUpOpenBao(t)
}

func TestTheFleetCAIsRenewedWithTheSameKeyInAnyOrder(t *testing.T) {
	managed(t)
	keepFleetCA(t)
	move(t) // gpu has OpenBao's certificate, a one signed by hand: neither changes below
	before := serialInUse(t)
	old := fleetCA(t)
	renewed := renewCA(t)
	if !publicKeyOf(t, renewed).Equal(publicKeyOf(t, old)) {
		t.Fatal("the renewed fleet CA has another key")
	}
	for _, order := range [][]string{{"a", "gpu"}, {"gpu", "a"}} {
		trust(t, "a", old)
		trust(t, "gpu", old)
		reconnect(t)
		failed, _ := failedCalls(t, "GatewayAPI", func() {
			for _, c := range order {
				trust(t, c, renewed) // straight away, without trusting both
				time.Sleep(5 * time.Second)
				eventually(t, time.Minute, "Available", sees(t, "gpu"))
			}
		})
		if failed != 0 {
			t.Errorf("%v: %d calls failed", order, failed)
		}
		reconnect(t)
		eventually(t, 30*time.Second, "200 200", func() string { return answers(t) })
	}
	inEveryCluster(t, "is healthy under the renewed one", func(c string) bool {
		trusted, leadsTo := fingerprints(t, c)
		return trusted == leadsTo && about(t, c, "CertificateHealthy")() == "True Healthy"
	})
	if got := serialInUse(t); got != before {
		t.Log("gpu renewed its certificate meanwhile, by the clock")
	}
}

func TestCertManagerGivesARenewedCAANewKeyUnlessToldOtherwise(t *testing.T) {
	managed(t)
	keepFleetCA(t)
	old := managedCA(t)
	kubectl(t, "-n", "fleet-ca", "patch", "certificate", "fleet-ca", "--type=json", "-p", `[{"op":"remove","path":"/spec/privateKey/rotationPolicy"}]`)
	if publicKeyOf(t, renewCA(t)).Equal(publicKeyOf(t, old)) {
		t.Error("the key stayed: the warning in the guide is out of date")
	}
}

func TestTheFleetCAIsReplacedInThreeSteps(t *testing.T) {
	needsTwoClusters(t)
	for _, routes := range []string{"GatewayAPI", "IngressRoute"} { // a's: with IngressRoute it trusts a copy that MilkyDNS makes
		t.Run(routes, func(t *testing.T) {
			managed(t)
			keepFleetCA(t)
			if routes == "IngressRoute" {
				kubectl(t, "patch", "xfleet", "wxops", "--type=merge", "-p", `{"spec":{"routes":"IngressRoute"}}`)
				kubectl(t, "patch", "xcluster", "a", "--type=merge", "-p", `{"spec":{"routes":"IngressRoute"}}`)
				eventually(t, 2*time.Minute, "True Rendered", about(t, "a", "RoutesReady"))
				eventually(t, time.Minute, "", func() string { // the switch itself can lose a call: it has to be over
					return kubectl(t, "-n", "milkydns-system", "get", "gateway,httproute", "-o", "name")
				})
				time.Sleep(10 * time.Second)
			}
			works := func(step string) {
				t.Helper()
				reconnect(t)
				eventually(t, 45*time.Second, "200", func() string { return code(t, "whoami.demo.gpu") })
				eventually(t, time.Minute, "Available", sees(t, "gpu"))
				eventually(t, time.Minute, "True Pulled", about(t, "gpu", "HubReachable")) // from gpu to the hub
				t.Log(step + ": new connections work both ways")
			}
			old := fleetCA(t)
			kubectl(t, "-n", "fleet-ca", "patch", "certificate", "fleet-ca", "--type=merge", "-p", `{"spec":{"privateKey":{"rotationPolicy":"Always"}}}`)
			replacement := renewCA(t)
			if publicKeyOf(t, replacement).Equal(publicKeyOf(t, old)) {
				t.Fatal("it has the same key")
			}
			var newRoot string
			// With IngressRoute, Traefik on the hub reads copies of the CAs, which follow within a minute.
			copied := func(cas int) {
				t.Helper()
				if routes != "IngressRoute" {
					return
				}
				for _, secret := range []string{"milkydns-fleet", "milkydns-cluster"} {
					eventually(t, 2*time.Minute, "copied", func() string {
						if got := kubectl(t, "-n", "milkydns-system", "get", "secret", secret, "-o", `go-template={{index .data "ca.crt" | base64decode}}`); strings.Count(got, "BEGIN") != cas {
							return "not yet: " + secret
						}
						return "copied"
					})
				}
			}

			failed, _ := failedCalls(t, "IngressRoute", func() { // only from a: with IngressRoute, a shares nothing
				// 1. Everybody trusts both.
				for _, c := range []string{"a", "gpu"} {
					trust(t, c, old, replacement)
				}
				inEveryCluster(t, "trusts both", func(c string) bool { trusted, _ := fingerprints(t, c); return len(strings.Fields(trusted)) == 2 })
				copied(2)
				trusted, oldRoot := fingerprints(t, "a")
				newRoot = strings.TrimSpace(strings.Replace(trusted, oldRoot, "", 1))
			})
			works("1. trust both")

			more, _ := failedCalls(t, "IngressRoute", func() {
				// 2. Every certificate again: gpu's by OpenBao, whose own CA comes first; a's by hand. A hub with IngressRoute cannot share OpenBao.
				if routes == "GatewayAPI" {
					newOpenBaoCA(t)
					move(t)
				} else {
					store(t, "gpu", replacement.byHand(t, "gpu"))
				}
				eventually(t, time.Minute, "under the new one", func() string {
					if _, leadsTo := fingerprints(t, "gpu"); leadsTo != newRoot {
						return leadsTo
					}
					return "under the new one"
				})
				eventually(t, time.Minute, "Available", sees(t, "gpu"))
				store(t, "a", replacement.byHand(t, "a"))
				inEveryCluster(t, "has a certificate of the new one", func(c string) bool { _, leadsTo := fingerprints(t, c); return leadsTo == newRoot })
			})
			works("2. every certificate again")

			last, _ := failedCalls(t, "IngressRoute", func() {
				// 3. Everybody trusts only the new one.
				for _, c := range []string{"gpu", "a"} {
					trust(t, c, replacement)
				}
				inEveryCluster(t, "trusts only the new one", func(c string) bool { trusted, _ := fingerprints(t, c); return trusted == newRoot })
				copied(1)
			})
			works("3. trust only the new one")
			if failed+more+last != 0 {
				t.Errorf("failed calls: %d, %d and %d", failed, more, last)
			}

			// And the old one is worth nothing now.
			if err := handshake(t, "gpu", old.byHand(t, "a")); err == nil {
				t.Error("gpu still lets in a certificate of the old fleet CA")
			}
			if err := handshake(t, "a", old.byHand(t, "gpu")); err == nil {
				t.Error("a still lets in a certificate of the old fleet CA")
			}
		})
	}
}

func TestReplacingTheFleetCAInTheWrongOrderSaysWhatIsWrong(t *testing.T) {
	managed(t)
	replacement := newFleetCA(t, "new fleet CA")

	// Step 2 before step 1: gpu has a new certificate, and a does not trust it yet.
	trust(t, "gpu", fleetCA(t), replacement)
	store(t, "gpu", replacement.byHand(t, "gpu"))
	eventually(t, time.Minute, "Unavailable its certificate is wrong", sees(t, "gpu"))
	reconnect(t)
	for range 5 {
		if got := code(t, "whoami.demo.gpu"); got == "200" {
			t.Error("a accepts a certificate of a CA that it does not trust")
		}
	}
	// The way back, or forward: a trusts both.
	trust(t, "a", fleetCA(t), replacement)
	eventually(t, time.Minute, "Available", sees(t, "gpu"))
	eventually(t, 30*time.Second, "200", func() string { return code(t, "whoami.demo.gpu") })

	// Step 3 before step 2: a trusts only the new one, and its own certificate is still of the old one.
	trust(t, "a", replacement)
	eventually(t, time.Minute, "False CannotBeUsed", about(t, "a", "CertificateHealthy"))
}

// handshake connects to a cluster's gateway with a certificate, and sends one request over it.
func handshake(t *testing.T, cluster string, p pair) error {
	t.Helper()
	own, err := tls.X509KeyPair(p.crt, p.key)
	if err != nil {
		t.Fatal(err)
	}
	address := map[string]string{"a": "hub.address", "gpu": "gpu.address"}[cluster]
	conn, err := tls.Dial("tcp", read(t, address)+":443", &tls.Config{ServerName: "gw." + cluster + ".wxops.internal", Certificates: []tls.Certificate{own}, InsecureSkipVerify: true}) //nolint:gosec // only whether it is let in
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("GET / HTTP/1.1\r\nHost: gw." + cluster + ".wxops.internal\r\nConnection: close\r\n\r\n")); err != nil {
		return err
	}
	_, err = conn.Read(make([]byte, 1)) // in TLS 1.3 the refusal arrives here
	return err
}
