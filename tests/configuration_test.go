//go:build e2e

package tests

import "testing"

func TestConfigurationIsInstalledAndHealthy(t *testing.T) {
	kubectl(t, "wait", "configuration/myproject", "--for=condition=Installed", "--timeout=5m")
	kubectl(t, "wait", "configuration/myproject", "--for=condition=Healthy", "--timeout=5m")
}
