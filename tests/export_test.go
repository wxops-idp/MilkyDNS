//go:build e2e

package tests

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// shop is a team's application in cluster a.
const shop = `
apiVersion: v1
kind: Namespace
metadata: {name: shop}
---
apiVersion: v1
kind: Pod
metadata: {name: web, namespace: shop, labels: {app: web}}
spec:
  terminationGracePeriodSeconds: 0
  containers: [{name: whoami, image: "traefik/whoami:v1.11", ports: [{containerPort: 80}]}]
---
apiVersion: v1
kind: Service
metadata: {name: web, namespace: shop}
spec: {selector: {app: web}, ports: [{port: 80}]}
`

// openShop starts the shop, and waits until its pod can answer: shared any sooner, Traefik would have nobody to send a caller to, and answer 503.
func openShop(t *testing.T) {
	t.Helper()
	apply(t, shop)
	eventually(t, 3*time.Minute, "true", field(t, "-n shop endpointslice -l kubernetes.io/service-name=web", ".items[*].endpoints[*].conditions.ready"))
}

// export shares the shop's Service with some clusters.
func export(allowed string) string {
	return "apiVersion: wxops.cloud/v1alpha1\nkind: XServiceExport\nmetadata: {name: web, namespace: shop}\nspec:\n  serviceRef: {port: 80}\n  allowedClusters: [" + allowed + "]\n"
}

// exported is a condition of the shop's export: its status and reason. It makes Crossplane look now.
func exported(t *testing.T, kind string) func() string {
	return func() string {
		t.Helper()
		if due("shop/web") {
			kubectl(t, "-n", "shop", "annotate", "xserviceexport", "web", "--overwrite", "test/nudge="+time.Now().Format(time.RFC3339Nano))
		}
		at := ".status.conditions[?(@.type=='" + kind + "')]"
		return field(t, "-n shop xserviceexport web", at+".status}{' '}{"+at+".reason")()
	}
}

// member calls the shop at cluster a's gateway, with the certificate of one cluster: the status, and whether the caller check refused it.
func member(t *testing.T, certificate string) func() string {
	return func() string {
		t.Helper()
		rsp, err := as(t, certificate, read(t, "hub.address")).Do(request(t, "https://gw.a.wxops.internal", "web.shop.a.wxops.internal"))
		if err != nil {
			return "no connection"
		}
		defer func() { _ = rsp.Body.Close() }()
		return strings.TrimSpace(rsp.Status + " " + rsp.Header.Get("X-Milkydns-Refused"))
	}
}

const refusedByUs = "403 Forbidden caller-check"

func TestATeamSharesAServiceWithTheClustersItNames(t *testing.T) {
	inFleet(t, "GatewayAPI")
	kubectl(t, "patch", "xfleet", "wxops", "--type=json", "-p", `[{"op":"add","path":"/spec/clusters/-","value":{"name":"b"}}]`)
	openShop(t)
	apply(t, export("gpu"))
	eventually(t, 2*time.Minute, "True Refuses", exported(t, "Protected"))
	eventually(t, time.Minute, "True Ready", exported(t, "Available"))
	if got := field(t, "-n shop xserviceexport web", ".status.host")(); got != "web.shop.a.wxops.internal" {
		t.Errorf("host = %q", got)
	}

	if two() {
		callFromPeer(t, "200", "web.shop.a.wxops.internal")
	}
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))
	eventually(t, 30*time.Second, refusedByUs, member(t, "b"))
	eventually(t, 30*time.Second, refusedByUs, member(t, "a"))
	eventually(t, 30*time.Second, "no connection", member(t, ""))
	eventually(t, 30*time.Second, "no connection", member(t, "stranger-a"))

	// b is let in as soon as the team says so, and out as soon as the fleet no longer lists it, although the team still does.
	kubectl(t, "-n", "shop", "patch", "xserviceexport", "web", "--type=merge", "-p", `{"spec":{"allowedClusters":["b","gpu"]}}`)
	look := func(certificate string) func() string {
		return func() string { nudge(t, "a"); exported(t, "Protected")(); return member(t, certificate)() }
	}
	eventually(t, 2*time.Minute, "200 OK", look("b"))
	kubectl(t, "patch", "xfleet", "wxops", "--type=json", "-p", `[{"op":"remove","path":"/spec/clusters/3"}]`)
	eventually(t, 2*time.Minute, refusedByUs, look("b"))
	// Crossplane writes the status after the objects.
	eventually(t, 30*time.Second, `["gpu"] ["b"]`, field(t, "-n shop xserviceexport web", ".status.allowed}{' '}{.status.ignored"))
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))
}

func TestACallMayTakeLongerThanAMinuteToSend(t *testing.T) {
	needsTwoClusters(t)
	inFleet(t, "GatewayAPI")
	got := shell(t, "head -c 1500000 /dev/zero >/tmp/upload; curl -s -m 110 --limit-rate 20k -T /tmp/upload -o /dev/null -w '%{http_code} %{size_upload}' http://whoami.demo.gpu.wxops.internal/")
	if got != "200 1500000" {
		t.Errorf("an upload of 75 seconds: got %q", got)
	}
}

