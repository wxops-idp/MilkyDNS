package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
)

const three = `[{"name":"a","address":"203.0.113.10"},{"name":"b"},{"name":"gpu","address":"203.0.113.20"}]`

// offline is a cluster that works from its last list, so that a test needs no hub.
func offline(t *testing.T, xr string) scene {
	t.Helper()
	ca := newAuthority(t)
	crt, key := ca.sign(gpuID, year)
	return scene{xr: xr, crt: crt, key: key, ca: ca.pem, port: "1"}
}

func composedObject(t *testing.T, rsp *fnv1.RunFunctionResponse, name string) map[string]any {
	t.Helper()
	r, ok := rsp.GetDesired().GetResources()[name]
	if !ok {
		t.Fatalf("no %s, only %v", name, names(rsp))
	}
	return r.GetResource().AsMap()
}

func names(rsp *fnv1.RunFunctionResponse) []string {
	var out []string
	for n := range rsp.GetDesired().GetResources() {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// at walks maps by key and lists by index.
func at(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			l, _ := v.([]any)
			if k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

func TestEveryPeerWithAGatewayHasOneRoute(t *testing.T) {
	rsp := offline(t, remembering(three)).run(t)
	want := []string{"dns-config", "dns-server", "dns-service", "gateway", "guard", "guard-binding", "members-httproute", "peer-a-address", "peer-a-httproute", "peer-a-service", "peer-a-trust"}
	if got := names(rsp); !slices.Equal(got, want) {
		t.Fatalf("objects = %v\nwant %v: nothing for b, which has no gateway, nor for this cluster", got, want)
	}
	if got := at(composedObject(t, rsp, "peer-a-httproute"), "spec", "hostnames", 0); got != "*.a.wxops.internal" {
		t.Errorf("route = %v", got)
	}
	if got := at(composedObject(t, rsp, "peer-a-httproute"), "spec", "rules", 0, "timeouts", "request"); got != "0s" {
		t.Errorf("a call may take %v, want no limit", got)
	}
	if got := at(composedObject(t, rsp, "peer-a-address"), "endpoints", 0, "addresses", 0); got != "203.0.113.10" {
		t.Errorf("address = %v", got)
	}
	if got := at(composedObject(t, rsp, "peer-a-trust"), "spec", "validation", "hostname"); got != "gw.a.wxops.internal" {
		t.Errorf("the peer must prove %v", got)
	}
}

func TestTheGatewayPresentsAndAsksForFleetCertificates(t *testing.T) {
	gw := at(composedObject(t, offline(t, remembering(three)).run(t), "gateway"), "spec")
	for _, tc := range []struct {
		path []any
		want any
	}{
		{[]any{"tls", "backend", "clientCertificateRef", "name"}, tlsSecret},
		{[]any{"tls", "frontend", "default", "validation", "caCertificateRefs", 0, "name"}, caName},
		{[]any{"listeners", 0, "port"}, float64(8000)},
		{[]any{"listeners", 0, "hostname"}, "*.wxops.internal"},
		{[]any{"listeners", 1, "port"}, float64(8443)},
		{[]any{"listeners", 1, "hostname"}, "*.gpu.wxops.internal"},
		{[]any{"listeners", 1, "allowedRoutes", "namespaces", "from"}, "Same"},
	} {
		if got := at(gw, tc.path...); got != tc.want {
			t.Errorf("%v = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestTheWayInAlwaysHasARouteSoThatTraefikAsksForACertificate(t *testing.T) {
	route := at(composedObject(t, offline(t, remembering(three)).run(t), "members-httproute"), "spec")
	if at(route, "parentRefs", 0, "sectionName") != "members" || at(route, "hostnames", 0) != "gw.gpu.wxops.internal" || at(route, "rules", 0, "backendRefs") != nil {
		t.Errorf("route = %v", route)
	}
}

func TestAClusterThatOnlyCallsOthersHasNoWayIn(t *testing.T) {
	list := strings.Replace(three, `"gpu","address":"203.0.113.20"`, `"gpu"`, 1)
	if got := at(composedObject(t, offline(t, remembering(list)).run(t), "gateway"), "spec", "listeners"); len(got.([]any)) != 1 {
		t.Errorf("listeners = %v", got)
	}
	rsp := offline(t, strings.Replace(remembering(list), "GatewayAPI", "IngressRoute", 1)).run(t)
	if got := names(rsp); slices.Contains(got, "ingressroute") {
		t.Errorf("objects = %v", got)
	}
}

func TestChangingRoutesLeavesNothingBehind(t *testing.T) {
	before, after := offline(t, remembering(three)).run(t), offline(t, strings.Replace(remembering(three), "GatewayAPI", "IngressRoute", 1)).run(t)
	for _, name := range names(before) {
		// Crossplane forgets the old object, and never deletes it, when its name goes to another kind.
		if slices.Contains(names(after), name) && at(composedObject(t, before, name), "kind") != at(composedObject(t, after, name), "kind") {
			t.Errorf("%s is of another kind after the change", name)
		}
	}
}

func TestTheSameWithTraefiksIngressRoute(t *testing.T) {
	rsp := offline(t, strings.Replace(remembering(three), "GatewayAPI", "IngressRoute", 1)).run(t)
	want := []string{"ca", "dns-config", "dns-server", "dns-service", "guard", "guard-binding", "ingressroute", "peer-a-address", "peer-a-ingressroute", "peer-a-service", "peer-a-transport", "tls"}
	if got := names(rsp); !slices.Equal(got, want) {
		t.Fatalf("objects = %v\nwant %v", got, want)
	}
	out := at(composedObject(t, rsp, "peer-a-ingressroute"), "spec")
	if at(out, "entryPoints", 0) != "web" || at(out, "tls") != nil {
		t.Errorf("the way out must be on the HTTP entry point only: %v", out)
	}
	match, _ := at(out, "routes", 0, "match").(string)
	re := regexp.MustCompile(strings.TrimSuffix(strings.TrimPrefix(match, "HostRegexp(`"), "`)"))
	for name, want := range map[string]bool{"whoami.demo.a.wxops.internal": true, "whoami.demo.ba.wxops.internal": false, "whoami.demo.a.wxops.internal.evil.example": false, "whoami.demo.aXwxops.internal": false} {
		if re.MatchString(name) != want {
			t.Errorf("%s matches %s: %v", match, name, !want)
		}
	}
	if at(composedObject(t, rsp, "ingressroute"), "spec", "tls", "options", "name") != gatewayName || at(composedObject(t, rsp, "tls"), "spec", "clientAuth", "clientAuthType") != "RequireAndVerifyClientCert" {
		t.Error("the way in does not ask for a fleet certificate")
	}
}

func TestEveryFleetNameIsAnsweredWithTraefiksClusterIP(t *testing.T) {
	rsp := offline(t, remembering(three)).run(t)
	corefile, _ := at(composedObject(t, rsp, "dns-config"), "data", "Corefile").(string)
	for _, want := range []string{"wxops.internal:53 {", `answer "{{ .Name }} 60 IN A 10.96.0.7"`, "template IN AAAA wxops.internal"} {
		if !strings.Contains(corefile, want) {
			t.Errorf("no %q in\n%s", want, corefile)
		}
	}
}

func TestTheXClusterSaysWhichCoreDNSRuns(t *testing.T) {
	rsp := offline(t, remembering(three)).run(t)
	if got := at(composedObject(t, rsp, "dns-server"), "spec", "template", "spec", "containers", 0, "image"); got != "registry.example.com/coredns:v1" {
		t.Errorf("image = %v", got)
	}
}

func TestWithoutTraefikOrWithoutTheFleetWhatRunsIsKept(t *testing.T) {
	running := map[string]string{"gateway": `{"apiVersion":"gateway.networking.k8s.io/v1","kind":"Gateway","metadata":{"name":"milkydns-cluster","namespace":"milkydns-system"},"spec":{"listeners":[]}}`}
	s := offline(t, remembering(three))
	s.noTraefik, s.observed = true, running
	rsp := s.run(t)
	if msg := is(t, rsp, "RoutesReady", "CannotRender", no); !strings.Contains(msg, "Service edge/traefik does not exist") {
		t.Errorf("message = %q", msg)
	}
	if got := names(rsp); !slices.Equal(got, []string{"gateway"}) {
		t.Errorf("objects = %v", got)
	}
}

func TestLeavingTheFleetRemovesEveryPeer(t *testing.T) {
	s := member(t, strings.Replace(fromFleet(t), `"gpu"`, `"other"`, 1))
	s.xr = remembering(three)
	if got := names(s.run(t)); slices.ContainsFunc(got, func(n string) bool { return strings.HasPrefix(n, "peer-") }) {
		t.Errorf("objects = %v", got)
	}
}

func TestNamesOfTheFleetAreTheMembersAndTheHubs(t *testing.T) {
	fleet := regexp.MustCompile(fleetNames(File{Zone: "example.com", Clusters: []Member{{Name: "a"}, {Name: "gpu"}}}))
	for _, name := range []string{
		"pay.demo.a.example.com", "*.gpu.example.com", "gw.a.example.com", "fleet.example.com",
		"Host(`pay.demo.a.example.com`) && PathPrefix(`/`)", "HostRegexp(`^.+.gpu.example.com$`)", "Host(`fleet.example.com`)", "HostSNI(`gw.a.example.com`)",
	} {
		if !fleet.MatchString(name) {
			t.Errorf("%s is a name of the fleet", name)
		}
	}
	for _, name := range []string{
		"example.com", "shop.example.com", "a.example.com", "pay.demo.mars.example.com", "myfleet.example.com", "x.fleet.example.com", "pay.demo.a.example.com.evil.test",
		"pay.demo.a.example.community", "Host(`shop.example.com`) && PathPrefix(`/a`)", "*",
	} {
		if fleet.MatchString(name) {
			t.Errorf("%s is nobody's in the fleet", name)
		}
	}
}

func TestTheGatewayOpensToOtherNamespacesOnlyOnceItIsGuarded(t *testing.T) {
	members := func(observed map[string]string) any {
		s := offline(t, remembering(three))
		s.observed = observed
		return at(composedObject(t, s.run(t), "gateway"), "spec", "listeners", 1, "allowedRoutes", "namespaces", "from")
	}
	if got := members(nil); got != "Same" {
		t.Errorf("before the policy exists: %v", got)
	}
	if got := members(map[string]string{"guard": ready}); got != "Same" {
		t.Errorf("before the policy is bound: %v", got)
	}
	if got := members(map[string]string{"guard": ready, "guard-binding": ready}); got != "All" {
		t.Errorf("once it is guarded: %v", got)
	}
}
