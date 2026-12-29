package main

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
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
	namespace     = "milkydns-system"
	tlsCredential = "cluster-tls" // the Secret milkydns-cluster-tls, which the Composition passes
	tlsSecret     = "milkydns-cluster-tls"
	caName        = "milkydns-fleet-ca"
	caKey         = "fleet-ca"
	serviceKey    = "gateway-service"
	slicesKey     = "gateway-endpoints"

	// soon is when to run again while something is wrong; otherwise it is a minute.
	soon = 15 * time.Second
)

// Function keeps this cluster in step with its fleet.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log  logging.Logger
	now  func() time.Time
	port string // of every gateway: 443, except in tests
}

// RunFunction reads the XCluster and its certificate, pulls the list, and returns the status.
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
		return errors.Wrap(err, "cannot get the observed XCluster")
	}
	var xc v1alpha1.XCluster
	if err := convert(oxr.Resource.Object, &xc); err != nil || xc.Spec == nil || xc.Spec.Hub == nil {
		return errors.Wrap(errors.Join(err, errors.New("incomplete")), "cannot read the XCluster's spec")
	}
	cluster := oxr.Resource.GetName()
	ref := deref(xc.Spec.GatewayServiceRef)
	rsp.Requirements = &fnv1.Requirements{Resources: map[string]*fnv1.ResourceSelector{
		caKey:      byName("v1", "ConfigMap", namespace, caName),
		serviceKey: byName("v1", "Service", deref(ref.Namespace), deref(ref.Name)),
		slicesKey: {
			ApiVersion: "discovery.k8s.io/v1", Kind: "EndpointSlice", Namespace: ref.Namespace,
			Match: &fnv1.ResourceSelector_MatchLabels{MatchLabels: &fnv1.MatchLabels{Labels: map[string]string{"kubernetes.io/service-name": deref(ref.Name)}}},
		},
	}}
	if _, asked := req.GetRequiredResources()[caKey]; !asked {
		return nil // Crossplane calls again with it: until then, call nobody and conclude nothing
	}

	s := f.join(ctx, req, cluster, *xc.Spec.Hub, lastList(xc.Status))
	status := s.status()
	if s.file.Zone != "" {
		problem := ""
		if s.problem != "" {
			problem = "this cluster cannot call: " + s.problem
		}
		seen := checkPeers(ctx, s.identity, problem, cluster, f.port, s.file, lastPeers(xc.Status), f.now())
		status["peers"] = peerStatus(seen)
		if slices.ContainsFunc(seen, func(p Peer) bool { return p.Failures > 0 }) {
			rsp.GetMeta().Ttl = durationpb.New(soon) // to know soon whether it was only once, or that the peer is back
		}
	}
	if err := f.compose(req, rsp, cluster, *xc.Spec, &s, status); err != nil {
		return err
	}
	ready := resource.ReadyTrue
	for _, c := range s.conditions {
		if c.ok {
			response.ConditionTrue(rsp, c.kind, c.reason).WithMessage(c.message)
			continue
		}
		response.ConditionFalse(rsp, c.kind, c.reason).WithMessage(c.message)
		if c.warning {
			continue
		}
		rsp.GetMeta().Ttl = durationpb.New(soon)
		if c.kind != "HubReachable" { // without the hub, this cluster works on
			ready = resource.ReadyFalse
		}
	}

	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the desired XCluster")
	}
	dxr.Resource.Object["status"], dxr.Ready = status, ready
	return errors.Wrap(response.SetDesiredCompositeResource(rsp, dxr), "cannot set the XCluster's status")
}

