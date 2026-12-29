//go:build e2e

package tests

import (
	"net"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// site is a public website that asks nobody for a certificate: one through Ingress, one through Gateway API.
const (
	site = `
apiVersion: v1
kind: Namespace
metadata: {name: public}
---
apiVersion: v1
kind: Pod
metadata: {name: site, namespace: public, labels: {app: site}}
spec:
  terminationGracePeriodSeconds: 0
  containers: [{name: whoami, image: "traefik/whoami:v1.11", ports: [{containerPort: 80}]}]
---
apiVersion: v1
kind: Service
metadata: {name: site, namespace: public}
spec: {selector: {app: site}, ports: [{port: 80}]}
`
	byIngress = `
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata: {name: site, namespace: public, annotations: {traefik.ingress.kubernetes.io/router.entrypoints: websecure}}
spec:
  ingressClassName: traefik
  tls: [{hosts: [ingress.example.test]}]
  rules: [{host: ingress.example.test, http: {paths: [{path: /, pathType: Prefix, backend: {service: {name: site, port: {number: 80}}}}]}}]
`
	byGateway = `
apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata: {name: public, namespace: public}
spec:
  gatewayClassName: traefik
  listeners: [{name: https, protocol: HTTPS, port: 8443, hostname: gateway.example.test, tls: {certificateRefs: [{name: site-tls}]}}]
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata: {name: site, namespace: public}
spec:
  parentRefs: [{name: public}]
  hostnames: [gateway.example.test]
  rules: [{backendRefs: [{name: site, port: 80}]}]
`
	// ownService gives MilkyDNS a 443 of its own on the same Traefik: another entry point, behind a second Service.
	ownService = `
apiVersion: v1
kind: Service
metadata: {name: traefik-fleet, namespace: traefik}
spec:
  selector: {app.kubernetes.io/name: traefik}
  ports: [{name: http, port: 80, targetPort: web}, {name: https, port: 443, targetPort: fleet}]
`
)

// visit opens a public site without a client certificate; the site's own certificate is not what is tested.
func visit(t *testing.T, host string) string {
	t.Helper()
	c := as(t, "", read(t, "hub.address"))
	tr := c.Transport.(*http.Transport)
	tr.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // a test site with a throwaway certificate
	rsp, err := c.Do(request(t, "https://"+host, host))
	if err != nil {
		return err.Error()
	}
	_ = rsp.Body.Close()
	return rsp.Status
}

func publicSite(t *testing.T, how string) {
	t.Helper()
	apply(t, site)
	crt := setup + "/certs/gpu" // any certificate will do
	if out, err := exec.Command("kubectl", "-n", "public", "create", "secret", "tls", "site-tls", "--cert="+crt+".crt", "--key="+crt+".key").CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	apply(t, how)
	kubectl(t, "-n", "public", "wait", "pod/site", "--for=condition=Ready", "--timeout=60s")
}

func TestAPublicIngressIsNotDisturbed(t *testing.T) {
	publicSite(t, byIngress)
	open := func() string { return visit(t, "ingress.example.test") }
	eventually(t, 30*time.Second, "200 OK", open)
	inFleet(t, "GatewayAPI")
	if got := open(); got != "200 OK" {
		t.Errorf("with MilkyDNS beside it, the site answers %s", got)
	}
}

func TestAPublicGatewayOnTheSamePortIsReportedAndCanBeAvoided(t *testing.T) {
	needsTwoClusters(t)
	publicSite(t, byGateway)
	open := func() string { return visit(t, "gateway.example.test") }
	eventually(t, 30*time.Second, "200 OK", open)

	apply(t, xfleet(t, "GatewayAPI"))
	conflict := func() string {
		if m := field(t, "xfleet/wxops", ".status.message")(); !strings.HasPrefix(m, "Traefik refuses the gateway") {
			return m
		}
		return "reported"
	}
	eventually(t, 90*time.Second, "reported", conflict)
	t.Log(field(t, "xfleet/wxops", ".status.message")())
	if got := open(); got != "200 OK" {
		t.Errorf("the site that was there first answers %s", got)
	}

	// The way out: a Service of its own for MilkyDNS.
	apply(t, ownService)
	own := kubectl(t, "-n", "traefik", "get", "svc", "traefik-fleet", "-o", "jsonpath={.spec.clusterIP}")
	if net.ParseIP(own) == nil {
		t.Fatalf("ClusterIP = %q", own)
	}
	use := func(manifest string) string {
		return strings.ReplaceAll(manifest, "{namespace: traefik, name: traefik}", "{namespace: traefik, name: traefik-fleet}")
	}
	apply(t, use(xfleet(t, "GatewayAPI")))
	eventually(t, 90*time.Second, "true", field(t, "xfleet/wxops", ".status.ready"))
	apply(t, use(strings.Replace(xcluster(t, "a", "GatewayAPI"), read(t, "hub.address"), own, 1)))
	joinPeer(t)
	apply(t, app)
	kubectl(t, "-n", "default", "wait", "pod/app", "--for=condition=Ready", "--timeout=60s")
	eventually(t, 2*time.Minute, "True Rendered", reason(t, "a", "RoutesReady"))
	forwardZone(t, field(t, "xcluster/a", ".status.dnsAddress")())
	eventually(t, 30*time.Second, "200", func() string { return code(t, "whoami.demo.gpu") })
	if got := open(); got != "200 OK" {
		t.Errorf("with both, the site answers %s", got)
	}
}
