package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

const (
	export = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XServiceExport","metadata":{"name":"vllm","namespace":"ai"},"spec":{"serviceRef":{"port":8000},"allowedClusters":["b","a"]}}`
	joined = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XCluster","metadata":{"name":"gpu"},"spec":{"routes":"GatewayAPI","gatewayServiceRef":{"namespace":"edge","name":"traefik"}},
	  "status":{"zone":"wxops.internal","trustDomain":"wxops.internal","members":[{"name":"a"},{"name":"b"},{"name":"gpu","address":"203.0.113.20"}]}}`
	service   = `{"apiVersion":"v1","kind":"Service","metadata":{"name":"vllm","namespace":"ai"},"spec":{"ports":[{"port":8000}]}}`
	endpoints = `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSlice","endpoints":[{"addresses":["10.0.0.1"],"conditions":{"ready":true}}]}`
	traefik   = `{"apiVersion":"v1","kind":"Service","spec":{"clusterIP":"127.0.0.1"}}`
	host      = "vllm.ai.gpu.wxops.internal"

	yes, no = fnv1.Status_STATUS_CONDITION_TRUE, fnv1.Status_STATUS_CONDITION_FALSE
)

// scene is what the function sees; by default a cluster that has joined, and a gateway that answers as told.
type scene struct {
	xr       string
	required map[string]string
	observed map[string]string
	crt, key []byte
	port     string
}

// sharing is an export whose route exists, in a cluster whose gateway answers every call with this handler.
func sharing(t *testing.T, gateway http.HandlerFunc) scene {
	t.Helper()
	ca := newAuthority(t)
	crt, key := ca.sign("spiffe://wxops.internal/cluster/gpu", year)
	cm, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "data": map[string]string{"ca.crt": string(ca.pem)}})
	return scene{xr: export, crt: crt, key: key, port: ca.gateway(gateway, "gw.gpu.wxops.internal"),
		required: map[string]string{clusterKey: joined, caKey: string(cm), serviceKey: service, endpointsKey: endpoints, traefikKey: traefik},
		observed: map[string]string{"route": `{"apiVersion":"v1","kind":"X","metadata":{"name":"old"}}`, "caller-check": `{"apiVersion":"v1","kind":"X"}`}}
}

// refuses is the plugin.
func refuses(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set(refusedHeader, "caller-check")
	w.WriteHeader(http.StatusForbidden)
}

func answers(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func (s scene) run(t *testing.T) *fnv1.RunFunctionResponse {
	t.Helper()
	req := &fnv1.RunFunctionRequest{
		Observed:          &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(s.xr)}, Resources: map[string]*fnv1.Resource{}},
		Desired:           &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(s.xr)}},
		RequiredResources: map[string]*fnv1.Resources{clusterKey: {}, caKey: {}, serviceKey: {}, endpointsKey: {}, traefikKey: {}},
		Credentials:       map[string]*fnv1.Credentials{},
	}
	for k, v := range s.required {
		req.RequiredResources[k] = &fnv1.Resources{}
		if v == "" {
			continue // asked for, and not found
		}
		req.RequiredResources[k].Items = []*fnv1.Resource{{Resource: resource.MustStructJSON(v)}}
	}
	for k, v := range s.observed {
		req.Observed.Resources[k] = &fnv1.Resource{Resource: resource.MustStructJSON(v)}
	}
	if s.crt != nil {
		req.Credentials[tlsCredential] = &fnv1.Credentials{Source: &fnv1.Credentials_CredentialData{CredentialData: &fnv1.CredentialData{
			Data: map[string][]byte{"tls.crt": s.crt, "tls.key": s.key}}}}
	}
	rsp, err := (&Function{log: logging.NewNopLogger(), now: func() time.Time { return now }, port: s.port}).RunFunction(t.Context(), req)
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

func is(t *testing.T, rsp *fnv1.RunFunctionResponse, kind, reason string, status fnv1.Status) string {
	t.Helper()
	for _, c := range rsp.GetConditions() {
		if c.GetType() == kind {
			if c.GetReason() != reason || c.GetStatus() != status {
				t.Errorf("%s = %s %s (%s), want %s %s", kind, c.GetStatus(), c.GetReason(), c.GetMessage(), status, reason)
			}
			return c.GetMessage()
		}
	}
	t.Errorf("no condition %s", kind)
	return ""
}

func objects(rsp *fnv1.RunFunctionResponse) map[string]map[string]any {
	out := map[string]map[string]any{}
	for n, r := range rsp.GetDesired().GetResources() {
		out[n] = r.GetResource().AsMap()
	}
	return out
}

