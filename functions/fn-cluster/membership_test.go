package main

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

const (
	xcluster = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XCluster","metadata":{"name":"gpu"},"spec":{"hub":{"host":"fleet.wxops.internal","address":"127.0.0.1"},
  "routes":"GatewayAPI","className":"traefik","gatewayServiceRef":{"namespace":"edge","name":"traefik"},"dns":{"image":"registry.example.com/coredns:v1"}}}`
	gpuID = "spiffe://wxops.internal/cluster/gpu"
)

// ready is any object, with everything a ready one can say.
const ready = `{"apiVersion":"v1","kind":"X","spec":{"clusterIP":"10.96.0.9"},"status":{"conditions":[{"type":"Available","status":"True"},{"type":"Programmed","status":"True"}],
  "parents":[{"conditions":[{"type":"Accepted","status":"True"}]}]}}`

// fromFleet is the list fn-fleet really writes.
func fromFleet(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../fn-fleet/testdata/fleet.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func remembering(list string) string {
	return strings.Replace(xcluster, `"spec"`, `"status":{"zone":"wxops.internal","trustDomain":"wxops.internal","revision":"old","healthCheckTimeout":"50ms","members":`+list+`},"spec"`, 1)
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

func statusOf(rsp *fnv1.RunFunctionResponse) map[string]any {
	s, _ := rsp.GetDesired().GetComposite().GetResource().AsMap()["status"].(map[string]any)
	return s
}

const yes, no = fnv1.Status_STATUS_CONDITION_TRUE, fnv1.Status_STATUS_CONDITION_FALSE

func member(t *testing.T, list string) scene {
	t.Helper()
	ca := newAuthority(t)
	crt, key := ca.sign(gpuID, year)
	return scene{xr: xcluster, crt: crt, key: key, ca: ca.pem, port: ca.gateway(serve(list), "fleet.wxops.internal")}
}

func TestJoinsWithTheListOfTheHub(t *testing.T) {
	rsp := member(t, fromFleet(t)).run(t)
	is(t, rsp, "Joined", "Listed", yes)
	is(t, rsp, "HubReachable", "Pulled", yes)
	s := statusOf(rsp)
	members, _ := s["members"].([]any)
	if s["zone"] != "wxops.internal" || s["revision"] != "9acb8a48a3d1" || len(members) != 2 || members[1].(map[string]any)["address"] != "203.0.113.20" {
		t.Errorf("status = %v", s)
	}
}

func TestRunsEveryMinuteOnceAllIsWell(t *testing.T) {
	s := member(t, fromFleet(t))
	s.observed = map[string]string{}
	for n := range s.run(t).GetDesired().GetResources() {
		s.observed[n] = ready
	}
	rsp := s.run(t)
	is(t, rsp, "RoutesReady", "Rendered", yes)
	if ttl := rsp.GetMeta().GetTtl().AsDuration(); ttl != time.Minute || rsp.GetDesired().GetComposite().GetReady() != fnv1.Ready_READY_TRUE {
		t.Errorf("runs again after %s, ready %s", ttl, rsp.GetDesired().GetComposite().GetReady())
	}
	if statusOf(rsp)["dnsAddress"] != "10.96.0.9" {
		t.Errorf("status = %v", statusOf(rsp))
	}
}

func TestSaysWhyItCannotJoin(t *testing.T) {
	for name, tc := range map[string]struct {
		change  func(*testing.T, *scene)
		reason  string
		message string
	}{
		"no certificate":                     {func(_ *testing.T, s *scene) { s.crt = nil }, "NoCertificate", "Secret milkydns-system/milkydns-cluster-tls"},
		"no fleet CA":                        {func(_ *testing.T, s *scene) { s.ca = nil }, "NoFleetCA", "ConfigMap milkydns-system/milkydns-fleet-ca"},
		"the certificate of another cluster": {func(_ *testing.T, s *scene) { s.xr = strings.Replace(xcluster, `"gpu"`, `"a"`, 1) }, "BadCertificate", "not for cluster a"},
		"a certificate of another CA":        {func(t *testing.T, s *scene) { s.crt, s.key = newAuthority(t).sign(gpuID, year) }, "BadCertificate", "did not sign"},
		"a certificate without a cluster's name": {func(t *testing.T, s *scene) {
			ca := newAuthority(t)
			s.ca = ca.pem
			s.crt, s.key = ca.sign("", year)
		}, "BadCertificate", "0 URI names"},
		"an expired certificate": {func(t *testing.T, s *scene) {
			ca := newAuthority(t)
			s.ca = ca.pem
			s.crt, s.key = ca.sign(gpuID, time.Minute)
		}, "BadCertificate", "expired on"},
		"nobody at the hub's address": {func(_ *testing.T, s *scene) { s.port = "1" }, "NeverPulled", "never pulled"},
	} {
		t.Run(name, func(t *testing.T) {
			s := member(t, fromFleet(t))
			tc.change(t, &s)
			rsp := s.run(t)
			if msg := is(t, rsp, "Joined", tc.reason, no); !strings.Contains(msg, tc.message) {
				t.Errorf("message = %q, want %q", msg, tc.message)
			}
			if ttl := rsp.GetMeta().GetTtl().AsDuration(); ttl != soon {
				t.Errorf("runs again after %s, want %s", ttl, soon)
			}
		})
	}
}

func TestAClusterThatIsNotListedHasLeft(t *testing.T) {
	s := member(t, strings.Replace(fromFleet(t), `"gpu"`, `"other"`, 1))
	s.xr = remembering(`[{"name":"a"},{"name":"gpu","address":"203.0.113.20"}]`)
	rsp := s.run(t)
	is(t, rsp, "Joined", "NotListed", no)
	is(t, rsp, "HubReachable", "Pulled", yes)
	if m, _ := statusOf(rsp)["members"].([]any); len(m) != 0 {
		t.Errorf("still knows %v", m)
	}
}

func TestTheLastListStaysInUseWithoutAGoodNewOne(t *testing.T) {
	last := remembering(`[{"name":"a","address":"203.0.113.10"},{"name":"gpu","address":"203.0.113.20"}]`)
	good := fromFleet(t)
	for name, tc := range map[string]struct {
		hub  func(authority) string
		want string
	}{
		"the hub is off":              {func(authority) string { return "1" }, "refused"},
		"the hub proves another name": {func(a authority) string { return a.gateway(serve(good), "gw.a.wxops.internal") }, "valid for gw.a.wxops.internal"},
		"the hub answers an error":    {func(a authority) string { return a.gateway(http.NotFoundHandler(), "fleet.wxops.internal") }, "404"},
		"the list is cut short":       {func(a authority) string { return a.gateway(serve(good[:50]), "fleet.wxops.internal") }, "not valid"},
		"the list is of a later version": {func(a authority) string {
			return a.gateway(serve(strings.Replace(good, `"version": 1`, `"version": 2`, 1)), "fleet.wxops.internal")
		}, "version 2"},
		"the list is of another zone": {func(a authority) string {
			return a.gateway(serve(strings.Replace(good, `"zone": "wxops.internal"`, `"zone": "x.internal"`, 1)), "fleet.wxops.internal")
		}, "x.internal"},
		"the list is of another trust domain": {func(a authority) string {
			return a.gateway(serve(strings.Replace(good, `"trustDomain": "wxops.internal"`, `"trustDomain": "x"`, 1)), "fleet.wxops.internal")
		}, "trust domain is x"},
		"a cluster is listed twice": {func(a authority) string {
			return a.gateway(serve(strings.Replace(good, `"name": "a"`, `"name": "gpu"`, 1)), "fleet.wxops.internal")
		}, "listed twice"},
		"a name would break a route": {func(a authority) string {
			return a.gateway(serve(strings.Replace(good, `"name": "a"`, "\"name\": \"a`) || Host(`x\"", 1)), "fleet.wxops.internal")
		}, "not a cluster name"},
		"an address is not an address": {func(a authority) string {
			return a.gateway(serve(strings.Replace(good, "203.0.113.20", "gw.evil.example", 1)), "fleet.wxops.internal")
		}, "not an IP address"},
	} {
		t.Run(name, func(t *testing.T) {
			ca := newAuthority(t)
			crt, key := ca.sign(gpuID, year)
			rsp := scene{xr: last, crt: crt, key: key, ca: ca.pem, port: tc.hub(ca)}.run(t)
			if msg := is(t, rsp, "HubReachable", "PullFailed", no); !strings.Contains(msg, tc.want) {
				t.Errorf("message = %q, want %q", msg, tc.want)
			}
			is(t, rsp, "Joined", "LastList", yes)
			s := statusOf(rsp)
			if m, _ := s["members"].([]any); len(m) != 2 || s["revision"] != "old" {
				t.Errorf("the last list was not kept: %v", s)
			}
		})
	}
}

func TestWarnsBeforeTheCertificateExpires(t *testing.T) {
	day := 24 * time.Hour
	for name, tc := range map[string]struct {
		life, left time.Duration
		want       bool
	}{
		"a year, 31 days left":                                 {365 * day, 31 * day, false},
		"a year, 29 days left":                                 {365 * day, 29 * day, true},
		"30 days, 9 left: cert-manager has just renewed at 10": {30 * day, 9 * day, false},
		"30 days, 7 left: a quarter, so nobody renewed":        {30 * day, 7 * day, true},
		"an hour, 14 minutes left":                             {time.Hour, 14 * time.Minute, true},
	} {
		ca := newAuthority(t)
		crt, key := ca.sign(gpuID, tc.life)
		id, _ := NewIdentity("gpu", crt, key, ca.pem, now.Add(-time.Hour).Add(tc.life-tc.left))
		if id.ExpiresSoon != tc.want {
			t.Errorf("%s: warns = %v", name, id.ExpiresSoon)
		}
	}
}

func TestAsksForTheFleetCABeforeCallingAnyone(t *testing.T) {
	req := &fnv1.RunFunctionRequest{Observed: &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xcluster)}}}
	rsp, err := (&Function{}).RunFunction(t.Context(), req)
	if err != nil || rsp.GetRequirements().GetResources()[caKey].GetMatchName() != caName || len(rsp.GetConditions()) != 0 {
		t.Errorf("requirements = %v, conditions = %v, %v", rsp.GetRequirements(), rsp.GetConditions(), err)
	}
}
