package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"time"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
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
	ns := namespace
	rsp.Requirements = &fnv1.Requirements{Resources: map[string]*fnv1.ResourceSelector{
		caKey: {ApiVersion: "v1", Kind: "ConfigMap", Namespace: &ns, Match: &fnv1.ResourceSelector_MatchName{MatchName: caName}},
	}}
	if _, asked := req.GetRequiredResources()[caKey]; !asked {
		return nil // Crossplane calls again with it: until then, call nobody and conclude nothing
	}

	s := f.join(ctx, req, cluster, *xc.Spec.Hub, lastList(xc.Status))
	for _, c := range s.conditions {
		if c.ok {
			response.ConditionTrue(rsp, c.kind, c.reason).WithMessage(c.message)
			continue
		}
		response.ConditionFalse(rsp, c.kind, c.reason).WithMessage(c.message)
		rsp.GetMeta().Ttl = durationpb.New(soon)
	}

	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		return errors.Wrap(err, "cannot get the desired XCluster")
	}
	dxr.Resource.Object["status"] = s.status()
	return errors.Wrap(response.SetDesiredCompositeResource(rsp, dxr), "cannot set the XCluster's status")
}

type condition struct {
	kind, reason, message string
	ok                    bool
}

// membership is what is known after one run: the list in use, new or remembered, and how it went.
type membership struct {
	file       File
	identity   *Identity
	conditions []condition
}

func (f *Function) join(ctx context.Context, req *fnv1.RunFunctionRequest, cluster string, hub v1alpha1.XClusterSpecHub, last File) membership {
	m := membership{file: last}
	notJoined := func(reason, message string) membership {
		m.conditions = append(m.conditions, condition{kind: "Joined", reason: reason, message: message})
		return m
	}

	creds, err := request.GetCredentials(req, tlsCredential)
	if err != nil || len(creds.Data["tls.crt"]) == 0 {
		return notJoined("NoCertificate", fmt.Sprintf("store this cluster's certificate in Secret %s/%s", namespace, tlsSecret))
	}
	ca := ""
	if required, err := request.GetRequiredResources(req); err == nil && len(required[caKey]) == 1 {
		ca, _, _ = unstructured.NestedString(required[caKey][0].Resource.Object, "data", "ca.crt")
	}
	if ca == "" {
		return notJoined("NoFleetCA", fmt.Sprintf("store the fleet CA in ConfigMap %s/%s, as ca.crt", namespace, caName))
	}
	id, err := NewIdentity(cluster, creds.Data["tls.crt"], creds.Data["tls.key"], []byte(ca), f.now())
	if !id.Expires.IsZero() {
		m.identity = &id
	}
	if err != nil {
		return notJoined("BadCertificate", err.Error())
	}

	file, err := Pull(ctx, id, deref(hub.Host), net.JoinHostPort(deref(hub.Address), f.port))
	if err == nil && file.TrustDomain != id.TrustDomain {
		err = fmt.Errorf("the fleet's trust domain is %s, this cluster's certificate says %s", file.TrustDomain, id.TrustDomain)
	}
	if err != nil {
		f.log.Info("cannot pull the list", "cluster", cluster, "error", err)
		m.conditions = append(m.conditions, condition{kind: "HubReachable", reason: "PullFailed", message: err.Error()})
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
		s["certificate"] = map[string]any{"expires": m.identity.Expires.UTC().Format(time.RFC3339), "expiresSoon": m.identity.ExpiresSoon}
	}
	return s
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

func convert(in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}
