package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

var update = flag.Bool("update", false, "write testdata/fleet.json")

const (
	fleet = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XFleet","metadata":{"name":"wxops"},"spec":{"zone":"wxops.internal","trustDomain":"wxops.internal",
  "healthCheck":{"timeout":"2s"},"clusters":[{"name":"gpu","gateway":{"address":"203.0.113.20"}},{"name":"a"}],"routes":"GatewayAPI","className":"traefik",
  "gatewayServiceRef":{"namespace":"edge","name":"traefik"},"server":{"image":"registry.example.com/fleet-server:v1"}}}`
	service = `{"apiVersion":"v1","kind":"Service","metadata":{"name":"traefik","namespace":"edge"},"spec":{"selector":{"app":"traefik"},
  "ports":[{"name":"web","port":80,"targetPort":"web","protocol":"TCP"},{"name":"websecure","port":443,"targetPort":"websecure","protocol":"TCP"}]}}`
	endpoints = `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSlice","metadata":{"name":"traefik-x","namespace":"edge"},
  "ports":[{"name":"web","port":8000},{"name":"websecure","port":8443}]}`
	fleetCA = `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"milkydns-fleet-ca","namespace":"milkydns-system"},"data":{"ca.crt":"PEM"}}`
)

func newRequest(xr string, required map[string]string, observed map[string]string) *fnv1.RunFunctionRequest {
	req := &fnv1.RunFunctionRequest{
		Observed:          &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}, Resources: map[string]*fnv1.Resource{}},
		Desired:           &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}},
		RequiredResources: map[string]*fnv1.Resources{},
	}
	for k, v := range required {
		req.RequiredResources[k] = &fnv1.Resources{Items: []*fnv1.Resource{{Resource: resource.MustStructJSON(v)}}}
	}
	for k, v := range observed {
		req.Observed.Resources[k] = &fnv1.Resource{Resource: resource.MustStructJSON(v)}
	}
	return req
}

func everything() map[string]string {
	return map[string]string{serviceKey: service, slicesKey: endpoints, caKey: fleetCA}
}

func run(t *testing.T, req *fnv1.RunFunctionRequest) *fnv1.RunFunctionResponse {
	t.Helper()
	rsp, err := (&Function{log: logging.NewNopLogger()}).RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rsp.GetResults() {
		if r.GetSeverity() == fnv1.Severity_SEVERITY_FATAL {
			t.Fatalf("fatal: %s", r.GetMessage())
		}
	}
	return rsp
}

func composedObject(t *testing.T, rsp *fnv1.RunFunctionResponse, name string) map[string]any {
	t.Helper()
	r, ok := rsp.GetDesired().GetResources()[name]
	if !ok {
		t.Fatalf("no %s among the desired resources", name)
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

func status(rsp *fnv1.RunFunctionResponse) map[string]any {
	return rsp.GetDesired().GetComposite().GetResource().AsMap()["status"].(map[string]any)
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

func TestTheListIsWhatClustersPull(t *testing.T) {
	got := at(composedObject(t, run(t, newRequest(fleet, everything(), nil)), "file"), "data", "fleet.json").(string)
	if *update {
		if err := os.WriteFile("testdata/fleet.json", []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/fleet.json")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the list changed: fn-cluster reads this format. If it is meant to, run go test -update\n%s", got)
	}
}

func TestTheRevisionChangesOnlyWithTheContent(t *testing.T) {
	revision := func(xr string) string { return status(run(t, newRequest(xr, everything(), nil)))["revision"].(string) }
	first := revision(fleet)
	if other := revision(strings.Replace(fleet, `{"name":"gpu","gateway":{"address":"203.0.113.20"}},{"name":"a"}`, `{"name":"a"},{"name":"gpu","gateway":{"address":"203.0.113.20"}}`, 1)); other != first {
		t.Error("the order of the clusters changed the revision")
	}
	if other := revision(strings.Replace(fleet, "203.0.113.20", "203.0.113.21", 1)); other == first {
		t.Error("a new address did not change the revision")
	}
}

func TestANewListRestartsTheServer(t *testing.T) {
	rsp := run(t, newRequest(fleet, everything(), nil))
	got := at(composedObject(t, rsp, "server"), "spec", "template", "metadata", "annotations", "wxops.cloud/fleet-revision")
	if got != status(rsp)["revision"] {
		t.Errorf("annotation = %v, want the revision", got)
	}
}

func TestCrossplaneIsAskedToRunAgainInAMinute(t *testing.T) {
	if ttl := run(t, newRequest(fleet, everything(), nil)).GetMeta().GetTtl().AsDuration(); ttl != time.Minute {
		t.Errorf("ttl = %s", ttl)
	}
}

func TestTheXFleetSaysWhichServerRuns(t *testing.T) {
	rsp := run(t, newRequest(fleet, everything(), nil))
	if got := at(composedObject(t, rsp, "server"), "spec", "template", "spec", "containers", 0, "image"); got != "registry.example.com/fleet-server:v1" {
		t.Errorf("image = %v", got)
	}
}

func TestTheServerCanDoNothingButServe(t *testing.T) {
	rsp := run(t, newRequest(fleet, everything(), nil))
	pod := at(composedObject(t, rsp, "server"), "spec", "template", "spec")
	for _, tc := range []struct {
		path []any
		want any
	}{
		{[]any{"automountServiceAccountToken"}, false},
		{[]any{"securityContext", "runAsNonRoot"}, true},
		{[]any{"securityContext", "seccompProfile", "type"}, "RuntimeDefault"},
		{[]any{"containers", 0, "securityContext", "readOnlyRootFilesystem"}, true},
		{[]any{"containers", 0, "securityContext", "allowPrivilegeEscalation"}, false},
		{[]any{"containers", 0, "securityContext", "capabilities", "drop", 0}, "ALL"},
	} {
		if got := at(pod, tc.path...); got != tc.want {
			t.Errorf("%v = %v, want %v", tc.path, got, tc.want)
		}
	}
	policy := at(composedObject(t, rsp, "isolation"), "spec")
	if at(policy, "policyTypes", 1) != "Egress" || at(policy, "egress") != nil {
		t.Error("the server may call out")
	}
	from := at(policy, "ingress", 0, "from", 0)
	if at(from, "podSelector", "matchLabels", "app") != "traefik" || at(from, "namespaceSelector", "matchLabels", "kubernetes.io/metadata.name") != "edge" {
		t.Errorf("not only Traefik may call the server: %v", from)
	}
}

func TestOnlyFleetCertificatesReachTheList(t *testing.T) {
	gw := composedObject(t, run(t, newRequest(fleet, everything(), nil)), "gateway")
	if at(gw, "spec", "tls", "frontend", "default", "validation", "caCertificateRefs", 0, "name") != caName {
		t.Error("the Gateway does not ask for a certificate of the fleet CA")
	}
	if at(gw, "spec", "listeners", 0, "port") != float64(8443) || at(gw, "spec", "listeners", 0, "hostname") != "fleet.wxops.internal" {
		t.Errorf("listener = %v", at(gw, "spec", "listeners", 0))
	}

	rsp := run(t, newRequest(strings.Replace(fleet, "GatewayAPI", "IngressRoute", 1), everything(), nil))
	if at(composedObject(t, rsp, "tls"), "spec", "clientAuth", "clientAuthType") != "RequireAndVerifyClientCert" {
		t.Error("the TLSOption does not ask for a certificate")
	}
	route := composedObject(t, rsp, "ingressroute")
	if at(route, "spec", "tls", "options", "name") != name || at(route, "spec", "entryPoints", 0) != "websecure" {
		t.Errorf("IngressRoute = %v", at(route, "spec"))
	}
	if n := names(rsp); slices.Contains(n, "gateway") || slices.Contains(n, "httproute") {
		t.Errorf("Gateway API objects with IngressRoute: %v", n)
	}
}

func TestThePortBehind443IsFound(t *testing.T) {
	port := func(required, observed map[string]string) any {
		return at(composedObject(t, run(t, newRequest(fleet, required, observed)), "gateway"), "spec", "listeners", 0, "port")
	}
	numeric := everything()
	numeric[serviceKey] = strings.Replace(service, `"targetPort":"websecure"`, `"targetPort":9443`, 1)
	if got := port(numeric, nil); got != float64(9443) {
		t.Errorf("a numeric targetPort: %v", got)
	}
	stopped := everything()
	delete(stopped, slicesKey)
	before := map[string]string{"gateway": `{"apiVersion":"gateway.networking.k8s.io/v1","kind":"Gateway","metadata":{"name":"milkydns-fleet"},"spec":{"listeners":[{"port":8443}]}}`}
	if got := port(stopped, before); got != float64(8443) {
		t.Errorf("with Traefik stopped, the port in use is kept: %v", got)
	}
}

func TestSaysWhatIsMissingAndKeepsWhatRuns(t *testing.T) {
	running := map[string]string{"service": `{"apiVersion":"v1","kind":"Service","metadata":{"name":"milkydns-fleet","namespace":"milkydns-system","uid":"x"},"spec":{"clusterIP":"10.0.0.1"}}`}
	for name, tc := range map[string]struct {
		change func(map[string]string)
		want   string
	}{
		"no Traefik Service": {func(m map[string]string) { delete(m, serviceKey) }, "Service edge/traefik does not exist"},
		"no port 443":        {func(m map[string]string) { m[serviceKey] = strings.Replace(service, "443", "444", 1) }, "has no port 443"},
		"no running Traefik": {func(m map[string]string) { delete(m, slicesKey) }, "no running pod behind port 443"},
		"no fleet CA":        {func(m map[string]string) { delete(m, caKey) }, "ConfigMap milkydns-system/milkydns-fleet-ca has no ca.crt"},
	} {
		t.Run(name, func(t *testing.T) {
			required := everything()
			tc.change(required)
			rsp := run(t, newRequest(fleet, required, running))
			s := status(rsp)
			if msg, _ := s["message"].(string); s["ready"] != false || !strings.Contains(msg, tc.want) {
				t.Errorf("status = %v, want %q", s, tc.want)
			}
			if n := names(rsp); !slices.Equal(n, []string{"service"}) {
				t.Errorf("what already ran was not kept: %v", n)
			}
			if at(composedObject(t, rsp, "service"), "metadata", "uid") != nil {
				t.Error("a kept object still has its uid, which cannot be applied")
			}
		})
	}
}

func TestReadyOnceTheHubServes(t *testing.T) {
	observed := map[string]string{
		"file": `{"kind":"ConfigMap","apiVersion":"v1"}`, "service": `{"kind":"Service","apiVersion":"v1"}`, "isolation": `{"kind":"NetworkPolicy","apiVersion":"networking.k8s.io/v1"}`,
		"server":    `{"kind":"Deployment","apiVersion":"apps/v1","status":{"conditions":[{"type":"Available","status":"True"}]}}`,
		"gateway":   `{"kind":"Gateway","apiVersion":"gateway.networking.k8s.io/v1","status":{"conditions":[{"type":"Programmed","status":"True"}]}}`,
		"httproute": `{"kind":"HTTPRoute","apiVersion":"gateway.networking.k8s.io/v1","status":{"parents":[{"conditions":[{"type":"Accepted","status":"True"}]}]}}`,
	}
	rsp := run(t, newRequest(fleet, everything(), observed))
	if s := status(rsp); s["ready"] != true || s["message"] != nil || rsp.GetDesired().GetComposite().GetReady() != fnv1.Ready_READY_TRUE {
		t.Errorf("status = %v, ready = %s", s, rsp.GetDesired().GetComposite().GetReady())
	}
	observed["server"] = `{"kind":"Deployment","apiVersion":"apps/v1"}`
	if s := status(run(t, newRequest(fleet, everything(), observed))); s["ready"] != false || s["message"] != "the fleet server is not running yet" {
		t.Errorf("status = %v", s)
	}
}

func TestAConflictWithAnotherGatewayIsReported(t *testing.T) {
	observed := map[string]string{}
	for _, n := range []string{"file", "service", "isolation", "httproute"} {
		observed[n] = `{"kind":"X","apiVersion":"v1"}`
	}
	observed["gateway"] = `{"kind":"Gateway","apiVersion":"gateway.networking.k8s.io/v1","status":{"listeners":[{"conditions":[
	  {"type":"Conflicted","status":"True","reason":"FrontendValidationConflict","message":"port 8443 is taken"}]}]}}`
	s := status(run(t, newRequest(fleet, everything(), observed)))
	if msg, _ := s["message"].(string); !strings.Contains(msg, "FrontendValidationConflict: port 8443 is taken") {
		t.Errorf("status = %v", s)
	}
}

func TestTheFileIsValidJSON(t *testing.T) {
	var f File
	b, err := os.ReadFile("testdata/fleet.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &f); err != nil || f.Version != 1 || len(f.Clusters) != 2 || f.Clusters[0].Name != "a" {
		t.Errorf("%+v, %v", f, err)
	}
}
