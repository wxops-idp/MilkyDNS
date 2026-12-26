package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

const (
	namespace = "milkydns-system"
	name      = "milkydns-fleet"       // of every object the hub's list needs
	tlsSecret = "milkydns-cluster-tls" // the hub's own certificate, ADR-007
	caName    = "milkydns-fleet-ca"    // the fleet CA, ADR-007
	path      = "/fleet.json"          // where the list is served
	image     = "ghcr.io/wxops-idp/milkydns-fleet-server:v0.1.0"
)

// File is what every cluster pulls. fn-cluster reads it: testdata/fleet.json is the contract between the two.
type File struct {
	Version     int         `json:"version"`
	Revision    string      `json:"revision"`
	Zone        string      `json:"zone"`
	TrustDomain string      `json:"trustDomain"`
	HealthCheck HealthCheck `json:"healthCheck"`
	Clusters    []Cluster   `json:"clusters"`
}

// HealthCheck is how members check each other.
type HealthCheck struct {
	Timeout string `json:"timeout"`
}

// Cluster is one member; without an address it only calls others.
type Cluster struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

// NewFile is the list in a fixed order, with a revision that changes only with its content.
func NewFile(spec v1alpha1.XFleetSpec) (File, error) {
	f := File{Version: 1, Zone: deref(spec.Zone), TrustDomain: deref(spec.TrustDomain), HealthCheck: HealthCheck{Timeout: "2s"}, Clusters: []Cluster{}}
	if spec.HealthCheck != nil && spec.HealthCheck.Timeout != nil {
		f.HealthCheck.Timeout = *spec.HealthCheck.Timeout
	}
	for _, c := range deref(spec.Clusters) {
		m := Cluster{Name: deref(c.Name)}
		if c.Gateway != nil {
			m.Address = deref(c.Gateway.Address)
		}
		f.Clusters = append(f.Clusters, m)
	}
	slices.SortFunc(f.Clusters, func(a, b Cluster) int { return cmp.Compare(a.Name, b.Name) })
	b, err := json.Marshal(f)
	if err != nil {
		return File{}, err
	}
	sum := sha256.Sum256(b)
	f.Revision = hex.EncodeToString(sum[:])[:12]
	return f, nil
}

// Traefik is what the hub's Traefik Service says about the way in.
type Traefik struct {
	Namespace  string
	Selector   map[string]any // its pods
	Port       int64          // behind 443
	EntryPoint string         // Traefik's name for it
}

type object = map[string]any