// compose renders the gateway, the DNS and the peers of the list in use, and says whether they are ready.
func (f *Function) compose(req *fnv1.RunFunctionRequest, rsp *fnv1.RunFunctionResponse, cluster string, spec v1alpha1.XClusterSpec, s *membership, status map[string]any) error {
	required, err := request.GetRequiredResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot read this cluster's Traefik")
	}
	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the observed resources")
	}
	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the desired resources")
	}
	say := func(reason, message string, ok bool) {
		s.conditions = append(s.conditions, condition{kind: "RoutesReady", reason: reason, message: message, ok: ok})
	}

	ref := deref(spec.GatewayServiceRef)
	traefik, problem := readTraefik(deref(ref.Namespace), deref(ref.Name), only(required[serviceKey]), objectsOf(required[slicesKey]), portsBefore(observed), 80, 443)
	if _, err := netip.ParseAddr(traefik.ClusterIP); problem == "" && err != nil {
		problem = fmt.Sprintf("Service %s/%s has no ClusterIP: pods need one to call", deref(ref.Namespace), deref(ref.Name))
	}
	ca := ""
	if cm := only(required[caKey]); cm != nil {
		ca, _, _ = unstructured.NestedString(cm, "data", "ca.crt")
	}
	switch {
	case s.file.Zone == "":
		say("NotJoined", "there is no member list yet", false)
	case problem != "" || ca == "":
		if problem == "" {
			problem = "the fleet CA is missing"
		}
		// What already runs stays: a Service or a CA that is missing for a moment must not cut the cluster off.
		for n, o := range observed {
			desired[n] = &resource.DesiredComposed{Resource: keep(o), Ready: resource.ReadyFalse}
		}
		say("CannotRender", problem, false)
	default:
		_, policy := observed["guard"]
		_, binding := observed["guard-binding"]
		objects := Render(cluster, spec, s.file, traefik, ca, policy && binding)
		waiting := ""
		for _, n := range slices.Sorted(maps.Keys(objects)) {
			cd := composed.New()
			cd.Object = objects[n]
			why := notReady(n, observed)
			if waiting == "" {
				waiting = why
			}
			desired[resource.Name(n)] = &resource.DesiredComposed{Resource: cd, Ready: readyIf(why == "")}
		}
		if waiting == "" {
			say("Rendered", "", true)
		} else {
			say("Waiting", waiting, false)
		}
	}
	if o, ok := observed["dns-service"]; ok {
		if ip, _, _ := unstructured.NestedString(o.Resource.Object, "spec", "clusterIP"); ip != "" {
			status["dnsAddress"] = ip
		}
	}
	return errors.Wrap(response.SetDesiredComposedResources(rsp, desired), "cannot set the desired resources")
}

func readyIf(ok bool) resource.Ready {
	if ok {
		return resource.ReadyTrue
	}
	return resource.ReadyFalse
}

// portsBefore are the ports the Gateway already uses, for when Traefik has no running pod to ask.
func portsBefore(observed map[resource.Name]resource.ObservedComposed) map[int64]int64 {
	gw, ok := observed["gateway"]
	if !ok {
		return nil
	}
	out := map[int64]int64{}
	listeners, _, _ := unstructured.NestedSlice(gw.Resource.Object, "spec", "listeners")
	for _, l := range listeners {
		m, _ := l.(map[string]any)
		out[map[any]int64{"pods": 80, "members": 443}[m["name"]]] = number(m["port"])
	}
	return out
}

// notReady says why an object is not ready yet, or "".
func notReady(n string, observed map[resource.Name]resource.ObservedComposed) string {
	o, ok := observed[resource.Name(n)]
	if !ok {
		return "creating " + n
	}
	obj := o.Resource.Object
	switch {
	case n == "dns-server" && !hasCondition(obj, "Available", "status", "conditions"):
		return "the fleet's DNS is not running yet"
	case n == "gateway":
		if why := refused(obj); why != "" {
			return "Traefik refuses the gateway: " + why
		}
		if !hasCondition(obj, "Programmed", "status", "conditions") {
			return "Traefik has not taken the gateway yet"
		}
	case strings.HasSuffix(n, "-httproute"):
		parents, _, _ := unstructured.NestedSlice(obj, "status", "parents")
		if !slices.ContainsFunc(parents, func(p any) bool { m, _ := p.(map[string]any); return hasCondition(m, "Accepted", "conditions") }) {
			return "Traefik has not accepted " + n + " yet"
		}
	}
	return ""
}

type condition struct {
	kind, reason, message string
	ok                    bool
	warning               bool // somebody should act, but everything works
}

// membership is what is known after one run: the list in use, new or remembered, and how it went.
type membership struct {
	file       File
	identity   *Identity
	trusted    []Authority
	problem    string // why the identity cannot be used, or ""
	conditions []condition
}