func statusOf(rsp *fnv1.RunFunctionResponse) map[string]any {
	s, _ := rsp.GetDesired().GetComposite().GetResource().AsMap()["status"].(map[string]any)
	return s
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

func joinedList(v any) string {
	var out []string
	l, _ := v.([]any)
	for _, s := range l {
		out = append(out, s.(string))
	}
	return strings.Join(out, " ")
}

func TestSharesTheServiceBehindTheCallerCheck(t *testing.T) {
	rsp := sharing(t, refuses).run(t)
	route, check := objects(rsp)["route"], objects(rsp)["caller-check"]
	for _, tc := range []struct{ got, want any }{
		{at(route, "metadata", "namespace"), "ai"},
		{at(route, "spec", "hostnames", 0), host},
		{at(route, "spec", "parentRefs", 0, "name"), gatewayName},
		{at(route, "spec", "parentRefs", 0, "sectionName"), "members"},
		{at(route, "spec", "rules", 0, "filters", 0, "extensionRef", "name"), at(check, "metadata", "name")},
		{at(route, "spec", "rules", 0, "backendRefs", 0, "name"), "vllm"},
		{at(route, "spec", "rules", 0, "backendRefs", 0, "port"), float64(8000)},
		{at(route, "spec", "rules", 0, "timeouts", "request"), "0s"},
		{joinedList(at(check, "spec", "plugin", "callercheck", "allowedClusters")), "a b"},
		{at(check, "spec", "plugin", "callercheck", "trustDomain"), "wxops.internal"},
		{statusOf(rsp)["host"], host},
	} {
		if tc.got != tc.want {
			t.Errorf("got %v, want %v", tc.got, tc.want)
		}
	}
	is(t, rsp, "Accepted", "Accepted", yes)
	is(t, rsp, "Protected", "Refuses", yes)
	is(t, rsp, "Available", "Ready", yes)
	if rsp.GetDesired().GetComposite().GetReady() != fnv1.Ready_READY_TRUE || rsp.GetMeta().GetTtl().AsDuration() != time.Minute {
		t.Errorf("ready = %s, again after %s", rsp.GetDesired().GetComposite().GetReady(), rsp.GetMeta().GetTtl().AsDuration())
	}
}

func TestOnlyMembersAreLetIn(t *testing.T) {
	for name, tc := range map[string]struct{ listed, members, allowed, ignored string }{
		"a cluster that left the fleet":              {`["a","b"]`, `[{"name":"a"},{"name":"gpu","address":"x"}]`, "a", "b"},
		"this cluster itself, which must be refused": {`["a","gpu"]`, `[{"name":"a"},{"name":"gpu","address":"x"}]`, "a", "gpu"},
		"a member that is not listed":                {`["a"]`, `[{"name":"a"},{"name":"b"},{"name":"gpu","address":"x"}]`, "a", ""},
		"nobody listed":                              {`[]`, `[{"name":"a"},{"name":"gpu","address":"x"}]`, "", ""},
		"twice":                                      {`["a","a"]`, `[{"name":"a"},{"name":"gpu","address":"x"}]`, "a", ""},
	} {
		s := sharing(t, refuses)
		s.xr = strings.Replace(export, `["b","a"]`, tc.listed, 1)
		s.required[clusterKey] = strings.Replace(joined, `[{"name":"a"},{"name":"b"},{"name":"gpu","address":"203.0.113.20"}]`, tc.members, 1)
		rsp := s.run(t)
		if got := joinedList(at(objects(rsp)["caller-check"], "spec", "plugin", "callercheck", "allowedClusters")); got != tc.allowed {
			t.Errorf("%s: the caller check lets in %q, want %q", name, got, tc.allowed)
		}
		if st := statusOf(rsp); joinedList(st["allowed"]) != tc.allowed || joinedList(st["ignored"]) != tc.ignored {
			t.Errorf("%s: status = %v", name, st)
		}
	}
}

func TestIsProtectedOnlyIfACallWasSeenToBeRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		gateway http.HandlerFunc
		change  func(*scene)
		reason  string
		message string
	}{
		"the service answers":             {answers(200), nil, "Open", "NOT protected"},
		"the application's own 403":       {answers(403), nil, "Open", "NOT protected"},
		"Traefik does not know the route": {answers(404), nil, "NotServed", "without the caller check"},
		"Traefik cannot load the route":   {answers(500), nil, "NotServed", "answers 500"},
		"the route is not there yet":      {refuses, func(s *scene) { delete(s.observed, "route") }, "NotServed", "creating the route"},
		"nobody answers at the gateway":   {refuses, func(s *scene) { s.port = "1" }, "CannotCheck", "cannot call this cluster's own gateway"},
		"this cluster has no certificate": {refuses, func(s *scene) { s.crt = nil }, "CannotCheck", "certificate is missing"},
		"Traefik's Service has no ClusterIP": {refuses, func(s *scene) {
			s.required[traefikKey] = `{"apiVersion":"v1","kind":"Service","spec":{"clusterIP":"None"}}`
		}, "CannotCheck", "no ClusterIP"},
	} {
		s := sharing(t, tc.gateway)
		if tc.change != nil {
			tc.change(&s)
		}
		rsp := s.run(t)
		if msg := is(t, rsp, "Protected", tc.reason, no); !strings.Contains(msg, tc.message) {
			t.Errorf("%s: %q, want %q", name, msg, tc.message)
		}
		if rsp.GetDesired().GetComposite().GetReady() != fnv1.Ready_READY_FALSE || rsp.GetMeta().GetTtl().AsDuration() != soon {
			t.Errorf("%s: it is ready, or does not look again soon", name)
		}
	}
}

