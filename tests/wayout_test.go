//go:build e2e

package tests

import (
	"encoding/json"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// app is a pod that knows names, and nothing about certificates.
const app = `
apiVersion: v1
kind: Pod
metadata: {name: app, namespace: default}
spec:
  terminationGracePeriodSeconds: 0
  containers: [{name: curl, image: "curlimages/curl:8.11.1", command: [sleep, infinity]}]
`

// curl runs in the app's pod and returns what it prints.
func curl(t *testing.T, args ...string) string {
	t.Helper()
	out, _ := exec.Command("kubectl", append([]string{"-n", "default", "exec", "app", "--", "curl", "-s", "-m", "10"}, args...)...).Output()
	return string(out)
}

func shell(t *testing.T, script string) string {
	t.Helper()
	out, _ := exec.Command("kubectl", "-n", "default", "exec", "app", "--", "sh", "-c", script).Output()
	return strings.ReplaceAll(string(out), "\r", "")
}

func code(t *testing.T, name string) string {
	t.Helper()
	return curl(t, "-o", "/dev/null", "-w", "%{http_code}", "http://"+name+".wxops.internal")
}

// forwardZone is the one manual step: the cluster's own DNS forwards the zone. kind has no hook for it, so its ConfigMap is edited.
func forwardZone(t *testing.T, to string) { forwardZoneIn(t, kubectl, to) }

func forwardZoneIn(t *testing.T, cluster in, to string) {
	t.Helper()
	corefile := regexp.MustCompile(`(?s)\nwxops\.internal:53 \{.*?\n\}\n`).ReplaceAllString(cluster(t, "-n", "kube-system", "get", "cm", "coredns", "-o", "jsonpath={.data.Corefile}"), "")
	b, err := json.Marshal(map[string]any{"data": map[string]string{"Corefile": corefile + "\nwxops.internal:53 {\n    forward . " + to + "\n}\n"}})
	if err != nil {
		t.Fatal(err)
	}
	cluster(t, "-n", "kube-system", "patch", "cm", "coredns", "--type=merge", "-p", string(b))
	cluster(t, "-n", "kube-system", "rollout", "restart", "deploy/coredns")
	cluster(t, "-n", "kube-system", "rollout", "status", "deploy/coredns", "--timeout=60s")
}

// inFleet makes this cluster a member called a, beside gpu, and "bank", whose address is really gpu's.
func inFleet(t *testing.T, routes string) {
	t.Helper()
	apply(t, strings.Replace(xfleet(t, routes, "\n    - name: bank\n      gateway: {address: "+gpuAddress(t)+"}"),
		"- name: a\n", "- name: a\n      gateway: {address: "+read(t, "hub.address")+"}\n", 1))
	apply(t, xcluster(t, "a", routes))
	if two() {
		joinPeer(t)
	}
	apply(t, app)
	kubectl(t, "-n", "default", "wait", "pod/app", "--for=condition=Ready", "--timeout=60s")
	eventually(t, 3*time.Minute, "True Rendered", reason(t, "a", "RoutesReady"))
	forwardZone(t, field(t, "xcluster/a", ".status.dnsAddress")())
	if two() {
		eventually(t, 30*time.Second, "200", func() string { return code(t, "whoami.demo.gpu") })
	}
}

func TestACallLeavesThroughItsOwnTraefikAndOnlyToWhoProvesItsName(t *testing.T) {
	inFleet(t, "GatewayAPI")
	own := kubectl(t, "-n", "traefik", "get", "svc", "traefik", "-o", "jsonpath={.spec.clusterIP}")
	eventually(t, 30*time.Second, own, func() string {
		return curl(t, "-o", "/dev/null", "-w", "%{remote_ip}", "http://whoami.demo.bank.wxops.internal")
	})
	eventually(t, 30*time.Second, "500", func() string { return code(t, "whoami.demo.bank") }) // another cluster answers at its address
	if got := code(t, "whoami.demo.mars"); got != "404" {
		t.Errorf("a cluster that is not in the fleet: %s", got)
	}
	eventually(t, time.Minute, "Unavailable its certificate is wrong", sees(t, "bank"))
}

func TestAPodCallsAnotherClusterByName(t *testing.T) {
	needsTwoClusters(t)
	for _, routes := range []string{"GatewayAPI", "IngressRoute"} {
		t.Run(routes, func(t *testing.T) {
			inFleet(t, routes)
			const whoami = "http://whoami.demo.gpu.wxops.internal"
			for what, tc := range map[string]struct{ got, want string }{
				"a fleet name leads to this cluster's own Traefik": {curl(t, "-o", "/dev/null", "-w", "%{remote_ip}", whoami), kubectl(t, "-n", "traefik", "get", "svc", "traefik", "-o", "jsonpath={.spec.clusterIP}")},
				"the service sees its own name in Host":            {shell(t, "curl -s "+whoami+" | grep ^Host:"), "Host: whoami.demo.gpu.wxops.internal\n"},
				"a service that does not allow this cluster":       {code(t, "private.demo.gpu"), "403"},
				"a service that is not exported":                   {code(t, "nothing.demo.gpu"), "404"},
				"a cluster that is not in the fleet":               {code(t, "whoami.demo.mars"), "404"},
				"a peer that proves another name":                  {code(t, "whoami.demo.bank"), "500"},
				"a large upload arrives whole":                     {shell(t, "head -c 20000000 /dev/zero | curl -s -m 30 -o /dev/null -w '%{http_code} %{size_upload}' --data-binary @- "+whoami), "200 20000000"},
				"a gRPC call crosses, with its trailers": {shell(t, `printf '\0\0\0\0\0' | curl -s -m 10 --http2-prior-knowledge -D - -o /dev/null -H 'content-type: application/grpc' -H 'te: trailers' `+
					`--data-binary @- http://grpc.demo.gpu.wxops.internal/grpc.health.v1.Health/Check | grep -i ^grpc-status`), "grpc-status: 0\n"},
			} {
				if tc.got != tc.want {
					t.Errorf("%s: got %q, want %q", what, tc.got, tc.want)
				}
			}

			// Another member reaches this gateway, but cannot go through it to a third cluster.
			through := func(certificate, sni string) string {
				c := as(t, certificate, read(t, "hub.address"))
				req := request(t, "https://"+sni, "whoami.demo.gpu.wxops.internal")
				rsp, err := c.Do(req)
				if err != nil {
					return "refused"
				}
				_ = rsp.Body.Close()
				return rsp.Status
			}
			if got := through("b", "gw.a.wxops.internal"); got != "404 Not Found" && got != "421 Misdirected Request" {
				t.Errorf("a member went through this cluster to another: %s", got)
			}
			if got := through("", "gw.a.wxops.internal"); got != "refused" {
				t.Errorf("a caller without a certificate: %s", got)
			}
		})
	}
}
