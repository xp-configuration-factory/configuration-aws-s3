package main

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

func mustResource(t *testing.T, v any) *fnv1.Resource {
	t.Helper()
	bs, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return &fnv1.Resource{Resource: resource.MustStructJSON(string(bs))}
}

func xr(t *testing.T, spec map[string]any) *fnv1.Resource {
	t.Helper()
	return mustResource(t, map[string]any{
		"apiVersion": "s3.aws.platform.upbound.io/v1alpha1",
		"kind":       "Bucket",
		"metadata":   map[string]any{"name": "orders", "namespace": "team-a"},
		"spec":       spec,
	})
}

// required are the parameters the function needs.
func required() map[string]any {
	return map[string]any{"region": "eu-central-1", "bucketName": "orders-archive"}
}

func run(t *testing.T, req *fnv1.RunFunctionRequest) *fnv1.RunFunctionResponse {
	t.Helper()
	rsp, err := (&Function{log: logging.NewNopLogger()}).RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return rsp
}

// wantBucket is the complete Bucket of an XR with only the required parameters.
// It has no name: Crossplane generates one, or keeps the one of a Bucket that
// exists.
func wantBucket() map[string]any {
	return map[string]any{
		"apiVersion": "s3.aws.m.upbound.io/v1beta1",
		"kind":       "Bucket",
		"metadata": map[string]any{
			"namespace": "team-a",
			"annotations": map[string]any{
				"crossplane.io/composition-resource-name": "bucket",
				"crossplane.io/external-name":             "orders-archive",
			},
		},
		"spec": map[string]any{
			"managementPolicies": []any{"*"},
			"providerConfigRef":  map[string]any{"kind": "ProviderConfig", "name": "default"},
			"forProvider": map[string]any{
				"region": "eu-central-1",
				"tags":   map[string]any{"resilient.crossplane.io/managed": "true"},
			},
		},
	}
}

func TestBucket(t *testing.T) {
	observed := map[string]*fnv1.Resource{"bucket": mustResource(t, map[string]any{
		"apiVersion": "s3.aws.m.upbound.io/v1beta1",
		"kind":       "Bucket",
		"metadata":   map[string]any{"name": "bucket", "annotations": map[string]any{"crossplane.io/external-name": "previous"}},
		"status":     map[string]any{"atProvider": map[string]any{"id": "previous"}},
	})}
	cases := map[string]struct {
		parameters map[string]any
		observed   map[string]*fnv1.Resource
		want       map[string]any // the spec fields that differ from wantBucket
	}{
		// managementPolicies is there also when the XR doesn't set it: the step
		// that makes a standby observe only changes a resource that has it.
		"OnlyRequired": {},
		"ProviderConfig": {
			parameters: map[string]any{"providerConfigName": "other"},
			want:       map[string]any{"providerConfigRef": map[string]any{"kind": "ProviderConfig", "name": "other"}},
		},
		"ManagementPoliciesInOrder": {
			parameters: map[string]any{"managementPolicies": []any{"Update", "Create", "Observe"}},
			want:       map[string]any{"managementPolicies": []any{"Update", "Create", "Observe"}},
		},
		"ManagementPoliciesDefault": {parameters: map[string]any{"managementPolicies": []any{"*"}}},
		"ManagementPoliciesEmpty": {
			parameters: map[string]any{"managementPolicies": []any{}},
			want:       map[string]any{"managementPolicies": []any{}},
		},
		"Observed": {observed: observed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			parameters := required()
			maps.Copy(parameters, tc.parameters)
			rsp := run(t, &fnv1.RunFunctionRequest{Observed: &fnv1.State{
				Composite: xr(t, map[string]any{"parameters": parameters}),
				Resources: tc.observed,
			}})
			if r := rsp.GetResults(); len(r) != 0 {
				t.Fatalf("results: want none, got %v", r)
			}

			want := wantBucket()
			maps.Copy(want["spec"].(map[string]any), tc.want)
			got := map[string]any{}
			for n, r := range rsp.GetDesired().GetResources() {
				got[n] = r.GetResource().AsMap()
				if r.GetReady() != fnv1.Ready_READY_UNSPECIFIED {
					t.Errorf("%s: readiness is set, want it left to a later step", n)
				}
			}
			if diff := cmp.Diff(map[string]any{"bucket": want}, got); diff != "" {
				t.Errorf("composed resources (-want +got):\n%s", diff)
			}
			wantStatus := map[string]any{"bucketName": "orders-archive"}
			if diff := cmp.Diff(wantStatus, rsp.GetDesired().GetComposite().GetResource().AsMap()["status"]); diff != "" {
				t.Errorf("status (-want +got):\n%s", diff)
			}
		})
	}
}

