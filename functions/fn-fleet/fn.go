package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

// What this function asks Crossplane for: Traefik's Service, the ports behind it, and the fleet CA.
const (
	serviceKey = "gateway-service"
	slicesKey  = "gateway-endpoints"
	caKey      = "fleet-ca"
)

// Function composes what an XFleet's hub serves, and writes its status.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log logging.Logger
}

// RunFunction reads the XFleet and the hub's Traefik, and returns the list, its server, its route and the status.
func (f *Function) RunFunction(_ context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	rsp := response.To(req, response.DefaultTTL)
	if err := f.run(req, rsp); err != nil {
		response.Fatal(rsp, err)
	}
	return rsp, nil
}

func (f *Function) run(req *fnv1.RunFunctionRequest, rsp *fnv1.RunFunctionResponse) error {
	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the observed XFleet")
	}
	var fleet v1alpha1.XFleet
	if err := convert(oxr.Resource.Object, &fleet); err != nil || fleet.Spec == nil || fleet.Spec.GatewayServiceRef == nil {
		return errors.Wrap(errors.Join(err, errors.New("incomplete")), "cannot read the XFleet's spec")
	}
	spec := *fleet.Spec
	ref := *spec.GatewayServiceRef
	rsp.Requirements = &fnv1.Requirements{Resources: map[string]*fnv1.ResourceSelector{
		serviceKey: byName("v1", "Service", deref(ref.Namespace), deref(ref.Name)),
		slicesKey: {
			ApiVersion: "discovery.k8s.io/v1", Kind: "EndpointSlice", Namespace: ref.Namespace,
			Match: &fnv1.ResourceSelector_MatchLabels{MatchLabels: &fnv1.MatchLabels{Labels: map[string]string{"kubernetes.io/service-name": deref(ref.Name)}}},
		},
		caKey: byName("v1", "ConfigMap", namespace, caName),
	}}

	required, err := request.GetRequiredResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot read the hub's Traefik")
	}
	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the observed resources")
	}
	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the desired resources")
	}

	file, err := NewFile(spec)
	if err != nil {
		return errors.Wrap(err, "cannot write the list")
	}
	status := map[string]any{"clusterCount": int64(len(file.Clusters)), "revision": file.Revision, "host": Host(file.Zone), "ready": false}

	ca := ""
	if len(required[caKey]) == 1 {
		ca, _, _ = unstructured.NestedString(required[caKey][0].Resource.Object, "data", "ca.crt")
	}
	traefik, problem := readTraefik(ref, required, observed)
	if problem == "" && ca == "" {
		problem = fmt.Sprintf("ConfigMap %s/%s has no ca.crt: store the fleet CA there", namespace, caName)
	}
	if problem != "" {
		// What already runs stays as it is: a missing Service or CA must not take the list away from the fleet.
		for n, o := range observed {
			desired[n] = &resource.DesiredComposed{Resource: keep(o), Ready: resource.ReadyFalse}
		}
	} else {
		objects, err := Render(spec, file, traefik, ca)
		if err != nil {
			return errors.Wrap(err, "cannot render the hub")
		}
		for _, n := range sorted(objects) {
			cd := composed.New()
			cd.Object = objects[n]
			why := notReady(n, observed)
			ready := resource.ReadyTrue
			if why != "" {
				ready = resource.ReadyFalse
				if problem == "" {
					problem = why
				}
			}
			desired[resource.Name(n)] = &resource.DesiredComposed{Resource: cd, Ready: ready}
		}
	}
	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		return errors.Wrap(err, "cannot set the desired resources")
	}

	if problem == "" {
		status["ready"] = true
	} else {
		status["message"] = problem
	}
	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the desired XFleet")
	}
	dxr.Resource.Object["status"] = status
	return errors.Wrap(response.SetDesiredCompositeResource(rsp, dxr), "cannot set the XFleet's status")
}

