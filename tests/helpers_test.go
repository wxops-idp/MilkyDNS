//go:build e2e

// Helpers for the end-to-end tests, which run against the control plane of `make run`.
package tests

import (
	"os/exec"
	"strings"
	"testing"
)

// kubectl runs kubectl against the current context and fails the test on an error.
func kubectl(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("kubectl", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}
