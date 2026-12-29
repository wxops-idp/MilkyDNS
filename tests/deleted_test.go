//go:build e2e

package tests

import (
	"testing"
	"time"
)

func TestWithoutItsXClusterNothingIsSharedAndItComesBackWithIt(t *testing.T) {
	inFleet(t, "GatewayAPI")
	apply(t, shop)
	kubectl(t, "-n", "shop", "wait", "pod/web", "--for=condition=Ready", "--timeout=3m")
	apply(t, export("gpu"))
	eventually(t, 2*time.Minute, "True Refuses", exported(t, "Protected"))
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))

	kubectl(t, "delete", "xcluster", "a", "--cascade=foreground", "--timeout=90s")
	eventually(t, time.Minute, "False NoCluster", exported(t, "Accepted"))
	eventually(t, 10*time.Second, "404 Not Found", member(t, "gpu")) // Traefik loads a change within about 2 seconds
	t.Logf("a member gets: %s; a pod's call out: %s", member(t, "gpu")(), code(t, "whoami.demo.bank"))
	if got := code(t, "whoami.demo.bank"); got != "000" {
		t.Errorf("a fleet name still resolves, and gets %s", got)
	}

	apply(t, xcluster(t, "a", "GatewayAPI"))
	eventually(t, 3*time.Minute, "True Refuses", exported(t, "Protected"))
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))
}
