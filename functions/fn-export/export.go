package main

import (
	"cmp"
	"slices"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

const (
	namespace = "milkydns-system"
	caName    = "milkydns-fleet-ca"    // the fleet CA, ADR-007
	tlsSecret = "milkydns-cluster-tls" // this cluster's certificate, ADR-007

	gatewayName = "milkydns-cluster" // made by fn-cluster
	listener    = "members"
)

type object = map[string]any

// Cluster is what the XCluster says about the cluster this function runs in.
type Cluster struct {
	Name        string
	Zone        string
	TrustDomain string
	Members     []string
}

// readCluster reads the cluster's one XCluster, or says why nothing can be shared from here: a reason and a message.
func readCluster(xclusters []map[string]any) (Cluster, v1alpha1.XClusterSpec, string, string) {
	if len(xclusters) != 1 {
		return Cluster{}, v1alpha1.XClusterSpec{}, "NoCluster", "this cluster must have one XCluster: it is not in a fleet"
	}
	var xc v1alpha1.XCluster
	if err := convert(xclusters[0], &xc); err != nil || xc.Spec == nil || xc.Metadata == nil {
		return Cluster{}, v1alpha1.XClusterSpec{}, "NoCluster", "cannot read this cluster's XCluster"
	}
	c := Cluster{Name: deref(xc.Metadata.Name)}
	st := deref(xc.Status)
	c.Zone, c.TrustDomain = deref(st.Zone), deref(st.TrustDomain)
	gateway, member := false, false
	for _, m := range deref(st.Members) {
		c.Members = append(c.Members, deref(m.Name))
		if deref(m.Name) == c.Name {
			member, gateway = true, deref(m.Address) != ""
		}
	}
	switch {
	case c.Zone == "":
		return c, *xc.Spec, "NotJoined", "XCluster " + c.Name + " has not joined its fleet yet"
	case !member:
		return c, *xc.Spec, "NotAMember", "the XFleet does not list " + c.Name
	case !gateway:
		return c, *xc.Spec, "NoGateway", "the XFleet lists " + c.Name + " without a gateway address: other clusters cannot call it"
	case xc.Spec.Routes != nil && *xc.Spec.Routes != "GatewayAPI":
		return c, *xc.Spec, "NeedsGatewayAPI", "sharing needs routes: GatewayAPI in XCluster " + c.Name
	}
	return c, *xc.Spec, "", ""
}

// letIn splits the clusters listed into those that are members of the fleet, and the others. The fleet can only take away.
func letIn(listed []string, c Cluster) (allowed, ignored []string) {
	allowed, ignored = []string{}, []string{}
	for _, name := range slices.Compact(slices.Sorted(slices.Values(listed))) {
		if name != c.Name && slices.Contains(c.Members, name) {
			allowed = append(allowed, name)
		} else {
			ignored = append(ignored, name)
		}
	}
	return allowed, ignored
}

// Host is the name other clusters call.
func Host(export, ns string, c Cluster) string {
	return export + "." + ns + "." + c.Name + "." + c.Zone
}

// Gateway is where calls come from: the namespace of Traefik's Service, and the pods it selects.
type Gateway struct {
	Namespace string
	Selector  map[string]any
}

// Render returns the export's route and its caller check, in the export's own namespace, by the name Crossplane keeps them under; and with isolation,
// the NetworkPolicy, once the Service and Traefik's are known.
func Render(export, ns string, spec v1alpha1.XServiceExportSpec, c Cluster, allowed []string, service map[string]any, gw Gateway) map[string]object {
	name := "milkydns-" + export
	meta := object{"name": name, "namespace": ns, "labels": object{"app.kubernetes.io/name": name, "app.kubernetes.io/part-of": "milkydns"}}
	ref := deref(spec.ServiceRef)
	// The caller check is first, always: nothing of the team's runs before it.
	filters := []any{extension("traefik.io", "Middleware", name)}
	for _, e := range deref(spec.ExtensionRefs) {
		filters = append(filters, extension(string(deref(e.Group)), string(deref(e.Kind)), deref(e.Name)))
	}
	out := map[string]object{
		"caller-check": {"apiVersion": "traefik.io/v1alpha1", "kind": "Middleware", "metadata": meta, "spec": object{
			"plugin": object{"callercheck": object{"trustDomain": c.TrustDomain, "allowedClusters": anySlice(allowed)}},
		}},
		"route": {"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute", "metadata": meta, "spec": object{
			"parentRefs": []any{object{"name": gatewayName, "namespace": namespace, "sectionName": listener}},
			"hostnames":  []any{Host(export, ns, c)},
			"rules": []any{object{
				"filters":     filters,
				"timeouts":    object{"request": "0s"}, // as long as the application likes: Traefik's limit cuts slow uploads and long gRPC streams
				"backendRefs": []any{object{"name": cmp.Or(deref(ref.Name), export), "port": int64(deref(ref.Port))}},
			}},
		}},
	}
	pods, _, _ := unstructured.NestedMap(service, "spec", "selector")
	if spec.Isolation == nil || len(pods) == 0 || len(gw.Selector) == 0 {
		return out
	}
	from := []any{object{
		"from": []any{object{
			"namespaceSelector": object{"matchLabels": object{"kubernetes.io/metadata.name": gw.Namespace}},
			"podSelector":       object{"matchLabels": gw.Selector},
		}},
		"ports": []any{object{"protocol": "TCP", "port": targetPort(service, int64(deref(ref.Port)))}},
	}}
	if peers := localCallers(*spec.Isolation); len(peers) > 0 {
		from = append(from, object{"from": peers})
	}
	out["isolation"] = object{"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": meta, "spec": object{
		"podSelector": object{"matchLabels": pods}, "policyTypes": []any{"Ingress"}, "ingress": from,
	}}
	return out
}

// targetPort is where the Service's port leads in its pods: a number, or the name of a container's port.
func targetPort(service map[string]any, port int64) any {
	ports, _, _ := unstructured.NestedSlice(service, "spec", "ports")
	for _, p := range ports {
		m, _ := p.(map[string]any)
		if number(m["port"]) != port {
			continue
		}
		if name, ok := m["targetPort"].(string); ok {
			return name
		}
		return cmp.Or(number(m["targetPort"]), port)
	}
	return port
}

func localCallers(i v1alpha1.XServiceExportSpecIsolation) []any {
	labels := func(in *map[string]string) object {
		out := object{}
		for k, v := range deref(in) {
			out[k] = v
		}
		return object{"matchLabels": out}
	}
	out := []any{}
	for _, a := range deref(i.AllowFrom) {
		peer := object{}
		if a.PodSelector != nil {
			peer["podSelector"] = labels(a.PodSelector.MatchLabels)
		}
		if a.NamespaceSelector != nil {
			peer["namespaceSelector"] = labels(a.NamespaceSelector.MatchLabels)
		}
		if len(peer) > 0 {
			out = append(out, peer)
		}
	}
	return out
}

func extension(group, kind, name string) object {
	return object{"type": "ExtensionRef", "extensionRef": object{"group": group, "kind": kind, "name": name}}
}

func anySlice(in []string) []any {
	out := make([]any, 0, len(in))
	for _, s := range in {
		out = append(out, s)
	}
	return out
}