func TestTheCheckCallsTheExportAndNothingOfIt(t *testing.T) {
	var asked, path string
	sharing(t, func(w http.ResponseWriter, r *http.Request) { asked, path = r.Host, r.URL.Path; refuses(w, r) }).run(t)
	if asked != host || path != "/.well-known/milkydns" {
		t.Errorf("called %s%s", asked, path)
	}
}

func TestSaysWhyAServiceCannotBeShared(t *testing.T) {
	cluster := func(old, updated string) func(*scene) {
		return func(s *scene) { s.required[clusterKey] = strings.Replace(joined, old, updated, 1) }
	}
	kept, gone, served := []string{"caller-check", "route"}, []string{}, []string{"caller-check", "route"}
	for name, tc := range map[string]struct {
		change  func(*scene)
		reason  string
		message string
		left    []string
	}{
		"no XCluster":                   {func(s *scene) { delete(s.required, clusterKey) }, "NoCluster", "must have one XCluster", kept},
		"not joined yet":                {cluster(`"zone":"wxops.internal",`, ""), "NotJoined", "has not joined", kept},
		"no longer in the fleet":        {cluster(`"members":[{"name":"a"},{"name":"b"},{"name":"gpu","address":"203.0.113.20"}]`, `"members":[]`), "NotAMember", "does not list gpu", gone},
		"no gateway in the fleet":       {cluster(`,"address":"203.0.113.20"`, ""), "NoGateway", "without a gateway address", gone},
		"routes: IngressRoute":          {cluster("GatewayAPI", "IngressRoute"), "NeedsGatewayAPI", "routes: GatewayAPI", gone},
		"a name that DNS does not have": {func(s *scene) { s.xr = strings.Replace(export, `"vllm"`, `"v.llm"`, 1) }, "BadName", "cannot be a name in DNS", gone},
		"a name too long for a label":   {func(s *scene) { s.xr = strings.Replace(export, `"vllm"`, `"`+strings.Repeat("x", 55)+`"`, 1) }, "BadName", "at most 54", gone},
		"no Service":                    {func(s *scene) { delete(s.required, serviceKey) }, "NoService", "ai/vllm does not exist", served},
		"no such port":                  {func(s *scene) { s.required[serviceKey] = strings.Replace(service, "8000", "80", 1) }, "NoService", "has no port 8000", served},
	} {
		s := sharing(t, refuses)
		tc.change(&s)
		rsp := s.run(t)
		if msg := is(t, rsp, "Accepted", tc.reason, no); !strings.Contains(msg, tc.message) {
			t.Errorf("%s: %q, want %q", name, msg, tc.message)
		}
		left := []string{}
		for n := range objects(rsp) {
			left = append(left, n)
		}
		if slices.Sort(left); !slices.Equal(left, tc.left) {
			t.Errorf("%s: objects = %v, want %v", name, left, tc.left)
		}
	}
}

func TestSaysWhenNoPodIsReady(t *testing.T) {
	s := sharing(t, refuses)
	s.required[endpointsKey] = strings.Replace(endpoints, `"ready":true`, `"ready":false`, 1)
	if msg := is(t, s.run(t), "Available", "NoEndpoint", no); !strings.Contains(msg, "ai/vllm has no ready pod") {
		t.Errorf("message = %q", msg)
	}
}

