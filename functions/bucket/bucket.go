package main

import (
	"strings"

	"k8s.io/utils/ptr"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/resource"

	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	s3v1beta1 "dev.upbound.io/models/io/upbound/m/aws/s3/v1beta1"
)

// keyBucket is the composition resource name. Crossplane deletes a resource whose
// name is no longer composed, so a rename can delete live S3 buckets.
const keyBucket resource.Name = "bucket"

// bucket is the S3 bucket. Its external name is the XR's bucketName, so every
// control plane of a set refers to the same one.
type bucket struct{}

func (bucket) Validate(in *input) error {
	var missing []string
	if in.region == nil {
		missing = append(missing, "spec.parameters.region")
	}
	if in.bucketName == nil {
		missing = append(missing, "spec.parameters.bucketName")
	}
	if len(missing) > 0 {
		return errors.Errorf("required but not set: %s", strings.Join(missing, ", "))
	}
	return nil
}

func (bucket) Build(in *input) (built, error) {
	policies := make([]s3v1beta1.BucketSpecManagementPoliciesItem, len(in.managementPolicies))
	for i, p := range in.managementPolicies {
		policies[i] = s3v1beta1.BucketSpecManagementPoliciesItem(p)
	}
	resources, err := toComposedResources(map[resource.Name]any{
		keyBucket: &s3v1beta1.Bucket{
			APIVersion: ptr.To(s3v1beta1.BucketAPIVersions3AwsMUpboundIoV1Beta1),
			Kind:       ptr.To(s3v1beta1.BucketKindBucket),
			Metadata: &metav1.ObjectMeta{
				// No name: Crossplane generates one from the XR's, so several XRs
				// fit in a namespace, and keeps the name of a Bucket that exists.
				Namespace: ptr.To(in.namespace),
				Annotations: &map[string]string{
					"crossplane.io/composition-resource-name": string(keyBucket),
					"crossplane.io/external-name":             *in.bucketName,
				},
			},
			Spec: &s3v1beta1.BucketSpec{
				// Always set, also to ["*"], the provider's default. The next
				// pipeline step, function-management-policies, reduces the policies
				// to ["Observe"] on a standby, but only on a resource that has the
				// field. Without it the standby would manage the bucket too.
				ManagementPolicies: &policies,
				ProviderConfigRef: &s3v1beta1.BucketSpecProviderConfigRef{
					Kind: ptr.To("ProviderConfig"),
					Name: ptr.To(in.providerConfigName),
				},
				ForProvider: &s3v1beta1.BucketSpecForProvider{
					Region: in.region,
					Tags:   &map[string]string{"resilient.crossplane.io/managed": "true"},
				},
			},
		},
	})
	return built{resources: resources}, err
}
