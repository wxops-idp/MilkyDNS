package main

import (
	"slices"
	"strconv"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// This file is the same in fn-fleet and fn-cluster, and a test holds them together: each function is built on its own.

// Traefik is what its Service says about it.
type Traefik struct {
	Namespace string
	ClusterIP string
	Selector  map[string]any // its pods
	Ways      map[int64]Way  // by the port of the Service: 80 and 443
}

// Way is what is behind one port of the Service.
type Way struct {
	Port       int64  // in the pods: a Gateway's listener must carry it
	EntryPoint string // Traefik's name for it: an IngressRoute must carry it
}

// readTraefik finds what is behind the ports wanted: from the Service itself, its EndpointSlices, or what was in use before. Otherwise it says
// what is missing.
func readTraefik(namespace, name string, service map[string]any, endpointSlices []map[string]any, before map[int64]int64, want ...int64) (Traefik, string) {
	where := "Service " + namespace + "/" + name
	if service == nil {
		return Traefik{}, where + " does not exist: gatewayServiceRef must name Traefik's Service"
	}
	t := Traefik{Namespace: namespace, Ways: map[int64]Way{}}
	t.Selector, _, _ = unstructured.NestedMap(service, "spec", "selector")
	if len(t.Selector) == 0 {
		return Traefik{}, where + " selects no pods"
	}
	t.ClusterIP, _, _ = unstructured.NestedString(service, "spec", "clusterIP")
	ports, _, _ := unstructured.NestedSlice(service, "spec", "ports")
	for _, port := range want {
		way, portName, found := Way{}, "", false
		for _, p := range ports {
			m, _ := p.(map[string]any)
			if number(m["port"]) != port || (m["protocol"] != nil && m["protocol"] != "TCP") {
				continue
			}
			found = true
			portName, _ = m["name"].(string)
			way.EntryPoint = portName
			if target, ok := m["targetPort"].(string); ok {
				way.EntryPoint = target
			} else {
				way.Port = number(m["targetPort"])
			}
		}
		if !found {
			return Traefik{}, where + " has no port " + strconv.FormatInt(port, 10)
		}
		for _, s := range endpointSlices {
			ports, _, _ := unstructured.NestedSlice(s, "ports")
			for _, p := range ports {
				m, _ := p.(map[string]any)
				if n, _ := m["name"].(string); way.Port == 0 && n == portName {
					way.Port = number(m["port"])
				}
			}
		}
		if way.Port == 0 {
			way.Port = before[port]
		}
		if way.Port == 0 {
			return Traefik{}, where + " has no running pod behind port " + strconv.FormatInt(port, 10)
		}
		t.Ways[port] = way
	}
	return t, ""
}

// refused is why the gateway controller does not take one of a Gateway's listeners, or "".
func refused(gateway map[string]any) string {
	listeners, _, _ := unstructured.NestedSlice(gateway, "status", "listeners")
	for _, l := range listeners {
		m, _ := l.(map[string]any)
		conditions, _ := m["conditions"].([]any)
		for _, c := range conditions {
			cm, _ := c.(map[string]any)
			if (cm["type"] == "Conflicted" && cm["status"] == "True") || (cm["type"] == "Accepted" && cm["status"] == "False") {
				reason, _ := cm["reason"].(string)
				message, _ := cm["message"].(string)
				return reason + ": " + message
			}
		}
	}
	return ""
}

// hasCondition reports whether a condition is True in the list at these fields.
func hasCondition(obj map[string]any, kind string, fields ...string) bool {
	conditions, _, _ := unstructured.NestedSlice(obj, fields...)
	return slices.ContainsFunc(conditions, func(c any) bool {
		m, _ := c.(map[string]any)
		return m["type"] == kind && m["status"] == "True"
	})
}
