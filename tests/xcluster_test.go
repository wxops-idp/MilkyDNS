//go:build e2e

package tests

import (
	"encoding/base64"
	"testing"
	"time"
)

func xcluster(t *testing.T, name, routes string) string {
	return `
apiVersion: wxops.cloud/v1alpha1
kind: XCluster
metadata: {name: ` + name + `}
spec:
  hub: {host: fleet.wxops.internal, address: ` + read(t, "hub.address") + `}
  routes: ` + routes + `
  gatewayServiceRef: {namespace: traefik, name: traefik}
`
}

// reason is a condition's status and reason, such as "True Listed".
func reason(t *testing.T, name, kind string) func() string {
	at := ".status.conditions[?(@.type=='" + kind + "')]"
	return field(t, "xcluster/"+name, at+".status}{' '}{"+at+".reason")
}

// certificate stores a certificate of the test set-up as this cluster's own.
func certificate(t *testing.T, name string) {
	t.Helper()
	b64 := func(file string) string { return base64.StdEncoding.EncodeToString([]byte(read(t, "certs", file))) }
	kubectl(t, "-n", "milkydns-system", "patch", "secret", "milkydns-cluster-tls", "--type=merge", "-p",
		`{"data":{"tls.crt":"`+b64(name+".crt")+`","tls.key":"`+b64(name+".key")+`"}}`)
}

func TestAClusterJoinsAndSaysWhyWhenItCannot(t *testing.T) {
	apply(t, xfleet(t, "GatewayAPI"))
	apply(t, xcluster(t, "a", "GatewayAPI"))
	eventually(t, 2*time.Minute, "True Listed", reason(t, "a", "Joined"))
	eventually(t, time.Minute, field(t, "xfleet/wxops", ".status.revision")(), field(t, "xcluster/a", ".status.revision"))
	if got := field(t, "xcluster/a", ".status.members[*].name")(); got != "a gpu" {
		t.Errorf("members = %q", got)
	}

	t.Run("with another cluster's certificate", func(t *testing.T) {
		t.Cleanup(func() { certificate(t, "a") })
		certificate(t, "gpu")
		eventually(t, 90*time.Second, "False BadCertificate", reason(t, "a", "Joined"))
	})
	eventually(t, time.Minute, "True Listed", reason(t, "a", "Joined"))

	t.Run("once the fleet no longer lists it", func(t *testing.T) {
		kubectl(t, "patch", "xfleet", "wxops", "--type=json", "-p", `[{"op":"replace","path":"/spec/clusters/0/name","value":"z"}]`)
		eventually(t, 2*time.Minute, "False NotListed", reason(t, "a", "Joined"))
	})
}
