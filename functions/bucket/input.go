package main

import (
	"k8s.io/utils/ptr"

	"github.com/crossplane/function-sdk-go/errors"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"

	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	platforms3v1alpha1 "dev.upbound.io/models/io/upbound/platform/aws/s3/v1alpha1"
)

// input is everything a run needs, read once from the request and never
// changed.
type input struct {
	namespace string

	// The XR's spec.parameters, defaulted. A nil pointer is a required parameter
	// that the XR doesn't set.
	region             *string
	bucketName         *string
	providerConfigName string
	managementPolicies []string // empty when the XR asks for an empty list
}

func newInput(req *fnv1.RunFunctionRequest) (*input, error) {
	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		return nil, errors.Wrap(err, "cannot get observed composite resource")
	}
	var xr platforms3v1alpha1.Bucket
	if err := convertViaJSON(&xr, oxr.Resource); err != nil {
		return nil, errors.Wrap(err, "cannot convert composite resource")
	}
	spec := ptr.Deref(xr.Spec, platforms3v1alpha1.BucketSpec{})
	p := ptr.Deref(spec.Parameters, platforms3v1alpha1.BucketSpecParameters{})
	return &input{
		// On a control plane the XR always has a namespace. In a local render it
		// may have none.
		namespace:          ptr.Deref(ptr.Deref(xr.Metadata, metav1.ObjectMeta{}).Namespace, "default"),
		region:             p.Region,
		bucketName:         p.BucketName,
		providerConfigName: ptr.Deref(p.ProviderConfigName, "default"),
		managementPolicies: ptr.Deref(p.ManagementPolicies, []string{"*"}),
	}, nil
}
