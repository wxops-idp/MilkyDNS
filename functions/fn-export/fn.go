package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
	"time"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"
	"google.golang.org/protobuf/types/known/durationpb"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

const (
	tlsCredential = "cluster-tls" // the Secret milkydns-cluster-tls, which the Composition passes

	clusterKey   = "cluster"
	caKey        = "fleet-ca"
	serviceKey   = "service"
	endpointsKey = "endpoints"
	traefikKey   = "gateway-service"
	extensionKey = "extension-" // and its name

	// soon is when to run again while something is wrong; otherwise it is a minute.
	soon = 15 * time.Second
)

// label is a name that fits in DNS, and in a label of Kubernetes with "milkydns-" before it.
var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,52}[a-z0-9])?$`)

// Function shares one Service with other clusters.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log  logging.Logger
	now  func() time.Time
	port string // of the gateway: 443, except in tests
}

// RunFunction reads the XServiceExport and the cluster's XCluster, and returns the route, the caller check and the status.
func (f *Function) RunFunction(ctx context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	rsp := response.To(req, response.DefaultTTL)
	if err := f.run(ctx, req, rsp); err != nil {
		response.Fatal(rsp, err)
	}
	return rsp, nil
}

func (f *Function) run(ctx context.Context, req *fnv1.RunFunctionRequest, rsp *fnv1.RunFunctionResponse) error {
	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the observed XServiceExport")
	}
	var export v1alpha1.XServiceExport
	if err := convert(oxr.Resource.Object, &export); err != nil || export.Spec == nil || export.Spec.ServiceRef == nil {
		return errors.Wrap(errors.Join(err, errors.New("incomplete")), "cannot read the XServiceExport's spec")
	}
	spec, name, ns := *export.Spec, oxr.Resource.GetName(), oxr.Resource.GetNamespace()
	service := cmp.Or(deref(spec.ServiceRef.Name), name)
	required, err := request.GetRequiredResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot read what the export needs")
	}
	cluster, xc, why, message := readCluster(objectsOf(required[clusterKey]))

	want := map[string]*fnv1.ResourceSelector{
		clusterKey:   all("wxops.cloud/v1alpha1", "XCluster"),
		caKey:        byName("v1", "ConfigMap", namespace, caName),
		serviceKey:   byName("v1", "Service", ns, service),
		endpointsKey: {ApiVersion: "discovery.k8s.io/v1", Kind: "EndpointSlice", Namespace: &ns, Match: withLabel("kubernetes.io/service-name", service)},
	}
	for _, e := range deref(spec.ExtensionRefs) {
		want[extensionKey+deref(e.Name)] = byName("traefik.io/v1alpha1", "Middleware", ns, deref(e.Name))
	}
	if ref := deref(xc.GatewayServiceRef); deref(ref.Name) != "" {
		want[traefikKey] = byName("v1", "Service", deref(ref.Namespace), deref(ref.Name))
	}
	rsp.Requirements = &fnv1.Requirements{Resources: want}
	for key := range want {
		if _, asked := req.GetRequiredResources()[key]; !asked {
			return nil // Crossplane calls again with it: until then, conclude nothing
		}
	}

	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the observed resources")
	}
	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the desired resources")
	}

	ready := resource.ReadyTrue
	say := func(kind, reason, message string, ok bool) {
		if ok {
			response.ConditionTrue(rsp, kind, reason)
			return
		}
		response.ConditionFalse(rsp, kind, reason).WithMessage(message)
		rsp.GetMeta().Ttl, ready = durationpb.New(soon), resource.ReadyFalse
	}

	status := map[string]any{}
	if why == "" && (!label.MatchString(name) || len(Host(name, ns, cluster)) > 253) {
		why, message = "BadName", fmt.Sprintf("%s.%s cannot be a name in DNS: use at most 54 lowercase letters, digits and dashes", name, ns)
	}
	switch why {
	case "":
		allowed, ignored := letIn(deref(spec.AllowedClusters), cluster)
		status["host"], status["allowed"], status["ignored"] = Host(name, ns, cluster), anySlice(allowed), anySlice(ignored)
		pods, _, _ := unstructured.NestedMap(only(required[traefikKey]), "spec", "selector")
		objects := Render(name, ns, spec, cluster, allowed, only(required[serviceKey]), Gateway{Namespace: deref(deref(xc.GatewayServiceRef).Namespace), Selector: pods})
		if o, ok := observed["isolation"]; ok && spec.Isolation != nil && objects["isolation"] == nil {
			desired["isolation"] = &resource.DesiredComposed{Resource: keep(o), Ready: resource.ReadyTrue} // the Service is gone for a moment: stay closed
		}
		for _, n := range slices.Sorted(maps.Keys(objects)) {
			cd := composed.New()
			cd.Object = objects[n]
			_, exists := observed[resource.Name(n)]
			desired[resource.Name(n)] = &resource.DesiredComposed{Resource: cd, Ready: readyIf(exists)}
		}
		if problem := noPort(only(required[serviceKey]), service, ns, int64(deref(spec.ServiceRef.Port))); problem != "" {
			say("Accepted", "NoService", problem, false)
		} else if problem := noExtension(deref(spec.ExtensionRefs), required, ns); problem != "" {
			say("Accepted", "NoExtension", problem, false)
		} else if spec.Isolation != nil && objects["isolation"] == nil {
			say("Accepted", "CannotIsolate", fmt.Sprintf("Service %s/%s, or Traefik's, selects no pods: there is nothing to close", ns, service), false)
		} else {
			say("Accepted", "Accepted", "", true)
		}
		reason, message, ok := f.check(ctx, req, required, cluster, Host(name, ns, cluster), observed)
		say("Protected", reason, message, ok)
	case "NoCluster", "NotJoined":
		// Perhaps only for a moment: what runs stays as it is, list included.
		for n, o := range observed {
			desired[n] = &resource.DesiredComposed{Resource: keep(o), Ready: resource.ReadyFalse}
		}
		say("Accepted", why, message, false)
		say("Protected", "NotAccepted", "see Accepted", false)
	default: // it cannot be shared, or no longer: nothing of it stays
		say("Accepted", why, message, false)
		say("Protected", "NotAccepted", "see Accepted", false)
	}
	if hasEndpoint(objectsOf(required[endpointsKey])) {
		say("Available", "Ready", "", true)
	} else {
		say("Available", "NoEndpoint", fmt.Sprintf("Service %s/%s has no ready pod", ns, service), false)
	}

	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		return errors.Wrap(err, "cannot set the desired resources")
	}
	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the desired XServiceExport")
	}
	dxr.Resource.Object["status"], dxr.Ready = status, ready
	return errors.Wrap(response.SetDesiredCompositeResource(rsp, dxr), "cannot set the XServiceExport's status")
}

// check calls the export as this cluster, once its route exists.
func (f *Function) check(ctx context.Context, req *fnv1.RunFunctionRequest, required map[string][]resource.Required, c Cluster, host string, observed map[resource.Name]resource.ObservedComposed) (string, string, bool) {
	if _, ok := observed["route"]; !ok {
		return "NotServed", "creating the route", false
	}
	creds, err := request.GetCredentials(req, tlsCredential)
	if err != nil {
		return "CannotCheck", "this cluster's certificate is missing: see its XCluster", false
	}
	ca, _, _ := unstructured.NestedString(only(required[caKey]), "data", "ca.crt")
	id, err := NewIdentity(c.Name, creds.Data["tls.crt"], creds.Data["tls.key"], []byte(ca), f.now())
	if err != nil {
		return "CannotCheck", "this cluster's certificate cannot be used: " + err.Error(), false
	}
	ip, _, _ := unstructured.NestedString(only(required[traefikKey]), "spec", "clusterIP")
	if net.ParseIP(ip) == nil {
		return "CannotCheck", "Traefik's Service has no ClusterIP: see the XCluster", false
	}
	return protected(ctx, id, net.JoinHostPort(ip, f.port), "gw."+c.Name+"."+c.Zone, host)
}

// noPort says why the Service cannot answer, or "".
func noPort(service map[string]any, name, ns string, port int64) string {
	if service == nil {
		return fmt.Sprintf("Service %s/%s does not exist", ns, name)
	}
	ports, _, _ := unstructured.NestedSlice(service, "spec", "ports")
	for _, p := range ports {
		if m, _ := p.(map[string]any); number(m["port"]) == port {
			return ""
		}
	}
	return fmt.Sprintf("Service %s/%s has no port %d", ns, name, port)
}

// noExtension names the first of the team's objects that does not exist, or "". Traefik does not say it: it answers 404 to everybody.
func noExtension(refs []v1alpha1.XServiceExportSpecExtensionRefsItem, required map[string][]resource.Required, ns string) string {
	for _, e := range refs {
		if only(required[extensionKey+deref(e.Name)]) == nil {
			return fmt.Sprintf("Middleware %s/%s does not exist: nobody gets in without it", ns, deref(e.Name))
		}
	}
	return ""
}

func hasEndpoint(slices []map[string]any) bool {
	for _, s := range slices {
		endpoints, _, _ := unstructured.NestedSlice(s, "endpoints")
		for _, e := range endpoints {
			m, _ := e.(map[string]any)
			if ready, found, _ := unstructured.NestedBool(m, "conditions", "ready"); ready || !found { // not said means ready
				return true
			}
		}
	}
	return false
}

func readyIf(ok bool) resource.Ready {
	if ok {
		return resource.ReadyTrue
	}
	return resource.ReadyFalse
}

func all(apiVersion, kind string) *fnv1.ResourceSelector {
	return &fnv1.ResourceSelector{ApiVersion: apiVersion, Kind: kind, Match: &fnv1.ResourceSelector_MatchLabels{MatchLabels: &fnv1.MatchLabels{Labels: map[string]string{}}}}
}

func withLabel(key, value string) *fnv1.ResourceSelector_MatchLabels {
	return &fnv1.ResourceSelector_MatchLabels{MatchLabels: &fnv1.MatchLabels{Labels: map[string]string{key: value}}}
}