// readTraefik finds the port behind 443 of the Service: from the Service itself, its EndpointSlices, or the Gateway made before.
func readTraefik(ref v1alpha1.XFleetSpecGatewayServiceRef, required map[string][]resource.Required, observed map[resource.Name]resource.ObservedComposed) (Traefik, string) {
	where := deref(ref.Namespace) + "/" + deref(ref.Name)
	if len(required[serviceKey]) != 1 {
		return Traefik{}, "Service " + where + " does not exist: gatewayServiceRef must name Traefik's Service"
	}
	svc := required[serviceKey][0].Resource.Object
	t := Traefik{Namespace: deref(ref.Namespace)}
	t.Selector, _, _ = unstructured.NestedMap(svc, "spec", "selector")
	if len(t.Selector) == 0 {
		return Traefik{}, "Service " + where + " selects no pods"
	}
	ports, _, _ := unstructured.NestedSlice(svc, "spec", "ports")
	found, portName := false, ""
	for _, p := range ports {
		m, _ := p.(map[string]any)
		if number(m["port"]) != 443 || (m["protocol"] != nil && m["protocol"] != "TCP") {
			continue
		}
		found = true
		portName, _ = m["name"].(string)
		t.EntryPoint = portName
		if target, ok := m["targetPort"].(string); ok {
			t.EntryPoint = target
		} else {
			t.Port = number(m["targetPort"])
		}
	}
	if !found {
		return Traefik{}, "Service " + where + " has no port 443"
	}
	for _, s := range required[slicesKey] {
		ports, _, _ := unstructured.NestedSlice(s.Resource.Object, "ports")
		for _, p := range ports {
			if m, _ := p.(map[string]any); t.Port == 0 && m["name"] == portName {
				t.Port = number(m["port"])
			}
		}
	}
	if gw, ok := observed["gateway"]; ok && t.Port == 0 {
		listeners, _, _ := unstructured.NestedSlice(gw.Resource.Object, "spec", "listeners")
		if len(listeners) == 1 {
			m, _ := listeners[0].(map[string]any)
			t.Port = number(m["port"])
		}
	}
	if t.Port == 0 {
		return Traefik{}, "Service " + where + " has no running pod behind port 443"
	}
	return t, ""
}

// notReady says why an object is not ready yet, or "".
func notReady(n string, observed map[resource.Name]resource.ObservedComposed) string {
	o, ok := observed[resource.Name(n)]
	if !ok {
		return "creating the " + n
	}
	obj := o.Resource.Object
	switch n {
	case "server":
		if !condition(obj, "Available", "status", "conditions") {
			return "the fleet server is not running yet"
		}
	case "gateway":
		listeners, _, _ := unstructured.NestedSlice(obj, "status", "listeners")
		for _, l := range listeners {
			m, _ := l.(map[string]any)
			conditions, _ := m["conditions"].([]any)
			for _, c := range conditions {
				cm, _ := c.(map[string]any)
				if (cm["type"] == "Conflicted" && cm["status"] == "True") || (cm["type"] == "Accepted" && cm["status"] == "False") {
					return fmt.Sprintf("Traefik refuses the gateway: %v: %v", cm["reason"], cm["message"])
				}
			}
		}
		if !condition(obj, "Programmed", "status", "conditions") {
			return "Traefik has not taken the gateway yet"
		}
	case "httproute": // an IngressRoute has no status to wait for
		parents, _, _ := unstructured.NestedSlice(obj, "status", "parents")
		accepted := slices.ContainsFunc(parents, func(p any) bool {
			m, _ := p.(map[string]any)
			return condition(m, "Accepted", "conditions")
		})
		if !accepted {
			return "Traefik has not accepted the route yet"
		}
	}
	return ""
}

func condition(obj map[string]any, kind string, fields ...string) bool {
	conditions, _, _ := unstructured.NestedSlice(obj, fields...)
	return slices.ContainsFunc(conditions, func(c any) bool {
		m, _ := c.(map[string]any)
		return m["type"] == kind && m["status"] == "True"
	})
}

// keep is an observed object without what the API server added, so that Crossplane can apply it again.
func keep(o resource.ObservedComposed) *composed.Unstructured {
	cd := composed.New()
	cd.Object = o.Resource.DeepCopy().Object
	delete(cd.Object, "status")
	cd.Object["metadata"] = map[string]any{"name": o.Resource.GetName(), "namespace": o.Resource.GetNamespace(), "labels": toAny(o.Resource.GetLabels())}
	return cd
}

func toAny(in map[string]string) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func byName(apiVersion, kind, ns, name string) *fnv1.ResourceSelector {
	return &fnv1.ResourceSelector{ApiVersion: apiVersion, Kind: kind, Namespace: &ns, Match: &fnv1.ResourceSelector_MatchName{MatchName: name}}
}

func sorted(m map[string]object) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// number reads a JSON number, which arrives as a float64 or an int64.
func number(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	}
	return 0
}

func convert(in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
