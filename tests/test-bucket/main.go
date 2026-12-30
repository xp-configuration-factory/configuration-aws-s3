// Package main generates the composition tests for Bucket. Every case pins the composed Bucket whole, the XR's status and
// that the XR composes nothing else.
//
// The second step of the composition, function-management-policies, looks up the ResilientControlPlanes in the XR's
// namespace. Where one has the role leader, the Bucket keeps the managementPolicies the XR asks for; everywhere else they
// are reduced to ["Observe"]. A case supplies these objects as controlPlanes.
package main

import (
	"fmt"
	"os"

	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	metav1alpha1 "dev.upbound.io/models/io/upbound/dev/meta/v1alpha1"
	platforms3v1alpha1 "dev.upbound.io/models/io/upbound/platform/aws/s3/v1alpha1"
)

func main() {
	tests := []metav1alpha1.CompositionTest{
		failsafe(),
		leaderDefaults(),
		leaderEveryParameter(),
		leaderEmptyPolicies(),
		leaderBucketObserved(),
		standby(),
		controlPlaneWithoutRole(),
		leaderInAnotherNamespace(),
	}
	out, err := yaml.Marshal(map[string]any{"items": tests})
	if err != nil {
		fmt.Fprintf(os.Stderr, "encoding YAML: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(string(out))
}

// minimal has only the required parameters.
func minimal() platforms3v1alpha1.BucketSpecParameters {
	return platforms3v1alpha1.BucketSpecParameters{
		Region:     ptr.To("us-east-1"),
		BucketName: ptr.To("resilient-ctp-demo-shared-bucket"),
	}
}

// custom sets every parameter, none to its default. Delete is missing: a leader that keeps the bucket when the XR goes.
func custom() platforms3v1alpha1.BucketSpecParameters {
	return platforms3v1alpha1.BucketSpecParameters{
		Region:             ptr.To("eu-central-1"),
		BucketName:         ptr.To("orders-archive"),
		ProviderConfigName: ptr.To("storage-account"),
		ManagementPolicies: &[]string{"Create", "Update", "Observe"},
	}
}

// failsafe: without any ResilientControlPlane nobody is known to be the leader, so the Bucket is only observed.
func failsafe() metav1alpha1.CompositionTest {
	return testCase{
		name:         "bucket-composed-failsafe",
		parameters:   minimal(),
		wantPolicies: []string{"Observe"},
	}.build()
}

// leaderDefaults: the XRD's defaults apply.
func leaderDefaults() metav1alpha1.CompositionTest {
	return testCase{
		name:          "leader-defaults",
		parameters:    minimal(),
		controlPlanes: []object{controlPlane("default", "leader")},
		wantPolicies:  []string{"*"},
	}.build()
}

func leaderEveryParameter() metav1alpha1.CompositionTest {
	return testCase{
		name:          "leader-every-parameter",
		xrName:        "archive",
		namespace:     "team-orders",
		parameters:    custom(),
		controlPlanes: []object{controlPlane("team-orders", "leader")},
		wantPolicies:  []string{"Create", "Update", "Observe"},
	}.build()
}

// leaderEmptyPolicies: an empty list is a value of its own, not a missing one.
func leaderEmptyPolicies() metav1alpha1.CompositionTest {
	parameters := minimal()
	parameters.ManagementPolicies = &[]string{}
	return testCase{
		name:          "leader-empty-policies",
		parameters:    parameters,
		controlPlanes: []object{controlPlane("default", "leader")},
		wantPolicies:  []string{},
	}.build()
}

// leaderBucketObserved: the bucket was observed under another name. The external name and the status follow the XR's spec.
// The XR is Ready only because the observed Bucket is. The Bucket keeps the name it has, "bucket", which every Bucket had in
// earlier versions of this package.
func leaderBucketObserved() metav1alpha1.CompositionTest {
	return testCase{
		name:          "leader-bucket-observed",
		parameters:    minimal(),
		controlPlanes: []object{controlPlane("default", "leader")},
		observed: []object{{
			"apiVersion": bucketAPIVersion,
			"kind":       bucketKind,
			"metadata": object{
				"name":      "bucket",
				"namespace": "default",
				"annotations": object{
					resourceNameAnnotation: "bucket",
					externalNameAnnotation: "previous-bucket",
				},
			},
			"spec": object{"forProvider": object{"region": "us-east-1"}},
			"status": object{
				"atProvider": object{"id": "previous-bucket"},
				"conditions": []object{{
					"type":               "Ready",
					"status":             "True",
					"reason":             "Available",
					"lastTransitionTime": "2026-01-01T00:00:00Z",
				}},
			},
		}},
		wantName:     "bucket",
		wantPolicies: []string{"*"},
		wantStatus:   object{"(conditions[?type == 'Ready'] | [0].status)": "True"},
	}.build()
}

// standby: not the leader, so the Bucket is only observed, whatever the XR asks for.
func standby() metav1alpha1.CompositionTest {
	return testCase{
		name:          "standby",
		parameters:    custom(),
		controlPlanes: []object{controlPlane("default", "standby")},
		wantPolicies:  []string{"Observe"},
	}.build()
}

func controlPlaneWithoutRole() metav1alpha1.CompositionTest {
	return testCase{
		name:          "control-plane-without-role",
		parameters:    custom(),
		controlPlanes: []object{controlPlane("default", "")},
		wantPolicies:  []string{"Observe"},
	}.build()
}

func leaderInAnotherNamespace() metav1alpha1.CompositionTest {
	return testCase{
		name:          "leader-in-another-namespace",
		parameters:    custom(),
		controlPlanes: []object{controlPlane("team-orders", "leader")},
		wantPolicies:  []string{"Observe"},
	}.build()
}