func TestTheServiceMayHaveAnotherName(t *testing.T) {
	s := sharing(t, refuses)
	s.xr = strings.Replace(export, `{"port":8000}`, `{"name":"vllm-v2","port":8000}`, 1)
	rsp := s.run(t)
	if rsp.GetRequirements().GetResources()[serviceKey].GetMatchName() != "vllm-v2" || at(objects(rsp)["route"], "spec", "rules", 0, "backendRefs", 0, "name") != "vllm-v2" {
		t.Error("the route does not lead to the Service named")
	}
	if statusOf(rsp)["host"] != host {
		t.Errorf("host = %v: the name others call is the export's", statusOf(rsp)["host"])
	}
}

func TestTheTeamsMiddlewareComesAfterTheCallerCheck(t *testing.T) {
	s := sharing(t, refuses)
	s.xr = strings.Replace(export, `"allowedClusters"`, `"extensionRefs":[{"group":"traefik.io","kind":"Middleware","name":"limit"},{"group":"traefik.io","kind":"Middleware","name":"log"}],"allowedClusters"`, 1)
	s.required[extensionKey+"limit"], s.required[extensionKey+"log"] = `{"apiVersion":"traefik.io/v1alpha1","kind":"Middleware"}`, `{"apiVersion":"traefik.io/v1alpha1","kind":"Middleware"}`
	rsp := s.run(t)
	is(t, rsp, "Accepted", "Accepted", yes)
	for i, want := range []any{at(objects(rsp)["caller-check"], "metadata", "name"), "limit", "log", nil} {
		if got := at(objects(rsp)["route"], "spec", "rules", 0, "filters", i, "extensionRef", "name"); got != want {
			t.Errorf("filter %d = %v, want %v", i, got, want)
		}
	}
	s.required[extensionKey+"log"] = ""
	if msg := is(t, s.run(t), "Accepted", "NoExtension", no); !strings.Contains(msg, "Middleware ai/log does not exist") {
		t.Errorf("message = %q", msg)
	}
}

func TestIsolationClosesThePodsToAllButTheGatewayAndTheCallersNamed(t *testing.T) {
	s := sharing(t, refuses)
	if objects(s.run(t))["isolation"] != nil {
		t.Error("a NetworkPolicy that nobody asked for")
	}
	s.xr = strings.Replace(export, `"allowedClusters"`, `"isolation":{"allowFrom":[{"namespaceSelector":{"matchLabels":{"team":"monitoring"}}},{"podSelector":{}}]},"allowedClusters"`, 1)
	s.required[serviceKey] = `{"apiVersion":"v1","kind":"Service","spec":{"selector":{"app":"vllm"},"ports":[{"port":8000,"targetPort":"api"}]}}`
	s.required[traefikKey] = `{"apiVersion":"v1","kind":"Service","spec":{"clusterIP":"127.0.0.1","selector":{"app":"traefik"}}}`
	rsp := s.run(t)
	policy := at(objects(rsp)["isolation"], "spec")
	for _, tc := range []struct{ got, want any }{
		{at(policy, "podSelector", "matchLabels", "app"), "vllm"},
		{at(policy, "ingress", 0, "from", 0, "podSelector", "matchLabels", "app"), "traefik"},
		{at(policy, "ingress", 0, "from", 0, "namespaceSelector", "matchLabels", "kubernetes.io/metadata.name"), "edge"},
		{at(policy, "ingress", 0, "ports", 0, "port"), "api"},
		{at(policy, "ingress", 1, "from", 0, "namespaceSelector", "matchLabels", "team"), "monitoring"},
		{at(policy, "ingress", 1, "from", 0, "podSelector"), nil},
		{at(policy, "ingress", 1, "from", 1, "podSelector") != nil, true},
		{at(policy, "ingress", 1, "ports"), nil},
	} {
		if tc.got != tc.want {
			t.Errorf("got %v, want %v in %v", tc.got, tc.want, policy)
		}
	}

	s.required[serviceKey] = service // it selects no pods
	is(t, s.run(t), "Accepted", "CannotIsolate", no)
	s.observed["isolation"] = `{"apiVersion":"networking.k8s.io/v1","kind":"NetworkPolicy","metadata":{"name":"milkydns-vllm"},"spec":{"podSelector":{}}}`
	if objects(s.run(t))["isolation"] == nil {
		t.Error("the pods were opened because the Service was gone for a moment")
	}
}
