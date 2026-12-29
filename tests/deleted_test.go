//go:build e2e

package tests

import (
	"testing"
	"time"
)

func TestWithoutItsXClusterNothingIsSharedAndItComesBackWithIt(t *testing.T) {
	inFleet(t, "GatewayAPI")
	openShop(t)
	apply(t, export("gpu"))
	eventually(t, 2*time.Minute, "True Refuses", exported(t, "Protected"))
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))

	kubectl(t, "delete", "xcluster", "a", "--cascade=foreground", "--timeout=90s")
	eventually(t, time.Minute, "False NoCluster", exported(t, "Accepted"))
	eventually(t, 30*time.Second, "404 Not Found", member(t, "gpu"))                        // Traefik loads a change within about 2 seconds
	eventually(t, time.Minute, "000", func() string { return code(t, "whoami.demo.bank") }) // the cluster's DNS remembers an answer for 30 seconds

	apply(t, xcluster(t, "a", "GatewayAPI"))
	eventually(t, 3*time.Minute, "True Refuses", exported(t, "Protected"))
	eventually(t, 30*time.Second, "200 OK", member(t, "gpu"))
}
