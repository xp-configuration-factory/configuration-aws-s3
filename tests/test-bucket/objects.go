package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"k8s.io/utils/ptr"

	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
	s3v1beta1 "dev.upbound.io/models/io/upbound/m/aws/s3/v1beta1"
	platforms3v1alpha1 "dev.upbound.io/models/io/upbound/platform/aws/s3/v1alpha1"
)

const (
	xrAPIVersion = "s3.aws.platform.upbound.io/v1alpha1"
	xrKind       = "Bucket"

	bucketAPIVersion = string(s3v1beta1.BucketAPIVersions3AwsMUpboundIoV1Beta1)
	bucketKind       = string(s3v1beta1.BucketKindBucket)

	resourceNameAnnotation = "crossplane.io/composition-resource-name"
	externalNameAnnotation = "crossplane.io/external-name"
)

// An object is a resource, or a part of one, as a plain map: unlike the typed models it can carry an expression key.
type object = map[string]any

// A testCase expects an XR with these parameters to compose the Bucket with wantPolicies as its managementPolicies.
type testCase struct {
	name          string
	xrName        string // "shared" if empty
	namespace     string // "default" if empty
	parameters    platforms3v1alpha1.BucketSpecParameters
	controlPlanes []object
	observed      []object
	wantName      string // of the Bucket; generated from the XR's name if empty
	wantPolicies  []string
	wantStatus    object // what the XR's status has besides the bucketName
}

func (c testCase) build() metav1alpha1.CompositionTest {
	if c.xrName == "" {
		c.xrName = "shared"
	}
	if c.namespace == "" {
		c.namespace = "default"
	}
	spec := &metav1alpha1.CompositionTestSpec{
		CompositionPath: ptr.To("apis/bucket/composition.yaml"),
		XrdPath:         ptr.To("apis/bucket/definition.yaml"),
		TimeoutSeconds:  ptr.To(60),
		Validate:        ptr.To(true),
		Xr: &object{
			"apiVersion": xrAPIVersion,
			"kind":       xrKind,
			"metadata":   object{"name": c.xrName, "namespace": c.namespace},
			"spec":       object{"parameters": c.parameters},
		},
		AssertResources: &[]object{c.wantBucket(), c.wantComposite()},
	}
	if len(c.controlPlanes) > 0 {
		spec.ExtraResources = &c.controlPlanes
	}
	if len(c.observed) > 0 {
		spec.ObservedResources = &c.observed
	}
	return metav1alpha1.CompositionTest{
		APIVersion: ptr.To(metav1alpha1.CompositionTestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.CompositionTestKindCompositionTest),
		Metadata:   &metav1.ObjectMeta{Name: ptr.To(c.name)},
		Spec:       spec,
	}
}

// wantBucket is the composed Bucket, whole. A surplus annotation or label fails too, except for the labels that Crossplane
// sets.
func (c testCase) wantBucket() object {
	policies := make([]s3v1beta1.BucketSpecManagementPoliciesItem, len(c.wantPolicies))
	for i, p := range c.wantPolicies {
		policies[i] = s3v1beta1.BucketSpecManagementPoliciesItem(p)
	}
	annotations := object{
		resourceNameAnnotation: "bucket",
		externalNameAnnotation: *c.parameters.BucketName,
	}
	metadata := object{
		"namespace":                 c.namespace,
		"annotations":               annotations,
		"(sort(keys(annotations)))": slices.Sorted(maps.Keys(annotations)),
		"(keys(labels)[?!starts_with(@, 'crossplane.io/')])": []string{},
	}
	maps.Copy(metadata, c.bucketName())
	return object{
		"apiVersion": bucketAPIVersion,
		"kind":       bucketKind,
		"metadata":   metadata,
		"spec": exact(toObject(s3v1beta1.BucketSpec{
			ManagementPolicies: &policies,
			ForProvider: &s3v1beta1.BucketSpecForProvider{
				Region: c.parameters.Region,
				Tags:   &map[string]string{"resilient.crossplane.io/managed": "true"},
			},
			ProviderConfigRef: &s3v1beta1.BucketSpecProviderConfigRef{
				Kind: ptr.To("ProviderConfig"),
				Name: ptr.To(ptr.Deref(c.parameters.ProviderConfigName, "default")),
			},
		})),
	}
}

// wantComposite is the XR: its status, and the Bucket as the only composed resource. A list matches only as a whole, so a
// surplus resource fails.
func (c testCase) wantComposite() object {
	status := object{
		"bucketName":                    *c.parameters.BucketName,
		"(keys(@)[?@ != 'conditions'])": []string{"bucketName"},
	}
	maps.Copy(status, c.wantStatus)
	bucketRef := object{"apiVersion": bucketAPIVersion, "kind": bucketKind}
	maps.Copy(bucketRef, c.bucketName())
	return object{
		"apiVersion": xrAPIVersion,
		"kind":       xrKind,
		"metadata":   object{"name": c.xrName, "namespace": c.namespace},
		"spec":       object{"crossplane": object{"resourceRefs": []object{bucketRef}}},
		"status":     status,
	}
}

// bucketName expects the name of the composed Bucket: wantName, or one that Crossplane generated from the XR's name, so that
// the Buckets of several XRs in a namespace don't collide.
func (c testCase) bucketName() object {
	if c.wantName != "" {
		return object{"name": c.wantName}
	}
	return object{fmt.Sprintf("(regex_match('^%s-[0-9a-f]{12}$', name))", c.xrName): true}
}

// controlPlane is a ResilientControlPlane as it is on the control plane, without a status if role is empty. The project has
// no model for it.
func controlPlane(namespace, role string) object {
	o := object{
		"apiVersion": "resilient.platform.upbound.io/v1alpha1",
		"kind":       "ResilientControlPlane",
		"metadata":   object{"name": "resilience", "namespace": namespace},
	}
	if role != "" {
		o["status"] = object{"role": role}
	}
	return o
}

// exact is o with the complete set of keys pinned on every map in it. assertResources matches maps as subsets, so a surplus
// key would pass otherwise.
func exact(o object) object {
	out := object{"(sort(keys(@)))": slices.Sorted(maps.Keys(o))}
	for k, v := range o {
		if m, ok := v.(object); ok {
			v = exact(m)
		}
		out[k] = v
	}
	return out
}

// toObject converts a model through JSON, which leaves out the fields that aren't set.
func toObject(model any) object {
	var o object
	bs, err := json.Marshal(model)
	if err == nil {
		err = json.Unmarshal(bs, &o)
	}
	if err != nil {
		panic(fmt.Sprintf("converting %T: %v", model, err))
	}
	return o
}
