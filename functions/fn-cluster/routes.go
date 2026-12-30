package main

import (
	"fmt"
	"net/netip"
	"regexp"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

const (
	gatewayName = "milkydns-cluster" // of the Gateway, or of what does its part with IngressRoute
	dnsName     = "milkydns-dns"

	fleetGateway = "milkydns-fleet" // the hub's, made by fn-fleet
)

type object = map[string]any

// Render returns every object of this cluster, by the name Crossplane keeps it under: its gateway and what guards it, its DNS, and the way to every
// peer. The gateway takes routes of other namespaces only once it is guarded.
func Render(cluster string, spec v1alpha1.XClusterSpec, f File, t Traefik, ca string, guarded bool) map[string]object {
	out := map[string]object{}
	guard(out, f)
	dns(out, spec, f, t)
	exports := false
	for _, c := range f.Clusters {
		if c.Name == cluster {
			exports = c.Address != ""
		} else if c.Address != "" {
			peer(out, spec, f, t, c)
		}
	}
	if deref(spec.Routes) == "IngressRoute" {
		if exports {
			wayInTraefik(out, cluster, f, t, ca)
		}
		return out
	}

	listeners := []any{object{
		// For this cluster's pods: plain HTTP, only for the fleet's names.
		"name": "pods", "protocol": "HTTP", "port": t.Ways[80].Port, "hostname": "*." + f.Zone, "allowedRoutes": fromSame(),
	}}
	if exports {
		listeners = append(listeners, object{
			"name": "members", "protocol": "HTTPS", "port": t.Ways[443].Port, "hostname": "*." + cluster + "." + f.Zone, "allowedRoutes": from(guarded),
			"tls": object{"mode": "Terminate", "certificateRefs": []any{object{"group": "", "kind": "Secret", "name": tlsSecret}}},
		})
		// Traefik asks for the client certificate only once a listener has a route. This one is always there, and leads nowhere.
		out["members-httproute"] = object{"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute", "metadata": meta(gatewayName), "spec": object{
			"parentRefs": []any{object{"name": gatewayName, "sectionName": "members"}},
			"hostnames":  []any{"gw." + cluster + "." + f.Zone},
			"rules":      []any{object{"matches": []any{object{"path": object{"type": "Exact", "value": "/.well-known/milkydns"}}}}},
		}}
	}
	out["gateway"] = object{"apiVersion": "gateway.networking.k8s.io/v1", "kind": "Gateway", "metadata": meta(gatewayName), "spec": object{
		"gatewayClassName": deref(spec.ClassName),
		"tls": object{
			"backend":  object{"clientCertificateRef": object{"group": "", "kind": "Secret", "name": tlsSecret}}, // who this cluster is, to every peer
			"frontend": object{"default": object{"validation": object{"caCertificateRefs": []any{object{"group": "", "kind": "ConfigMap", "name": caName}}}}},
		},
		"listeners": listeners,
	}}
	return out
}

// peer is the way to one cluster: its address, the name it must prove, and one route for all its services.
func peer(out map[string]object, spec v1alpha1.XClusterSpec, f File, t Traefik, c Member) {
	name := "peer-" + c.Name
	family := "IPv4"
	if a, err := netip.ParseAddr(c.Address); err == nil && a.Is6() {
		family = "IPv6"
	}
	out[name+"-service"] = object{"apiVersion": "v1", "kind": "Service", "metadata": meta(name), "spec": object{
		"ports": []any{object{"name": "https", "port": int64(443)}},
	}}
	slice := meta(name)
	slice["labels"].(object)["kubernetes.io/service-name"] = name
	out[name+"-address"] = object{"apiVersion": "discovery.k8s.io/v1", "kind": "EndpointSlice", "metadata": slice, "addressType": family,
		"ports":     []any{object{"name": "https", "port": int64(443), "protocol": "TCP"}},
		"endpoints": []any{object{"addresses": []any{c.Address}, "conditions": object{"ready": true}}},
	}
	proves, names := "gw."+c.Name+"."+f.Zone, c.Name+"."+f.Zone
	if deref(spec.Routes) == "IngressRoute" {
		out[name+"-transport"] = object{"apiVersion": "traefik.io/v1alpha1", "kind": "ServersTransport", "metadata": meta(name), "spec": object{
			"serverName": proves, "rootCAs": []any{object{"configMap": caName}}, "certificatesSecrets": []any{tlsSecret},
		}}
		out[name+"-ingressroute"] = object{"apiVersion": "traefik.io/v1alpha1", "kind": "IngressRoute", "metadata": meta(name), "spec": object{
			"entryPoints": []any{t.Ways[80].EntryPoint},
			"routes": []any{object{
				"kind": "Rule", "match": fmt.Sprintf("HostRegexp(`^[a-z0-9.-]+\\.%s$`)", regexp.QuoteMeta(names)),
				"services": []any{object{"name": name, "port": int64(443), "scheme": "https", "serversTransport": name}},
			}},
		}}
		return
	}
	out[name+"-trust"] = object{"apiVersion": "gateway.networking.k8s.io/v1", "kind": "BackendTLSPolicy", "metadata": meta(name), "spec": object{
		"targetRefs": []any{object{"group": "", "kind": "Service", "name": name}},
		"validation": object{"hostname": proves, "caCertificateRefs": []any{object{"group": "", "kind": "ConfigMap", "name": caName}}},
	}}
	out[name+"-httproute"] = object{"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute", "metadata": meta(name), "spec": object{
		"parentRefs": []any{object{"name": gatewayName, "sectionName": "pods"}},
		"hostnames":  []any{"*." + names},
		// Without it Traefik cuts a call that takes longer than a minute to send: a slow upload, or a gRPC stream open in both directions.
		"rules": []any{object{"timeouts": object{"request": "0s"}, "backendRefs": []any{object{"name": name, "port": int64(443)}}}},
	}}
}

// wayInTraefik asks for a fleet certificate at the gateway's own name, which leads nowhere: exports hang their routes beside it.
func wayInTraefik(out map[string]object, cluster string, f File, t Traefik, ca string) {
	out["ca"] = object{"apiVersion": "v1", "kind": "Secret", "metadata": meta(gatewayName), "type": "Opaque", "stringData": object{"ca.crt": ca}}
	out["tls"] = object{"apiVersion": "traefik.io/v1alpha1", "kind": "TLSOption", "metadata": meta(gatewayName), "spec": object{
		"clientAuth": object{"clientAuthType": "RequireAndVerifyClientCert", "secretNames": []any{gatewayName}},
	}}
	out["ingressroute"] = object{"apiVersion": "traefik.io/v1alpha1", "kind": "IngressRoute", "metadata": meta(gatewayName), "spec": object{
		"entryPoints": []any{t.Ways[443].EntryPoint},
		"routes": []any{object{
			"kind": "Rule", "match": fmt.Sprintf("Host(`gw.%s.%s`)", cluster, f.Zone),
			"services": []any{object{"kind": "TraefikService", "name": "noop@internal"}},
		}},
		"tls": object{"secretName": tlsSecret, "options": object{"name": gatewayName}},
	}}
}

// dns answers every name of the fleet with this cluster's own Traefik: Traefik decides what exists.
func dns(out map[string]object, spec v1alpha1.XClusterSpec, f File, t Traefik) {
	record, other := "A", "AAAA"
	if a, err := netip.ParseAddr(t.ClusterIP); err == nil && a.Is6() {
		record, other = other, record
	}
	corefile := fmt.Sprintf(`%[1]s:53 {
    errors
    ready :8080
    template IN %[2]s %[1]s {
        answer "{{ .Name }} 60 IN %[2]s %[3]s"
    }
    template IN %[4]s %[1]s {
        rcode NOERROR
    }
}
`, f.Zone, record, t.ClusterIP, other)
	image := "registry.k8s.io/coredns/coredns:v1.14.2"
	if spec.DNS != nil && deref(spec.DNS.Image) != "" {
		image = *spec.DNS.Image
	}
	pods := object{"app.kubernetes.io/name": dnsName}
	probe := object{"httpGet": object{"path": "/ready", "port": int64(8080)}}
	out["dns-config"] = object{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(dnsName), "data": object{"Corefile": corefile}}
	out["dns-service"] = object{"apiVersion": "v1", "kind": "Service", "metadata": meta(dnsName), "spec": object{
		"selector": pods,
		"ports": []any{
			object{"name": "udp", "port": int64(53), "protocol": "UDP"},
			object{"name": "tcp", "port": int64(53), "protocol": "TCP"},
		},
	}}
	out["dns-server"] = object{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": meta(dnsName), "spec": object{
		"replicas": int64(2),
		"selector": object{"matchLabels": pods},
		"template": object{
			// CoreDNS reads the file when it starts: a new answer starts new pods.
			"metadata": object{"labels": meta(dnsName)["labels"], "annotations": object{"wxops.cloud/answer": f.Zone + " " + t.ClusterIP}},
			"spec": object{
				"automountServiceAccountToken": false,
				"enableServiceLinks":           false,
				"securityContext":              object{"seccompProfile": object{"type": "RuntimeDefault"}},
				"containers": []any{object{
					"name": "coredns", "image": image, "args": []any{"-conf", "/etc/coredns/Corefile"},
					"readinessProbe": probe,
					"resources":      object{"requests": object{"cpu": "10m", "memory": "32Mi"}, "limits": object{"memory": "128Mi"}},
					"securityContext": object{"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true,
						"capabilities": object{"add": []any{"NET_BIND_SERVICE"}, "drop": []any{"ALL"}}},
					"volumeMounts": []any{object{"name": "config", "mountPath": "/etc/coredns", "readOnly": true}},
				}},
				"volumes": []any{object{"name": "config", "configMap": object{"name": dnsName}}},
			},
		},
	}}
}

func fromSame() object { return from(false) }

// from says whose routes a listener takes: of every namespace, or only of its own.
func from(everywhere bool) object {
	if everywhere {
		return object{"namespaces": object{"from": "All"}}
	}
	return object{"namespaces": object{"from": "Same"}}
}

func meta(name string) object {
	return object{"name": name, "namespace": namespace, "labels": object{"app.kubernetes.io/name": name, "app.kubernetes.io/part-of": "milkydns"}}
}
