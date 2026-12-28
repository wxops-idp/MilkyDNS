//go:build e2e

package tests

import (
	"strings"
	"testing"
	"time"
)

func TestASeparateClusterJoinsAndBothReachEachOther(t *testing.T) {
	needsTwoClusters(t)
	inFleet(t, "GatewayAPI")
	eventually(t, time.Minute, "True Listed", func() string { return peerReason(t, "Joined") })
	eventually(t, time.Minute, field(t, "xfleet/wxops", ".status.revision")(), func() string {
		peerReason(t, "Joined")
		return peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.revision}")
	})
	eventually(t, time.Minute, "Available", func() string {
		peerReason(t, "Joined")
		return peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.peers[?(@.name=='a')].state}")
	})
	eventually(t, time.Minute, "Available", sees(t, "gpu"))

	// The other way too: from gpu, through its own Traefik, to a's gateway, which exports nothing yet and says so.
	callFromPeer(t, "404", "whoami.demo.a.wxops.internal")

	// Leaving: the hub takes gpu off the list, and gpu finds out by itself.
	kubectl(t, "patch", "xfleet", "wxops", "--type=json", "-p", `[{"op":"replace","path":"/spec/clusters/1/name","value":"other"}]`)
	eventually(t, 2*time.Minute, "False NotListed", func() string { return peerReason(t, "Joined") })
	eventually(t, 20*time.Second, "no way to its former peers", func() string {
		if got := peer(t, "-n", "milkydns-system", "get", "httproute", "-o", "name"); strings.Contains(got, "peer-") {
			return got
		}
		return "no way to its former peers"
	})
}

// callFromPeer calls a name from a pod in gpu that asks MilkyDNS's DNS, until it gets the answer wanted.
func callFromPeer(t *testing.T, want, name string) {
	t.Helper()
	dns := peer(t, "get", "xcluster", "gpu", "-o", "jsonpath={.status.dnsAddress}")
	peer(t, "-n", "demo", "delete", "pod", "caller", "--ignore-not-found")
	peer(t, "-n", "demo", "run", "caller", "--image=curlimages/curl:8.11.1", "--overrides", `{"spec":{"dnsPolicy":"None","terminationGracePeriodSeconds":0,`+
		`"dnsConfig":{"nameservers":["`+dns+`"]}}}`, "--command", "--", "sleep", "infinity")
	t.Cleanup(func() { peer(t, "-n", "demo", "delete", "pod", "caller", "--ignore-not-found") })
	peer(t, "-n", "demo", "wait", "pod/caller", "--for=condition=Ready", "--timeout=60s")
	eventually(t, 45*time.Second, want, func() string {
		return peer(t, "-n", "demo", "exec", "caller", "--", "curl", "-s", "-m", "10", "-o", "/dev/null", "-w", "%{http_code}", "http://"+name)
	})
}
