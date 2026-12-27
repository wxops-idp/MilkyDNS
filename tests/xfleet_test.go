//go:build e2e

package tests

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

// xfleet lists a, gpu and whatever is added.
func xfleet(t *testing.T, routes string, more ...string) string {
	return `
apiVersion: wxops.cloud/v1alpha1
kind: XFleet
metadata: {name: wxops}
spec:
  zone: wxops.internal
  trustDomain: wxops.internal
  clusters:
    - name: a
    - name: gpu
      gateway: {address: ` + read(t, "gpu.address") + `}` + strings.Join(more, "") + `
  routes: ` + routes + `
  gatewayServiceRef: {namespace: traefik, name: traefik}
`
}

func TestTheHubServesTheListToMembersOnly(t *testing.T) {
	for _, routes := range []string{"GatewayAPI", "IngressRoute"} {
		t.Run(routes, func(t *testing.T) {
			apply(t, xfleet(t, routes))
			eventually(t, 2*time.Minute, "true", field(t, "xfleet/wxops", ".status.ready"))
			hub := read(t, "hub.address")
			get := func(certificate, path string) (int, string) {
				rsp, err := as(t, certificate, hub).Get("https://fleet.wxops.internal" + path)
				if err != nil {
					return 0, err.Error()
				}
				defer func() { _ = rsp.Body.Close() }()
				b, _ := io.ReadAll(rsp.Body)
				return rsp.StatusCode, string(b)
			}

			var list struct {
				Revision string
				Clusters []struct{ Name, Address string }
			}
			// Traefik reads new routes a moment after Kubernetes accepts them.
			eventually(t, 20*time.Second, "served", func() string {
				code, body := get("gpu", "/fleet.json")
				if code == 200 && json.Unmarshal([]byte(body), &list) == nil {
					return "served"
				}
				return body
			})
			if len(list.Clusters) != 2 || list.Clusters[1].Address != read(t, "gpu.address") || list.Revision != field(t, "xfleet/wxops", ".status.revision")() {
				t.Errorf("list = %+v", list)
			}
			for certificate, who := range map[string]string{"": "a caller without a certificate", "stranger-a": "a certificate of another CA"} {
				if code, body := get(certificate, "/fleet.json"); code != 0 || !strings.Contains(body, "tls") {
					t.Errorf("%s was not refused in the TLS handshake: %d %s", who, code, body)
				}
			}
			if code, _ := get("gpu", "/healthz"); code != 404 {
				t.Errorf("another path than the list answers %d", code)
			}
		})
	}
}
