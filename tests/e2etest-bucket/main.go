// Package main generates the E2ETest for the Bucket composition: apply a Bucket,
// wait for Ready, delete it. It creates a real S3 bucket and deletes it again.
// The ProviderConfig authenticates by web identity; the output holds no secret.
//
// Only the leader of a set of control planes manages the S3 bucket; without one
// the composition reduces the Bucket to ["Observe"] and nothing is created. The
// leader here is a stand-in: a minimal CustomResourceDefinition for
// ResilientControlPlane and one object of it that says status.role: leader. The
// real type comes with configuration-resilient-ctp, which elects the leader and
// writes the role. So this test shows what a leader does with the bucket, and
// says nothing about election or failover.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	metav1 "dev.upbound.io/models/io/k8s/meta/v1"
	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
	awsv1beta1 "dev.upbound.io/models/io/upbound/m/aws/v1beta1"
	platforms3v1alpha1 "dev.upbound.io/models/io/upbound/platform/aws/s3/v1alpha1"
)

// namespace holds the Bucket, and with it the ProviderConfig and the
// ResilientControlPlane: both are looked up in the Bucket's namespace.
const namespace = "default"

func main() {
	test := metav1alpha1.E2ETest{
		APIVersion: ptr.To(metav1alpha1.E2ETestAPIVersionmetaDevUpboundIoV1Alpha1),
		Kind:       ptr.To(metav1alpha1.E2ETestKindE2ETest),
		Metadata:   &metav1.ObjectMeta{Name: ptr.To("bucket")},
		Spec: &metav1alpha1.E2ETestSpec{
			Crossplane: &metav1alpha1.E2ETestSpecCrossplane{
				AutoUpgrade: &metav1alpha1.E2ETestSpecCrossplaneAutoUpgrade{
					Channel: ptr.To(metav1alpha1.E2ETestSpecCrossplaneAutoUpgradeChannelNone),
				},
				State:   ptr.To(metav1alpha1.E2ETestSpecCrossplaneStateRunning),
				Version: ptr.To("2.5.0-up.2"),
			},
			DefaultConditions: &[]string{"Ready"},
			InitResources: &[]metav1alpha1.E2ETestSpecInitResourcesItem{
				activationPolicy(),
				resilientControlPlaneCRD(),
			},
			Manifests: &[]metav1alpha1.E2ETestSpecManifestsItem{toMap(bucket())},
			// Applied before the manifests. The test deletes only the manifests; these
			// stay until the control plane goes, so the leader outlives the Bucket.
			ExtraResources: &[]metav1alpha1.E2ETestSpecExtraResourcesItem{
				toMap(providerConfig()),
				leader(),
			},
			SkipDelete:            ptr.To(false),
			SetupTimeoutSeconds:   ptr.To(600),
			TimeoutSeconds:        ptr.To(1800),
			CleanupTimeoutSeconds: ptr.To(600),
		},
	}
	out, err := yaml.Marshal(map[string]any{"items": []any{test}})
	if err != nil {
		fmt.Fprintf(os.Stderr, "encoding YAML: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(string(out))
}

// activationPolicy disables the default ManagedResourceActivationPolicy, to
// enable only the required CRDs via the configuration's own.
func activationPolicy() map[string]any {
	return map[string]any{
		"apiVersion": "apiextensions.crossplane.io/v1alpha1",
		"kind":       "ManagedResourceActivationPolicy",
		"metadata":   map[string]any{"name": "default"},
		"spec":       map[string]any{"activate": []any{""}},
	}
}

// resilientControlPlaneCRD is the stand-in for the type, with the one field the
// composition reads. It has no status subresource on purpose: with one, applying
// the leader would drop its status.
func resilientControlPlaneCRD() map[string]any {
	return map[string]any{
		"apiVersion": "apiextensions.k8s.io/v1",
		"kind":       "CustomResourceDefinition",
		"metadata":   map[string]any{"name": "resilientcontrolplanes.resilient.platform.upbound.io"},
		"spec": map[string]any{
			"group": "resilient.platform.upbound.io",
			"scope": "Namespaced",
			"names": map[string]any{
				"kind":     "ResilientControlPlane",
				"listKind": "ResilientControlPlaneList",
				"plural":   "resilientcontrolplanes",
				"singular": "resilientcontrolplane",
			},
			"versions": []any{map[string]any{
				"name":    "v1alpha1",
				"served":  true,
				"storage": true,
				"schema": map[string]any{"openAPIV3Schema": map[string]any{
					"type": "object",
					"properties": map[string]any{"status": map[string]any{
						"type": "object",
						"properties": map[string]any{"role": map[string]any{
							"type": "string",
							"enum": []any{"leader", "standby"},
						}},
					}},
				}},
			}},
		},
	}
}

// leader makes this control plane the leader for the Buckets of the namespace.
func leader() map[string]any {
	return map[string]any{
		"apiVersion": "resilient.platform.upbound.io/v1alpha1",
		"kind":       "ResilientControlPlane",
		"metadata":   map[string]any{"name": "e2e-leader", "namespace": namespace},
		"status":     map[string]any{"role": "leader"},
	}
}

// bucket asks for every management policy: without Delete among them the S3
// bucket would stay after the test.
func bucket() platforms3v1alpha1.Bucket {
	return platforms3v1alpha1.Bucket{
		APIVersion: ptr.To(platforms3v1alpha1.BucketAPIVersions3AwsPlatformUpboundIoV1Alpha1),
		Kind:       ptr.To(platforms3v1alpha1.BucketKindBucket),
		Metadata: &metav1.ObjectMeta{
			Name:      ptr.To("configuration-aws-s3"),
			Namespace: ptr.To(namespace),
		},
		Spec: &platforms3v1alpha1.BucketSpec{
			Parameters: &platforms3v1alpha1.BucketSpecParameters{
				BucketName:         ptr.To("upbound-configuration-aws-s3-e2e"),
				Region:             ptr.To("us-west-2"),
				ProviderConfigName: ptr.To("default"),
				ManagementPolicies: &[]string{"*"},
			},
		},
	}
}

func providerConfig() awsv1beta1.ProviderConfig {
	return awsv1beta1.ProviderConfig{
		APIVersion: ptr.To(awsv1beta1.ProviderConfigAPIVersionawsMUpboundIoV1Beta1),
		Kind:       ptr.To(awsv1beta1.ProviderConfigKindProviderConfig),
		Metadata: &metav1.ObjectMeta{
			Name:      ptr.To("default"),
			Namespace: ptr.To(namespace),
		},
		Spec: &awsv1beta1.ProviderConfigSpec{
			Credentials: &awsv1beta1.ProviderConfigSpecCredentials{
				Source: ptr.To(awsv1beta1.ProviderConfigSpecCredentialsSourceUpbound),
				Upbound: &awsv1beta1.ProviderConfigSpecCredentialsUpbound{
					WebIdentity: &awsv1beta1.ProviderConfigSpecCredentialsUpboundWebIdentity{
						RoleARN: ptr.To("arn:aws:iam::609897127049:role/solutions-e2e-provider-aws"),
					},
				},
			},
		},
	}
}

func toMap(model any) map[string]any {
	var out map[string]any
	bs, err := json.Marshal(model)
	if err == nil {
		err = json.Unmarshal(bs, &out)
	}
	if err != nil {
		panic(fmt.Sprintf("converting %T: %v", model, err))
	}
	return out
}
