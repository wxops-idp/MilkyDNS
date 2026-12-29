//go:build e2e

package tests

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// sees is what cluster a's status says of a peer: its state, and how its reason starts.
func sees(t *testing.T, name string) func() string {
	return func() string {
		t.Helper()
		nudge(t, "a")
		var peers []struct{ Name, State, Reason string }
		if err := json.Unmarshal([]byte(field(t, "xcluster/a", ".status.peers")()), &peers); err != nil {
			return err.Error()
		}
		for _, p := range peers {
			if p.Name == name {
				reason, _, _ := strings.Cut(p.Reason, ":")
				return strings.TrimSpace(p.State + " " + reason)
			}
		}
		return "not listed"
	}
}

// trusts makes the gateway of gpu ask for certificates of one CA.
func trusts(t *testing.T, ca string) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"data": map[string]string{"ca.crt": read(t, "certs", ca+".crt")}})
	if err != nil {
		t.Fatal(err)
	}
	peer(t, "-n", "milkydns-system", "patch", "configmap", "milkydns-fleet-ca", "--type=merge", "-p", string(b))
}

// proves makes the gateway of gpu present one certificate.
func proves(t *testing.T, name string) {
	t.Helper()
	b64 := func(file string) string { return base64.StdEncoding.EncodeToString([]byte(read(t, "certs", file))) }
	peer(t, "-n", "milkydns-system", "patch", "secret", "milkydns-cluster-tls", "--type=merge", "-p", `{"data":{"tls.crt":"`+b64(name+".crt")+`","tls.key":"`+b64(name+".key")+`"}}`)
}

func TestShowsWhoCanBeReachedAndWhyNot(t *testing.T) {
	needsTwoClusters(t)
	inFleet(t, "GatewayAPI")
	eventually(t, time.Minute, "Available", sees(t, "gpu"))
	eventually(t, time.Minute, "Unavailable its certificate is wrong", sees(t, "bank"))

	t.Run("a peer that refuses this cluster's certificate", func(t *testing.T) {
		t.Cleanup(func() { trusts(t, "fleet") })
		trusts(t, "stranger")
		eventually(t, time.Minute, "Unavailable it refuses this cluster's certificate", sees(t, "gpu"))
	})
	eventually(t, time.Minute, "Available", sees(t, "gpu"))

	t.Run("a peer with a certificate of another CA", func(t *testing.T) {
		t.Cleanup(func() { proves(t, "gpu") })
		proves(t, "stranger-a")
		eventually(t, time.Minute, "Unavailable its certificate is wrong", sees(t, "gpu"))
	})
	eventually(t, time.Minute, "Available", sees(t, "gpu"))

	t.Run("a peer that is switched off", func(t *testing.T) {
		t.Cleanup(func() {
			peer(t, "-n", "traefik", "scale", "deploy/traefik", "--replicas=1")
			peer(t, "-n", "traefik", "rollout", "status", "deploy/traefik", "--timeout=60s")
		})
		peer(t, "-n", "traefik", "scale", "deploy/traefik", "--replicas=0")
		eventually(t, time.Minute, "Unavailable no connection", sees(t, "gpu"))
		// Traefik finishes the connections it still has before it goes.
		eventually(t, time.Minute, "a gateway error", func() string {
			if got := code(t, "whoami.demo.gpu"); got != "502" && got != "504" {
				return got
			}
			return "a gateway error"
		})
	})
	eventually(t, time.Minute, "Available", sees(t, "gpu"))
	eventually(t, 30*time.Second, "200", func() string { return code(t, "whoami.demo.gpu") })
}
