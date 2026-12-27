package main

// guardName is the one admission policy of MilkyDNS: deploy/crossplane.yaml lets Crossplane change no other.
const guardName = "milkydns-fleet-gateway"

// guard refuses, to everybody but Crossplane, what would put a service on the fleet's gateway without the caller check (ADR-004). It concerns only what
// MilkyDNS generated and what hangs on its gateways. It says nothing about anything else in the cluster, and lets through what it cannot read.
func guard(out map[string]object) {
	rule := func(group string, resources ...any) object {
		return object{"apiGroups": []any{group}, "apiVersions": []any{"*"}, "operations": []any{"CREATE", "UPDATE", "DELETE"}, "resources": resources}
	}
	const generated = "(oldObject != null && has(oldObject.metadata.labels) && 'app.kubernetes.io/part-of' in oldObject.metadata.labels && " +
		"oldObject.metadata.labels['app.kubernetes.io/part-of'] == 'milkydns')"
	const ours = "p.name in ['" + gatewayName + "', '" + fleetGateway + "'] && (has(p.namespace) ? p.namespace : object.metadata.namespace) == '" + namespace + "'"
	const attached = "(object != null && has(object.spec) && ((has(object.spec.parentRefs) && object.spec.parentRefs.exists(p, " + ours + ")) || " +
		"(has(object.spec.parentRef) && [object.spec.parentRef].exists(p, " + ours + "))))" // parentRef: a ListenerSet's
	out["guard"] = object{"apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingAdmissionPolicy", "metadata": clusterMeta(guardName), "spec": object{
		"failurePolicy": "Ignore",
		"matchConstraints": object{"resourceRules": []any{
			rule("gateway.networking.k8s.io", "gateways", "listenersets", "httproutes", "grpcroutes", "tlsroutes", "tcproutes", "udproutes", "backendtlspolicies"),
			rule("traefik.io", "ingressroutes", "middlewares", "tlsoptions", "serverstransports"),
			rule("networking.k8s.io", "networkpolicies"),
		}},
		"matchConditions": []any{
			// First, so that nobody else's object goes any further.
			object{"name": "concerns-the-fleet", "expression": generated + " || " + attached},
			// Whoever deploy/crossplane.yaml, or a cluster administrator's role, allows to: asked from RBAC, whatever Crossplane's ServiceAccount is called.
			object{"name": "not-crossplane", "expression": "!authorizer.group('wxops.cloud').resource('fleetgateways').check('manage').allowed()"},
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