func TestWithoutTheCallerCheckNothingIsShared(t *testing.T) {
	inFleet(t, "GatewayAPI")
	openShop(t)
	apply(t, export("gpu"))
	eventually(t, 2*time.Minute, "True Refuses", exported(t, "Protected"))
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))

	var args, without []string
	if err := json.Unmarshal([]byte(field(t, "-n traefik deploy traefik", ".spec.template.spec.containers[0].args")()), &args); err != nil {
		t.Fatal(err)
	}
	for _, a := range args {
		if !strings.Contains(strings.ToLower(a), "plugin") {
			without = append(without, a)
		}
	}
	run := func(args []string) {
		b, _ := json.Marshal([]map[string]any{{"op": "replace", "path": "/spec/template/spec/containers/0/args", "value": args}})
		kubectl(t, "-n", "traefik", "patch", "deploy", "traefik", "--type=json", "-p", string(b))
		kubectl(t, "-n", "traefik", "rollout", "status", "deploy/traefik", "--timeout=90s")
	}
	t.Cleanup(func() { run(args) })
	run(without)
	eventually(t, time.Minute, "False NotServed", exported(t, "Protected"))
	for _, c := range []string{"gpu", "b"} {
		eventually(t, 30*time.Second, "not served", notServed(member(t, c)))
	}
}

func TestSaysWhyAServiceIsNotShared(t *testing.T) {
	openShop(t)
	apply(t, export("gpu"))
	eventually(t, time.Minute, "False NoCluster", exported(t, "Accepted"))
	inFleet(t, "GatewayAPI")
	eventually(t, 2*time.Minute, "True Accepted", exported(t, "Accepted"))
	kubectl(t, "-n", "shop", "patch", "xserviceexport", "web", "--type=merge", "-p", `{"spec":{"serviceRef":{"port":81}}}`)
	eventually(t, time.Minute, "False NoService", exported(t, "Accepted"))
	kubectl(t, "-n", "shop", "patch", "xserviceexport", "web", "--type=merge", "-p", `{"spec":{"serviceRef":{"port":80}}}`)
	eventually(t, time.Minute, "True Accepted", exported(t, "Accepted"))
	kubectl(t, "patch", "xcluster", "a", "--type=merge", "-p", `{"spec":{"routes":"IngressRoute"}}`)
	eventually(t, 2*time.Minute, "False NeedsGatewayAPI", exported(t, "Accepted"))
	eventually(t, 30*time.Second, "", func() string { return kubectl(t, "-n", "shop", "get", "httproute,middleware", "-o", "name") })
}

func TestTheTeamsRateLimitAppliesAfterTheCallerCheck(t *testing.T) {
	inFleet(t, "GatewayAPI")
	openShop(t)
	apply(t, "apiVersion: traefik.io/v1alpha1\nkind: Middleware\nmetadata: {name: limit, namespace: shop}\nspec: {rateLimit: {average: 1, period: 1m, burst: 3}}\n")
	apply(t, strings.TrimSpace(export("gpu"))+"\n  extensionRefs: [{name: limit}]\n")
	eventually(t, 2*time.Minute, "True Refuses", exported(t, "Protected"))

	// Refused calls do not use the limit up: they never reach it.
	for range 10 {
		if got := member(t, "b")(); got != refusedByUs {
			t.Fatalf("b gets %s", got)
		}
	}
	got := map[string]int{}
	for range 10 {
		got[member(t, "gpu")()]++
	}
	if got["200 OK"] != 3 || got["429 Too Many Requests"] != 7 {
		t.Errorf("10 calls of an allowed cluster, with a burst of 3: %v", got)
	}

	kubectl(t, "-n", "shop", "delete", "middleware", "limit")
	eventually(t, time.Minute, "False NoExtension", exported(t, "Accepted"))
	eventually(t, 30*time.Second, "not served", notServed(member(t, "gpu")))
}

func TestIsolationLeavesOnlyTheGatewayAndTheCallersNamed(t *testing.T) {
	inFleet(t, "GatewayAPI")
	openShop(t)
	apply(t, "apiVersion: v1\nkind: Namespace\nmetadata: {name: shop-monitoring}\n"+
		"---\n"+strings.ReplaceAll(strings.TrimPrefix(app, "\n"), "namespace: default", "namespace: shop-monitoring"))
	kubectl(t, "-n", "shop-monitoring", "wait", "pod/app", "--for=condition=Ready", "--timeout=60s")
	from := func(ns string) func() string {
		return func() string {
			out, _ := exec.Command("kubectl", "-n", ns, "exec", "app", "--", "curl", "-s", "-m", "3", "-o", "/dev/null", "-w", "%{http_code}", "http://web.shop.svc.cluster.local").Output()
			return string(out)
		}
	}

	apply(t, export("gpu"))
	eventually(t, 2*time.Minute, "True Refuses", exported(t, "Protected"))
	eventually(t, 30*time.Second, "200", from("default"))

	kubectl(t, "-n", "shop", "patch", "xserviceexport", "web", "--type=merge", "-p",
		`{"spec":{"isolation":{"allowFrom":[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"shop-monitoring"}}}]}}}`)
	eventually(t, time.Minute, "000", from("default"))
	eventually(t, 30*time.Second, "200", from("shop-monitoring"))
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))

	kubectl(t, "-n", "shop", "patch", "xserviceexport", "web", "--type=json", "-p", `[{"op":"remove","path":"/spec/isolation"}]`)
	eventually(t, time.Minute, "200", from("default"))
}
