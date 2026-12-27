package main

import (
	"encoding/json"

	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
)

// This file is the same in every function, and a test holds them together: each function is built on its own.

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

// only is the one object asked for by name, or nil.
func only(rs []resource.Required) map[string]any {
	if len(rs) != 1 {
		return nil
	}
	return rs[0].Resource.Object
}

func objectsOf(rs []resource.Required) []map[string]any {
	out := make([]map[string]any, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Resource.Object)
	}
	return out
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
