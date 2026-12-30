package main

import (
	"regexp"
	"strings"
)

// guardName is the one admission policy of MilkyDNS: deploy/crossplane.yaml lets Crossplane change no other.
const guardName = "milkydns-fleet-gateway"

// fleetNames matches, in a host name or in the rule of an IngressRoute, the names that lead to a member's services, and the hub's own.
func fleetNames(f File) string {
	members := make([]string, 0, len(f.Clusters))
	for _, c := range f.Clusters {
		members = append(members, regexp.QuoteMeta(c.Name))
	}
	return `([.](` + strings.Join(members, "|") + `)|(^|[^a-z0-9.-])fleet)[.]` + strings.ReplaceAll(f.Zone, ".", "[.]") + `[.]?([^a-z0-9.-]|$)`
}

// guard refuses, to everybody but Crossplane, what would put a service on the fleet's gateway without the caller check, or take over a name of the fleet
// (ADR-004). It says nothing about anything else in the cluster, and lets through what it cannot read.
func guard(out map[string]object, f File) {
	rule := func(group string, resources ...any) object {
		return object{"apiGroups": []any{group}, "apiVersions": []any{"*"}, "operations": []any{"CREATE", "UPDATE", "DELETE"}, "resources": resources}
	}
	const generated = "(oldObject != null && has(oldObject.metadata.labels) && 'app.kubernetes.io/part-of' in oldObject.metadata.labels && " +
		"oldObject.metadata.labels['app.kubernetes.io/part-of'] == 'milkydns')"
	const ours = "p.name in ['" + gatewayName + "', '" + fleetGateway + "'] && (has(p.namespace) ? p.namespace : object.metadata.namespace) == '" + namespace + "'"
	const attached = "(object != null && has(object.spec) && ((has(object.spec.parentRefs) && object.spec.parentRefs.exists(p, " + ours + ")) || " +
		"(has(object.spec.parentRef) && [object.spec.parentRef].exists(p, " + ours + "))))" // parentRef: a ListenerSet's
	// Traefik prefers the more exact name, so such a route would answer instead of the fleet's. One that is there already may still change its metadata.
	is := ".matches('" + fleetNames(f) + "')"
	claims := "(object != null && has(object.spec) && (oldObject == null || object.spec != oldObject.spec) && (" +
		"(has(object.spec.hostnames) && object.spec.hostnames.exists(h, h.lowerAscii()" + is + ")) || " +
		"(has(object.spec.listeners) && object.spec.listeners.exists(l, has(l.hostname) && l.hostname.lowerAscii()" + is + ")) || " +
		"(has(object.spec.rules) && object.spec.rules.exists(r, has(r.host) && r.host.lowerAscii()" + is + ")) || " +
		`(has(object.spec.routes) && object.spec.routes.exists(r, has(r.match) && r.match.replace('\\', '').lowerAscii()` + is + "))))"
	const labelled = "(has(object.metadata.labels) && 'app.kubernetes.io/part-of' in object.metadata.labels && object.metadata.labels['app.kubernetes.io/part-of'] == 'milkydns')"
	out["guard"] = object{"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicy", "metadata": clusterMeta(guardName), "spec": object{
		"failurePolicy": "Ignore",
		"matchConstraints": object{"resourceRules": []any{
			rule("gateway.networking.k8s.io", "gateways", "listenersets", "httproutes", "grpcroutes", "tlsroutes", "tcproutes", "udproutes", "backendtlspolicies"),
			rule("traefik.io", "ingressroutes", "ingressroutetcps", "middlewares", "tlsoptions", "serverstransports"),
			rule("networking.k8s.io", "networkpolicies", "ingresses"),
		}},
		"matchConditions": []any{
			// First, so that nobody else's object goes any further.
			object{"name": "concerns-the-fleet", "expression": generated + " || " + attached + " || " + claims},
			// Whoever deploy/crossplane.yaml, or a cluster administrator's role, allows to: asked from RBAC, whatever Crossplane's ServiceAccount is called.
			// A fleet name is refused to an administrator too: tools that deploy for the teams, such as Argo CD, often are one.
			object{"name": "not-crossplane", "expression": "(" + claims + " && !" + labelled + ") || !authorizer.group('wxops.cloud').resource('fleetgateways').check('manage').allowed()"},
			// Kubernetes cleans up what belonged to a deleted object or namespace.
			object{"name": "not-the-garbage-collector", "expression": "!(request.userInfo.username in ['system:serviceaccount:kube-system:generic-garbage-collector', " +
				"'system:serviceaccount:kube-system:namespace-controller', 'system:kube-controller-manager'])"},
		},
		"validations": []any{
			object{
				"expression": "!" + generated,
				"message":    "milkydns: this object is generated. Change the XServiceExport, XCluster or XFleet that it belongs to",
			},
			object{
				"expression": "!" + attached,
				"message":    "milkydns: the fleet's gateway takes only routes with the caller check. Share the service with an XServiceExport",
			},
			object{
				"expression": "!" + claims,
				"message":    "milkydns: this host name belongs to the fleet. Use another one, or share the service with an XServiceExport",
			},
		},
	}}
	out["guard-binding"] = object{"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicyBinding", "metadata": clusterMeta(guardName), "spec": object{
		"policyName": guardName, "validationActions": []any{"Deny"},
	}}
}

func clusterMeta(name string) object {
	m := meta(name)
	delete(m, "namespace")
	return m
}