// A local render accepts an XR without a namespace.
func TestNamespaceDefault(t *testing.T) {
	rsp := run(t, &fnv1.RunFunctionRequest{Observed: &fnv1.State{Composite: mustResource(t, map[string]any{
		"apiVersion": "s3.aws.platform.upbound.io/v1alpha1",
		"kind":       "Bucket",
		"metadata":   map[string]any{"name": "orders"},
		"spec":       map[string]any{"parameters": required()},
	})}})
	want := wantBucket()
	want["metadata"].(map[string]any)["namespace"] = "default"
	if diff := cmp.Diff(want, rsp.GetDesired().GetResources()["bucket"].GetResource().AsMap()); diff != "" {
		t.Errorf("Bucket (-want +got):\n%s", diff)
	}
}

// Nothing is composed from an incomplete XR, and what earlier steps desire
// stays as it was.
func TestMissingParameters(t *testing.T) {
	cases := map[string]struct {
		spec map[string]any
		want string
	}{
		"Parameters": {map[string]any{}, "required but not set: spec.parameters.region, spec.parameters.bucketName"},
		"Region": {
			map[string]any{"parameters": map[string]any{"bucketName": "orders-archive"}},
			"required but not set: spec.parameters.region",
		},
		"BucketName": {
			map[string]any{"parameters": map[string]any{"region": "eu-central-1"}},
			"required but not set: spec.parameters.bucketName",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			earlier := &fnv1.State{Resources: map[string]*fnv1.Resource{
				"earlier": mustResource(t, map[string]any{"apiVersion": "v1", "kind": "ConfigMap"}),
			}}
			rsp := run(t, &fnv1.RunFunctionRequest{Observed: &fnv1.State{Composite: xr(t, tc.spec)}, Desired: earlier})
			want := []*fnv1.Result{{Severity: fnv1.Severity_SEVERITY_FATAL, Message: tc.want}}
			if diff := cmp.Diff(want, rsp.GetResults(), protocmp.Transform(), protocmp.IgnoreFields(&fnv1.Result{}, "target")); diff != "" {
				t.Errorf("results (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(earlier, rsp.GetDesired(), protocmp.Transform()); diff != "" {
				t.Errorf("desired state (-want +got):\n%s", diff)
			}
		})
	}
}

// What earlier pipeline steps desire is added to, never replaced.
func TestEarlierStepsAreKept(t *testing.T) {
	rsp := run(t, &fnv1.RunFunctionRequest{
		Observed: &fnv1.State{Composite: xr(t, map[string]any{"parameters": required()})},
		Desired: &fnv1.State{
			Composite: mustResource(t, map[string]any{"status": map[string]any{"earlier": "kept"}}),
			Resources: map[string]*fnv1.Resource{"earlier": mustResource(t, map[string]any{"apiVersion": "v1", "kind": "ConfigMap"})},
		},
	})
	if r := rsp.GetResults(); len(r) != 0 {
		t.Fatalf("results: want none, got %v", r)
	}
	for _, n := range []string{"earlier", "bucket"} {
		if _, ok := rsp.GetDesired().GetResources()[n]; !ok {
			t.Errorf("%s isn't desired", n)
		}
	}
	want := map[string]any{"earlier": "kept", "bucketName": "orders-archive"}
	if diff := cmp.Diff(want, rsp.GetDesired().GetComposite().GetResource().AsMap()["status"]); diff != "" {
		t.Errorf("status (-want +got):\n%s", diff)
	}
}

// alsoBucket builds a resource under the name that bucket uses.
type alsoBucket struct{ noValidate }

func (alsoBucket) Build(*input) (built, error) {
	resources, err := toComposedResources(map[resource.Name]any{keyBucket: map[string]any{"kind": "Other"}})
	return built{resources: resources}, err
}

func TestSameResourceTwiceIsAnError(t *testing.T) {
	name := "orders-archive"
	in := &input{region: &name, bucketName: &name}
	_, err := compose(in, []component{bucket{}, alsoBucket{}}, nil)
	want := "more than one component builds the resource bucket"
	if err == nil || err.Error() != want {
		t.Errorf("error: want %q, got %v", want, err)
	}
}
