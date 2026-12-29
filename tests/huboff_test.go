//go:build e2e

package tests

import (
	"testing"
	"time"
)

func TestWithTheHubOffTheFleetWorksOn(t *testing.T) {
	needsTwoClusters(t)
	inFleet(t, "GatewayAPI")
	revision := field(t, "xcluster/a", ".status.revision")()

	// Crossplane would start the hub's server again: pause the XFleet first.
	kubectl(t, "annotate", "xfleet", "wxops", "crossplane.io/paused=true")
	t.Cleanup(func() { kubectl(t, "annotate", "xfleet", "wxops", "crossplane.io/paused-") })
	kubectl(t, "-n", "milkydns-system", "scale", "deploy/milkydns-fleet", "--replicas=0")
	hub := func() string { nudge(t, "a"); return reason(t, "a", "HubReachable")() }
	eventually(t, time.Minute, "False PullFailed", hub)

	works := func(when string) {
		t.Helper()
		eventually(t, time.Minute, "True LastList", func() string { nudge(t, "a"); return reason(t, "a", "Joined")() })
		eventually(t, time.Minute, "True Rendered", func() string { nudge(t, "a"); return reason(t, "a", "RoutesReady")() })
		eventually(t, time.Minute, "200", func() string { return code(t, "whoami.demo.gpu") })
		eventually(t, time.Minute, "Available", sees(t, "gpu"))
		if got := field(t, "xcluster/a", ".status.revision")(); got != revision {
			t.Errorf("%s: revision = %q, want the last one, %q", when, got, revision)
		}
	}
	works("hub off")

	kubectl(t, "-n", "traefik", "rollout", "restart", "deploy/traefik")
	kubectl(t, "-n", "traefik", "rollout", "status", "deploy/traefik", "--timeout=90s")
	works("hub off, Traefik restarted")

	kubectl(t, "-n", "crossplane-system", "delete", "pods", "--all", "--wait=true", "--timeout=60s")
	kubectl(t, "-n", "crossplane-system", "wait", "deploy", "--all", "--for=condition=Available", "--timeout=120s")
	works("hub off, Crossplane and its functions restarted")

	kubectl(t, "annotate", "xfleet", "wxops", "crossplane.io/paused-")
	eventually(t, 3*time.Minute, "True Pulled", hub)
}
