package main

import (
	"strings"
)

// guardName is the one admission policy of MilkyDNS: deploy/crossplane.yaml lets Crossplane change no other.
const guardName = "milkydns-fleet-gateway"

// guard refuses, to everybody but Crossplane, what would put a service on the fleet's gateway without the caller check (ADR-004).
func guard(out map[string]object, f File) {
	rule := func(group string, resources ...any) object {
		return object{"apiGroups": []any{group}, "apiVersions": []any{"*"}, "operations": []any{"CREATE", "UPDATE", "DELETE"}, "resources": resources}
	}
	zone := celString("." + f.Zone)
	escaped := celString(strings.ReplaceAll("."+f.Zone, ".", `\.`)) // as in HostRegexp
	out["guard"] = object{"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicy", "metadata": clusterMeta(guardName), "spec": object{
		"failurePolicy": "Fail",
		"matchConstraints": object{"resourceRules": []any{
			rule("gateway.networking.k8s.io", "gateways", "listenersets", "httproutes", "grpcroutes", "tlsroutes", "tcproutes", "udproutes", "backendtlspolicies"),
			rule("traefik.io", "ingressroutes", "ingressroutetcps", "middlewares", "tlsoptions", "serverstransports"),
			rule("networking.k8s.io", "ingresses", "networkpolicies"),
		}},
		"matchConditions": []any{
			// Whoever deploy/crossplane.yaml, or a cluster administrator's role, allows to: asked from RBAC, whatever Crossplane's ServiceAccount is called.
			object{"name": "not-crossplane", "expression": "!authorizer.group('wxops.cloud').resource('fleetgateways').check('manage').allowed()"},
			// Kubernetes cleans up what belonged to a deleted object or namespace.
			object{"name": "not-the-garbage-collector", "expression": "!(request.userInfo.username in ['system:serviceaccount:kube-system:generic-garbage-collector', " +
				"'system:serviceaccount:kube-system:namespace-controller', 'system:kube-controller-manager'])"},
		},
		"variables": []any{
			object{"name": "spec", "expression": "object != null && has(object.spec) ? object.spec : {}"},
			object{"name": "generated", "expression": "oldObject != null && has(oldObject.metadata.labels) && 'app.kubernetes.io/part-of' in oldObject.metadata.labels && " +
				"oldObject.metadata.labels['app.kubernetes.io/part-of'] == 'milkydns'"},
			// What a route or a ListenerSet hangs on.
			object{"name": "parents", "expression": "(has(variables.spec.parentRefs) ? variables.spec.parentRefs : []) + (has(variables.spec.parentRef) ? [variables.spec.parentRef] : [])"},
			// Every place where one of these kinds names a host.
			object{"name": "hosts", "expression": "(has(variables.spec.hostnames) ? variables.spec.hostnames : []) + " +
				"(has(variables.spec.listeners) ? variables.spec.listeners.filter(l, has(l.hostname)).map(l, l.hostname) : []) + " +
				"(has(variables.spec.rules) ? variables.spec.rules.filter(r, has(r.host)).map(r, r.host) : []) + " +
				"(has(variables.spec.routes) ? variables.spec.routes.filter(r, has(r.match)).map(r, r.match) : [])"},
		},
		"validations": []any{
			object{
				"expression": "!variables.generated",
				"message":    "milkydns: this object is generated. Change the XServiceExport, XCluster or XFleet that it belongs to",
			},
			object{
				"expression": "variables.parents.all(p, !(p.name in ['" + gatewayName + "', '" + fleetGateway + "'] && (has(p.namespace) ? p.namespace : object.metadata.namespace) == '" + namespace + "'))",
				"message":    "milkydns: the fleet's gateway takes only routes with the caller check. Share the service with an XServiceExport",
			},
			object{
				"expression": "variables.hosts.all(h, !h.lowerAscii().contains(" + zone + ") && !h.lowerAscii().contains(" + escaped + "))",
				"message":    "milkydns: names of the zone " + f.Zone + " belong to the fleet. Share the service with an XServiceExport",
			},
		},
	}}
	out["guard-binding"] = object{"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicyBinding", "metadata": clusterMeta(guardName), "spec": object{
		"policyName": guardName, "validationActions": []any{"Deny"},
	}}
}

// celString is a CEL string literal.
func celString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

func clusterMeta(name string) object {
	m := meta(name)
	delete(m, "namespace")
	return m
}
