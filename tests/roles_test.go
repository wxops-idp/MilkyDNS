//go:build e2e

package tests

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

const people = `
apiVersion: v1
kind: Namespace
metadata: {name: roles}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: roles-platform-admin}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: "wxops:platform-admin"}
subjects: [{apiGroup: rbac.authorization.k8s.io, kind: User, name: platform-admin}]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: roles-platform-view}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: "wxops:platform-view"}
subjects: [{apiGroup: rbac.authorization.k8s.io, kind: User, name: platform-view}]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata: {name: team, namespace: roles}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: admin}
subjects: [{apiGroup: rbac.authorization.k8s.io, kind: User, name: team-admin}]
`

func TestOnlyThePlatformRolesMayUseTheKinds(t *testing.T) {
	apply(t, people)
	can := func(user, verb, what string) string {
		// An answer of "no" is also exit code 1.
		out, _ := exec.Command("kubectl", "--as="+user, "-n", "roles", "auth", "can-i", verb, what).Output()
		return strings.TrimSpace(string(out))
	}
	eventually(t, 30*time.Second, "yes", func() string { return can("platform-admin", "create", "xserviceexports.wxops.cloud") })
	eventually(t, 30*time.Second, "yes", func() string { return can("platform-view", "get", "xserviceexports.wxops.cloud") })
	if got := can("team-admin", "create", "deployments.apps"); got != "yes" {
		t.Fatalf("the team's role is not in place, so its refusals prove nothing: %s", got)
	}
	for _, kind := range []string{"xfleets.wxops.cloud", "xclusters.wxops.cloud", "xserviceexports.wxops.cloud"} {
		for _, verb := range []string{"get", "list", "watch", "create", "update", "patch", "delete"} {
			read := verb == "get" || verb == "list" || verb == "watch"
			for user, want := range map[string]bool{"platform-admin": true, "platform-view": read, "team-admin": false} {
				if got := can(user, verb, kind); (got == "yes") != want {
					t.Errorf("%s may %s %s: %s", user, verb, kind, got)
				}
			}
		}
	}
	for _, user := range []string{"platform-admin", "platform-view"} {
		if got := can(user, "get", "secrets"); got != "no" {
			t.Errorf("%s may read Secrets, and so a cluster's key: %s", user, got)
		}
		if got := can(user, "manage", "fleetgateways.wxops.cloud"); got != "no" {
			t.Errorf("%s may go around the admission policy: %s", user, got)
		}
	}
}