// Render returns every object of the hub, by the name Crossplane keeps it under.
func Render(spec v1alpha1.XFleetSpec, f File, t Traefik, ca string) (map[string]object, error) {
	content, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	labels := object{"app.kubernetes.io/name": name, "app.kubernetes.io/part-of": "milkydns"}
	pods := object{"app.kubernetes.io/name": name}
	img := image
	if spec.Server != nil && deref(spec.Server.Image) != "" {
		img = *spec.Server.Image
	}
	probe := object{"httpGet": object{"path": "/healthz", "port": "http"}}
	out := map[string]object{
		"file": {"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(labels), "data": object{"fleet.json": string(content) + "\n"}},
		"service": {"apiVersion": "v1", "kind": "Service", "metadata": meta(labels), "spec": object{
			"selector": pods, "ports": []any{object{"name": "http", "port": int64(80), "targetPort": "http"}},
		}},
		"server": {"apiVersion": "apps/v1", "kind": "Deployment", "metadata": meta(labels), "spec": object{
			"replicas": int64(2),
			"selector": object{"matchLabels": pods},
			"template": object{
				// The server reads the file when it starts: a new revision starts new pods.
				"metadata": object{"labels": labels, "annotations": object{"wxops.cloud/fleet-revision": f.Revision}},
				"spec": object{
					"automountServiceAccountToken": false,
					"enableServiceLinks":           false,
					"securityContext":              object{"runAsNonRoot": true, "runAsUser": int64(65532), "runAsGroup": int64(65532), "seccompProfile": object{"type": "RuntimeDefault"}},
					"containers": []any{object{
						"name": "server", "image": img, "args": []any{"/fleet/fleet.json"},
						"ports":           []any{object{"name": "http", "containerPort": int64(8080)}},
						"readinessProbe":  probe,
						"livenessProbe":   probe,
						"resources":       object{"requests": object{"cpu": "10m", "memory": "16Mi"}, "limits": object{"cpu": "100m", "memory": "32Mi"}},
						"securityContext": object{"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true, "capabilities": object{"drop": []any{"ALL"}}},
						"volumeMounts":    []any{object{"name": "fleet", "mountPath": "/fleet", "readOnly": true}},
					}},
					"volumes": []any{object{"name": "fleet", "configMap": object{"name": name}}},
				},
			},
		}},
		"isolation": {"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": meta(labels), "spec": object{
			"podSelector": object{"matchLabels": pods},
			"policyTypes": []any{"Ingress", "Egress"}, // no egress rule: it may call nothing
			"ingress": []any{object{
				"from": []any{object{
					"namespaceSelector": object{"matchLabels": object{"kubernetes.io/metadata.name": t.Namespace}},
					"podSelector":       object{"matchLabels": t.Selector},
				}},
				"ports": []any{object{"port": "http", "protocol": "TCP"}},
			}},
		}},
	}
	host := Host(f.Zone)
	if deref(spec.Routes) == "IngressRoute" {
		out["ca"] = object{"apiVersion": "v1", "kind": "Secret", "metadata": meta(labels), "type": "Opaque", "stringData": object{"ca.crt": ca}}
		out["tls"] = object{"apiVersion": "traefik.io/v1alpha1", "kind": "TLSOption", "metadata": meta(labels), "spec": object{
			"clientAuth": object{"clientAuthType": "RequireAndVerifyClientCert", "secretNames": []any{name}},
		}}
		out["ingressroute"] = object{"apiVersion": "traefik.io/v1alpha1", "kind": "IngressRoute", "metadata": meta(labels), "spec": object{
			"entryPoints": []any{t.EntryPoint},
			"routes": []any{object{
				"kind": "Rule", "match": fmt.Sprintf("Host(`%s`) && Path(`%s`)", host, path),
				"services": []any{object{"name": name, "port": int64(80)}},
			}},
			"tls": object{"secretName": tlsSecret, "options": object{"name": name}},
		}}
		return out, nil
	}
	out["gateway"] = object{"apiVersion": "gateway.networking.k8s.io/v1", "kind": "Gateway", "metadata": meta(labels), "spec": object{
		"gatewayClassName": deref(spec.ClassName),
		"tls":              object{"frontend": object{"default": object{"validation": object{"caCertificateRefs": []any{object{"group": "", "kind": "ConfigMap", "name": caName}}}}}},
		"listeners": []any{object{
			"name": "fleet", "protocol": "HTTPS", "port": t.Port, "hostname": host,
			"tls":           object{"mode": "Terminate", "certificateRefs": []any{object{"group": "", "kind": "Secret", "name": tlsSecret}}},
			"allowedRoutes": object{"namespaces": object{"from": "Same"}},
		}},
	}}
	out["httproute"] = object{"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute", "metadata": meta(labels), "spec": object{
		"parentRefs": []any{object{"name": name}},
		"hostnames":  []any{host},
		"rules": []any{object{
			"matches":     []any{object{"path": object{"type": "Exact", "value": path}, "method": "GET"}},
			"backendRefs": []any{object{"name": name, "port": int64(80)}},
		}},
	}}
	return out, nil
}

// Host is the name the hub answers to, whichever cluster it is.
func Host(zone string) string { return "fleet." + zone }

func meta(labels object) object {
	return object{"name": name, "namespace": namespace, "labels": labels}
}

func deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}