func (f *Function) join(ctx context.Context, req *fnv1.RunFunctionRequest, cluster string, hub v1alpha1.XClusterSpecHub, last File) membership {
	m := membership{file: last}
	notJoined := func(reason, message string) membership {
		if reason != "NotListed" && reason != "NeverPulled" {
			m.problem = message
		}
		m.conditions = append(m.conditions, condition{kind: "Joined", reason: reason, message: message})
		return m
	}

	creds, err := request.GetCredentials(req, tlsCredential)
	if err != nil || len(creds.Data["tls.crt"]) == 0 {
		m.conditions = append(m.conditions, condition{kind: "CertificateHealthy", reason: "Missing", message: "there is none yet"})
		return notJoined("NoCertificate", fmt.Sprintf("store this cluster's certificate in Secret %s/%s", namespace, tlsSecret))
	}
	ca := ""
	if required, err := request.GetRequiredResources(req); err == nil && only(required[caKey]) != nil {
		ca, _, _ = unstructured.NestedString(only(required[caKey]), "data", "ca.crt")
	}
	if ca == "" {
		return notJoined("NoFleetCA", fmt.Sprintf("store the fleet CA in ConfigMap %s/%s, as ca.crt", namespace, caName))
	}
	id, err := NewIdentity(cluster, creds.Data["tls.crt"], creds.Data["tls.key"], []byte(ca), f.now())
	if !id.Expires.IsZero() {
		m.identity = &id
	}
	m.trusted = authorities([]byte(ca), f.now())
	m.conditions = append(m.conditions, certificateHealth(id, err, m.trusted, f.now()))
	if err != nil {
		return notJoined("BadCertificate", err.Error())
	}

	file, err := Pull(ctx, id, deref(hub.Host), net.JoinHostPort(deref(hub.Address), f.port))
	if err == nil && file.TrustDomain != id.TrustDomain {
		err = fmt.Errorf("the fleet's trust domain is %s, this cluster's certificate says %s", file.TrustDomain, id.TrustDomain)
	}
	if err != nil {
		f.log.Info("cannot pull the list", "cluster", cluster, "error", err)
		m.conditions = append(m.conditions, condition{kind: "HubReachable", reason: "PullFailed", message: plain(err)})
		if !last.Lists(cluster) {
			return notJoined("NeverPulled", "the member list was never pulled")
		}
		m.conditions = append(m.conditions, condition{kind: "Joined", reason: "LastList", message: "using the last list, revision " + last.Revision, ok: true})
		return m
	}
	m.conditions = append(m.conditions, condition{kind: "HubReachable", reason: "Pulled", ok: true})
	m.file = file
	if !file.Lists(cluster) {
		m.file.Clusters = nil // it has left the fleet: it reaches nobody
		return notJoined("NotListed", fmt.Sprintf("the XFleet does not list %s", cluster))
	}
	m.conditions = append(m.conditions, condition{kind: "Joined", reason: "Listed", ok: true})
	return m
}

func (m membership) status() map[string]any {
	s := map[string]any{}
	if m.file.Revision != "" {
		members := make([]any, 0, len(m.file.Clusters))
		for _, c := range m.file.Clusters {
			e := map[string]any{"name": c.Name}
			if c.Address != "" {
				e["address"] = c.Address
			}
			members = append(members, e)
		}
		s["zone"], s["trustDomain"], s["revision"] = m.file.Zone, m.file.TrustDomain, m.file.Revision
		s["healthCheckTimeout"], s["members"] = m.file.HealthCheck.Timeout, members
	}
	if m.identity != nil {
		s["certificate"] = map[string]any{"expires": m.identity.Expires.UTC().Format(time.RFC3339), "expiresSoon": m.identity.ExpiresSoon, "signedBy": m.identity.SignedBy}
		if m.identity.Root != "" {
			s["certificate"].(map[string]any)["fleetCA"] = m.identity.Root
		}
	}
	if len(m.trusted) > 0 {
		list := make([]any, 0, len(m.trusted))
		for _, a := range m.trusted {
			list = append(list, map[string]any{"name": a.Name, "fingerprint": a.Fingerprint, "expires": a.Expires.UTC().Format(time.RFC3339)})
		}
		s["fleetCAs"] = list
	}
	return s
}

func peerStatus(peers []Peer) []any {
	out := make([]any, 0, len(peers))
	for _, p := range peers {
		e := map[string]any{"name": p.Name, "state": p.State, "since": p.Since}
		if p.Reason != "" {
			e["reason"], e["failures"] = p.Reason, int64(p.Failures)
		}
		out = append(out, e)
	}
	return out
}

func lastPeers(s *v1alpha1.XClusterStatus) map[string]Peer {
	out := map[string]Peer{}
	if s == nil {
		return out
	}
	for _, p := range deref(s.Peers) {
		last := Peer{Name: deref(p.Name), State: deref(p.State), Reason: deref(p.Reason), Failures: deref(p.Failures)}
		if p.Since != nil {
			last.Since = p.Since.UTC().Format(time.RFC3339)
		}
		out[last.Name] = last
	}
	return out
}

// lastList is the list this cluster accepted before, from its own status.
func lastList(s *v1alpha1.XClusterStatus) File {
	f := File{}
	if s == nil {
		return f
	}
	f.Version, f.Zone, f.TrustDomain, f.Revision = 1, deref(s.Zone), deref(s.TrustDomain), deref(s.Revision)
	f.HealthCheck.Timeout = deref(s.HealthCheckTimeout)
	for _, m := range deref(s.Members) {
		f.Clusters = append(f.Clusters, Member{Name: deref(m.Name), Address: deref(m.Address)})
	}
	return f
}
