package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

func serve(list string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/fleet.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, list)
	})
}

// scene is what the function sees: the XCluster, its certificate, the fleet CA and where the hub listens.
type scene struct {
	xr       string
	crt, key []byte
	ca       []byte
	port     string

	noTraefik bool
	observed  map[string]string
}

const (
	service = `{"apiVersion":"v1","kind":"Service","metadata":{"name":"traefik","namespace":"edge"},"spec":{"clusterIP":"10.96.0.7","selector":{"app":"traefik"},
  "ports":[{"name":"web","port":80,"targetPort":"web","protocol":"TCP"},{"name":"websecure","port":443,"targetPort":"websecure","protocol":"TCP"}]}}`
	endpoints = `{"apiVersion":"discovery.k8s.io/v1","kind":"EndpointSlice","metadata":{"name":"traefik-x","namespace":"edge"},
  "ports":[{"name":"web","port":8000},{"name":"websecure","port":8443}]}`
)

func (s scene) run(t *testing.T) *fnv1.RunFunctionResponse {
	t.Helper()
	req := &fnv1.RunFunctionRequest{
		Observed:          &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(s.xr)}},
		Desired:           &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(s.xr)}},
		RequiredResources: map[string]*fnv1.Resources{caKey: {}},
		Credentials:       map[string]*fnv1.Credentials{},
	}
	if !s.noTraefik {
		req.RequiredResources[serviceKey] = &fnv1.Resources{Items: []*fnv1.Resource{{Resource: resource.MustStructJSON(service)}}}
		req.RequiredResources[slicesKey] = &fnv1.Resources{Items: []*fnv1.Resource{{Resource: resource.MustStructJSON(endpoints)}}}
	}
	req.Observed.Resources = map[string]*fnv1.Resource{}
	for n, o := range s.observed {
		req.Observed.Resources[n] = &fnv1.Resource{Resource: resource.MustStructJSON(o)}
	}
	if s.ca != nil {
		b, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "data": map[string]string{"ca.crt": string(s.ca)}})
		cm := resource.MustStructJSON(string(b))
		req.RequiredResources[caKey].Items = []*fnv1.Resource{{Resource: cm}}
	}
	if s.crt != nil {
		req.Credentials[tlsCredential] = &fnv1.Credentials{Source: &fnv1.Credentials_CredentialData{CredentialData: &fnv1.CredentialData{
			Data: map[string][]byte{"tls.crt": s.crt, "tls.key": s.key}}}}
	}
	f := &Function{log: logging.NewNopLogger(), now: func() time.Time { return now }, port: s.port}
	rsp, err := f.RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rsp.GetResults() {
		if r.GetSeverity() == fnv1.Severity_SEVERITY_FATAL {
			t.Fatalf("fatal: %s", r.GetMessage())
		}
	}
	return rsp
}
