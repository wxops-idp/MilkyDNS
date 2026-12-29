//go:build e2e

package tests

import (
	"strings"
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
	if got := member(t, "gpu")(); strings.HasPrefix(got, "200") {
		t.Errorf("still shared: %s", got)
	}
	t.Logf("a member gets: %s; a pod's call out: %s", member(t, "gpu")(), code(t, "whoami.demo.bank"))
	if got := code(t, "whoami.demo.bank"); got != "000" {
		t.Errorf("a fleet name still resolves, and gets %s", got)
	}

	apply(t, xcluster(t, "a", "GatewayAPI"))
	eventually(t, 3*time.Minute, "True Refuses", exported(t, "Protected"))
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))
}
