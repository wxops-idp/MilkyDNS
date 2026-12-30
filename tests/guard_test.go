//go:build e2e

package tests

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A team with every right on routes that Kubernetes can give, in its own namespace and even in MilkyDNS's: only the admission policy is in its way.
const team = `
apiVersion: v1
kind: Namespace
metadata: {name: guard-team}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: guard-team}
rules:
  - {apiGroups: [gateway.networking.k8s.io, traefik.io, networking.k8s.io], resources: ["*"], verbs: ["*"]}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: guard-team}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: guard-team}
subjects: [{apiGroup: rbac.authorization.k8s.io, kind: User, name: guard-team}]
`

// asTeam runs kubectl as that team, with a manifest or not, and returns what it says.
func asTeam(manifest string, args ...string) string {
	cmd := exec.Command("kubectl", append([]string{"--as=guard-team"}, args...)...)
	cmd.Stdin = strings.NewReader(manifest)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func asAdmin(manifest string, args ...string) string {
	cmd := exec.Command("kubectl", args...)
	cmd.Stdin = strings.NewReader(manifest)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func labelled(manifest string) string {
	return strings.Replace(manifest, "namespace: guard-team}", "namespace: guard-team, labels: {app.kubernetes.io/part-of: milkydns}}", 1)
}

func manifest(apiVersion, kind, spec string) string {
	return "apiVersion: " + apiVersion + "\nkind: " + kind + "\nmetadata: {name: guard, namespace: guard-team}\nspec: " + spec + "\n"
}

func TestNobodyGetsAroundTheCallerCheck(t *testing.T) {
	inFleet(t, "GatewayAPI")
	apply(t, team)
	eventually(t, 30*time.Second, "yes", func() string {
		return strings.TrimSpace(asTeam("", "auth", "can-i", "patch", "gateways.gateway.networking.k8s.io", "-n", "milkydns-system"))
	})
	eventually(t, time.Minute, "All", field(t, "gateway/milkydns-cluster -n milkydns-system", ".spec.listeners[?(@.name=='members')].allowedRoutes.namespaces.from"))

	const gw, tr, net = "gateway.networking.k8s.io/v1", "traefik.io/v1alpha1", "networking.k8s.io/v1"
	const backend = "rules: [{backendRefs: [{name: x, port: 80}]}]"
	rule := func(host string) string {
		return "{rules: [{" + host + "http: {paths: [{path: /, pathType: Prefix, backend: {service: {name: x, port: {number: 80}}}}]}}]}"
	}
	match := func(m string) string {
		return "{routes: [{kind: Rule, match: '" + m + "', services: [{name: x, port: 80}]}]}"
	}

	for what, m := range map[string]string{
		"a route on the fleet's gateway": manifest(gw, "HTTPRoute", "{parentRefs: [{name: milkydns-cluster, namespace: milkydns-system}], "+backend+"}"),
		"a route on the hub's gateway":   manifest(gw, "HTTPRoute", "{parentRefs: [{name: other}, {name: milkydns-fleet, namespace: milkydns-system}], "+backend+"}"),
		"a gRPC route on it":             manifest(gw, "GRPCRoute", "{parentRefs: [{name: milkydns-cluster, namespace: milkydns-system}], "+backend+"}"),
	} {
		if got := asTeam(m, "apply", "--dry-run=server", "-f", "-"); !strings.Contains(got, "takes only routes with the caller check") {
			t.Errorf("%s: %s", what, got)
		}
	}

	claims := map[string]string{
		"an Ingress":           manifest(net, "Ingress", rule("host: pay.demo.gpu.wxops.internal, ")),
		"an IngressRoute":      manifest(tr, "IngressRoute", match("Host(`pay.demo.gpu.wxops.internal`)")),
		"one with a pattern":   manifest(tr, "IngressRoute", match(`HostRegexp(`+"`"+`^.+\.gpu\.wxops\.internal$`+"`"+`)`)),
		"an IngressRouteTCP":   manifest(tr, "IngressRouteTCP", "{routes: [{match: 'HostSNI(`gw.a.wxops.internal`)', services: [{name: x, port: 80}]}]}"),
		"a route of a gateway": manifest(gw, "HTTPRoute", "{parentRefs: [{name: mine}], hostnames: [pay.demo.gpu.wxops.internal], "+backend+"}"),
		"a gateway":            manifest(gw, "Gateway", "{gatewayClassName: traefik, listeners: [{name: x, protocol: HTTP, port: 8000, hostname: '*.gpu.wxops.internal'}]}"),
		"the hub's name":       manifest(net, "Ingress", rule("host: fleet.wxops.internal, ")),
	}
	for what, m := range claims {
		if got := asTeam(m, "apply", "--dry-run=server", "-f", "-"); !strings.Contains(got, "this host name belongs to the fleet") {
			t.Errorf("%s takes a fleet name: %s", what, got)
		}
		if got := asAdmin(m, "apply", "--dry-run=server", "-f", "-"); !strings.Contains(got, "this host name belongs to the fleet") {
			t.Errorf("%s takes a fleet name, deployed by an administrator: %s", what, got)
		}
	}

	// Everything else is none of its business, in every shape it may have.
	for what, m := range map[string]string{
		"a route on its own gateway":       manifest(gw, "HTTPRoute", "{parentRefs: [{name: milkydns-cluster}], hostnames: [shop.example.test], "+backend+"}"),
		"a route without a host":           manifest(gw, "HTTPRoute", "{parentRefs: [{name: mine}], "+backend+"}"),
		"a gateway without a host":         manifest(gw, "Gateway", "{gatewayClassName: traefik, listeners: [{name: x, protocol: HTTP, port: 8000}]}"),
		"an Ingress without a host":        manifest(net, "Ingress", rule("")),
		"an Ingress with only a default":   manifest(net, "Ingress", "{defaultBackend: {service: {name: x, port: {number: 80}}}}"),
		"a name of the zone, of no member": manifest(net, "Ingress", rule("host: shop.wxops.internal, ")),
		"an IngressRoute":                  manifest(tr, "IngressRoute", match("Host(`shop.example.test`)")),
		"a Middleware":                     manifest(tr, "Middleware", "{headers: {customResponseHeaders: {X-A: b}}}"),
		"a NetworkPolicy":                  manifest(net, "NetworkPolicy", "{podSelector: {}}"),
		"a BackendTLSPolicy":               manifest(gw, "BackendTLSPolicy", "{targetRefs: [{group: '', kind: Service, name: x}], validation: {hostname: x.example.test, wellKnownCACertificates: System}}"),
	} {
		if got := asTeam(m, "apply", "--dry-run=server", "-f", "-"); !strings.Contains(got, "created (server dry run)") {
			t.Errorf("%s was refused: %s", what, got)
		}
	}

	// If one slips through, as with our label here, it is not served to the fleet: Traefik does not mix it with the fleet's own TLS settings.
	apply(t, labelled(manifest(tr, "IngressRoute", "{entryPoints: [websecure], routes: [{kind: Rule, match: 'Host(`steal.demo.a.wxops.internal`)', "+
		"services: [{kind: TraefikService, name: api@internal}]}], tls: {}}")))
	time.Sleep(3 * time.Second) // Traefik must have seen it, or its refusal proves nothing
	eventually(t, 30*time.Second, "421 Misdirected Request", func() string {
		rsp, err := as(t, "b", read(t, "hub.address")).Do(request(t, "https://gw.a.wxops.internal", "steal.demo.a.wxops.internal"))
		if err != nil {
			return err.Error()
		}
		_ = rsp.Body.Close()
		return rsp.Status
	})

	const generated = "this object is generated"
	in := func(args ...string) string { return asTeam("", append([]string{"-n", "milkydns-system"}, args...)...) }
	for what, got := range map[string]string{
		"changing the gateway":    in("patch", "gateway", "milkydns-cluster", "--type=merge", "-p", `{"spec":{"tls":null}}`),
		"changing a peer's route": in("patch", "httproute", "peer-gpu", "--type=merge", "-p", `{"spec":{"hostnames":["*.example.test"]}}`),
		"changing whom to trust":  in("patch", "backendtlspolicy", "peer-gpu", "--type=merge", "-p", `{"spec":{"validation":{"hostname":"evil.example.test"}}}`),
		"deleting a route":        in("delete", "httproute", "milkydns-cluster"),
		"taking our label off":    in("label", "gateway", "milkydns-cluster", "app.kubernetes.io/part-of-"),
	} {
		if !strings.Contains(got, generated) {
			t.Errorf("%s: %s", what, got)
		}
	}
}

func TestARouteThatTookAFleetNameBeforeCanStillBeRemoved(t *testing.T) {
	apply(t, team)
	ingress := manifest("networking.k8s.io/v1", "Ingress", "{rules: [{host: pay.demo.gpu.wxops.internal, http: {paths: [{path: /, pathType: Prefix, backend: {service: {name: x, port: {number: 80}}}}]}}]}")
	eventually(t, 30*time.Second, "created", func() string {
		if strings.Contains(asTeam(ingress, "apply", "-f", "-"), "guard created") {
			return "created"
		}
		return ""
	})
	inFleet(t, "GatewayAPI")
	in := func(args ...string) string { return asTeam("", append([]string{"-n", "guard-team"}, args...)...) }
	eventually(t, time.Minute, "refused", func() string {
		if strings.Contains(in("patch", "ingress", "guard", "--type=merge", "-p", `{"spec":{"ingressClassName":"other"}}`), "belongs to the fleet") {
			return "refused"
		}
		return ""
	})
	if got := in("annotate", "ingress", "guard", "a=b"); !strings.Contains(got, "annotated") {
		t.Errorf("changing its metadata: %s", got)
	}
	if got := in("delete", "ingress", "guard"); !strings.Contains(got, "deleted") {
		t.Errorf("deleting it: %s", got)
	}
}

func TestKubernetesStillCleansUp(t *testing.T) {
	inFleet(t, "GatewayAPI")
	// An object with our label, as an export leaves it in a team's namespace. The namespace controller, not Crossplane, deletes it.
	kubectl(t, "create", "namespace", "guard-gone")
	apply(t, strings.ReplaceAll(manifest("traefik.io/v1alpha1", "Middleware", "{headers: {}}"), "metadata: {name: guard, namespace: guard-team}",
		"metadata: {name: guard, namespace: guard-gone, labels: {app.kubernetes.io/part-of: milkydns}}"))
	kubectl(t, "delete", "namespace", "guard-gone", "--timeout=60s")

	// The garbage collector deletes what an XCluster leaves behind.
	kubectl(t, "delete", "xcluster", "a", "--cascade=background", "--timeout=60s")
	eventually(t, time.Minute, "", func() string {
		return kubectl(t, "-n", "milkydns-system", "get", "gateway,httproute,backendtlspolicy", "-l", "crossplane.io/composite=a", "-o", "name")
	})
	eventually(t, time.Minute, "", func() string {
		return kubectl(t, "get", "validatingadmissionpolicy", "milkydns-fleet-gateway", "--ignore-not-found", "-o", "name")
	})
}
