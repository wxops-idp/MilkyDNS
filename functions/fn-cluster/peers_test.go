package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
)

// peers is the status of every peer, by name.
func peers(rsp *fnv1.RunFunctionResponse) map[string]map[string]any {
	out := map[string]map[string]any{}
	list, _ := statusOf(rsp)["peers"].([]any)
	for _, p := range list {
		m := p.(map[string]any)
		out[m["name"].(string)] = m
	}
	return out
}

func TestShowsWhichPeersCanBeReachedAndWhyNot(t *testing.T) {
	fleet, stranger := newAuthority(t), newAuthority(t)
	nothing := http.NotFoundHandler()
	port := fleet.gateway(nothing, "gw.up.wxops.internal") // on 127.0.0.1
	fleet.gatewayAt("127.0.0.2:"+port, fleet, nothing, "gw.other.wxops.internal")
	stranger.gatewayAt("127.0.0.3:"+port, fleet, nothing, "gw.strange.wxops.internal")
	fleet.gatewayAt("127.0.0.4:"+port, stranger, nothing, "gw.refuses.wxops.internal")

	crt, key := fleet.sign(gpuID, year)
	rsp := scene{crt: crt, key: key, ca: fleet.pem, port: port, xr: remembering(`[{"name":"gpu"},{"name":"quiet"},
	  {"name":"up","address":"127.0.0.1"},{"name":"impostor","address":"127.0.0.2"},{"name":"strange","address":"127.0.0.3"},
	  {"name":"refuses","address":"127.0.0.4"},{"name":"off","address":"127.0.0.5"}]`)}.run(t)

	got := peers(rsp)
	if len(got) != 6 {
		t.Errorf("%d peers, want everyone but this cluster: %v", len(got), got)
	}
	for name, want := range map[string][2]string{
		"up":       {available, ""},
		"quiet":    {noGateway, ""},
		"impostor": {unavailable, "its certificate is wrong"},
		"strange":  {unavailable, "its certificate is wrong"},
		"refuses":  {unavailable, "it refuses this cluster's certificate"},
		"off":      {unavailable, "no connection"},
	} {
		p := got[name]
		reason, _ := p["reason"].(string)
		if p["state"] != want[0] || !strings.HasPrefix(reason, want[1]) || (want[1] == "") != (reason == "") {
			t.Errorf("%s = %v, want %v", name, p, want)
		}
	}
	for name, p := range got {
		if reason, _ := p["reason"].(string); strings.Contains(reason, "->") {
			t.Errorf("%s: the reason changes with every call: %s", name, reason)
		}
	}
}

func TestOneFailureDoesNotTakeAPeerAway(t *testing.T) {
	yesterday := now.Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	was := Peer{Name: "a", State: available, Since: yesterday}
	file := File{Zone: "z", Clusters: []Member{{Name: "a", Address: "127.0.0.1"}}}
	run := func(last Peer, problem string) Peer {
		return checkPeers(t.Context(), nil, problem, "me", "1", file, map[string]Peer{"a": last}, now)[0]
	}

	first := run(was, "down")
	if first.State != available || first.Failures != 1 || first.Since != yesterday || first.Reason != "down" {
		t.Errorf("after one failure: %+v", first)
	}
	second := run(first, "down")
	if second.State != unavailable || second.Since == yesterday {
		t.Errorf("after two failures: %+v", second)
	}
	if third := run(second, "down"); third != second {
		t.Errorf("a peer that stays down must not change the status: %+v, then %+v", second, third)
	}
	if back := next(second, "a", ""); back.State != available || back.Failures != 0 || back.Reason != "" {
		t.Errorf("after one success: %+v", back)
	}
	if unknown := run(Peer{}, "down"); unknown.State != unavailable {
		t.Errorf("a peer never seen before: %+v", unknown)
	}
}

func TestAPeerThatIsDownIsStillRoutedTo(t *testing.T) {
	rsp := offline(t, remembering(three)).run(t) // nobody answers there
	if peers(rsp)["a"]["state"] != unavailable {
		t.Fatalf("peers = %v", peers(rsp))
	}
	composedObject(t, rsp, "peer-a-httproute")
}

func TestLooksAgainSoonWhileAPeerIsDown(t *testing.T) {
	for state, want := range map[string]time.Duration{"up": time.Minute, "down": soon} {
		fleet := newAuthority(t)
		crt, key := fleet.sign(gpuID, year)
		hub := http.NewServeMux()
		hub.Handle("/fleet.json", serve(`{"version":1,"revision":"r","zone":"wxops.internal","trustDomain":"wxops.internal","healthCheck":{"timeout":"100ms"},
		  "clusters":[{"name":"gpu"},{"name":"peer","address":"`+map[string]string{"up": "127.0.0.1", "down": "127.0.0.9"}[state]+`"}]}`))
		s := scene{xr: xcluster, crt: crt, key: key, ca: fleet.pem, port: fleet.gateway(hub, "fleet.wxops.internal", "gw.peer.wxops.internal"), observed: map[string]string{}}
		for n := range s.run(t).GetDesired().GetResources() {
			s.observed[n] = ready
		}
		if got := s.run(t).GetMeta().GetTtl().AsDuration(); got != want {
			t.Errorf("a peer that is %s: runs again after %s, want %s", state, got, want)
		}
	}
}

func TestWithABadCertificateNobodyIsCalled(t *testing.T) {
	s := offline(t, remembering(three))
	s.crt, s.key = newAuthority(t).sign(gpuID, year)
	if reason, _ := peers(s.run(t))["a"]["reason"].(string); !strings.HasPrefix(reason, "this cluster cannot call: ") {
		t.Errorf("reason = %q", reason)
	}
}
