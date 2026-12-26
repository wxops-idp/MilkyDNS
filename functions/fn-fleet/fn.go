package main

import (
	"context"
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
	if cm := only(required[caKey]); cm != nil {
		ca, _, _ = unstructured.NestedString(cm, "data", "ca.crt")
	}
	traefik, problem := readTraefik(deref(ref.Namespace), deref(ref.Name), only(required[serviceKey]), objectsOf(required[slicesKey]), portBefore(observed), 443)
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
	// Said here, not left to Crossplane: what it derives flips while its cache is behind, and every flip is an event that it counts and limits.
	dxr.Ready = resource.ReadyFalse
	if problem == "" {
		dxr.Ready = resource.ReadyTrue
	}
	return errors.Wrap(response.SetDesiredCompositeResource(rsp, dxr), "cannot set the XFleet's status")
}

// portBefore is the port the Gateway already uses, for when Traefik has no running pod to ask.
func portBefore(observed map[resource.Name]resource.ObservedComposed) map[int64]int64 {
	gw, ok := observed["gateway"]
	if !ok {
		return nil
	}
	listeners, _, _ := unstructured.NestedSlice(gw.Resource.Object, "spec", "listeners")
	if len(listeners) != 1 {
		return nil
	}
	m, _ := listeners[0].(map[string]any)
	return map[int64]int64{443: number(m["port"])}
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
		if !hasCondition(obj, "Available", "status", "conditions") {
			return "the fleet server is not running yet"
		}
	case "gateway":
		if why := refused(obj); why != "" {
			return "Traefik refuses the gateway: " + why
		}
		if !hasCondition(obj, "Programmed", "status", "conditions") {
			return "Traefik has not taken the gateway yet"
		}
	case "httproute": // an IngressRoute has no status to wait for
		parents, _, _ := unstructured.NestedSlice(obj, "status", "parents")
		accepted := slices.ContainsFunc(parents, func(p any) bool {
			m, _ := p.(map[string]any)
			return hasCondition(m, "Accepted", "conditions")
		})
		if !accepted {
			return "Traefik has not accepted the route yet"
		}
	}
	return ""
}

func sorted(m map[string]object) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
