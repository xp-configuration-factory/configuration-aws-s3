"""Generate the aws-s3 Bucket CompositionTests and print them as YAML.

Every case pins the composed Bucket whole, the XR's status and that the XR composes nothing else.

The second step of the composition, function-management-policies, looks up the
ResilientControlPlanes in the XR's namespace. Where one has the role leader, the Bucket keeps the
managementPolicies the XR asks for; everywhere else they are reduced to ["Observe"]. A case
supplies these objects in extraResources.
"""

import yaml
from models.io.k8s.apimachinery.pkg.apis.meta import v1 as k8s
from models.io.upbound.dev.meta.compositiontest import v1alpha1 as ct

XR_API = "s3.aws.platform.upbound.io/v1alpha1"
S3_API = "s3.aws.m.upbound.io/v1beta1"
BUCKET_NAME = "resilient-ctp-demo-shared-bucket"
MINIMAL = {"region": "us-east-1", "bucketName": BUCKET_NAME}
# No value is a default, and Delete is missing: a leader that keeps the bucket when the XR goes.
CUSTOM = {
    "region": "eu-central-1",
    "bucketName": "orders-archive",
    "providerConfigName": "storage-account",
    "managementPolicies": ["Create", "Update", "Observe"],
}


def exact(value):
    """`value`, with the complete set of keys pinned on every map in it. assertResources matches
    maps as subsets, so a surplus key would pass otherwise."""
    if isinstance(value, dict):
        return {"(sort(keys(@)))": sorted(value), **{k: exact(v) for k, v in value.items()}}
    return value


def control_plane(namespace, role=None):
    """A ResilientControlPlane as it is on the control plane, with its role if it has one."""
    return {
        "apiVersion": "resilient.platform.upbound.io/v1alpha1",
        "kind": "ResilientControlPlane",
        "metadata": {"name": "resilience", "namespace": namespace},
        **({"status": {"role": role}} if role else {}),
    }


def bucket(namespace, parameters, policies):
    """The composed Bucket, whole. A surplus annotation or label fails too, except for the labels
    that Crossplane sets."""
    annotations = {
        "crossplane.io/composition-resource-name": "bucket",
        "crossplane.io/external-name": parameters["bucketName"],
    }
    return {
        "apiVersion": S3_API,
        "kind": "Bucket",
        "metadata": {
            "name": "bucket",
            "namespace": namespace,
            "annotations": annotations,
            "(sort(keys(annotations)))": sorted(annotations),
            "(keys(labels)[?!starts_with(@, 'crossplane.io/')])": [],
        },
        "spec": exact({
            "managementPolicies": policies,
            "forProvider": {
                "region": parameters["region"],
                "tags": {"resilient.crossplane.io/managed": "true"},
            },
            "providerConfigRef": {
                "kind": "ProviderConfig",
                "name": parameters.get("providerConfigName", "default"),
            },
        }),
    }


def composite(name, namespace, parameters, status):
    """The XR: its status, and the Bucket as the only composed resource. A list matches only as a
    whole, so a surplus resource fails."""
    return {
        "apiVersion": XR_API,
        "kind": "Bucket",
        "metadata": {"name": name, "namespace": namespace},
        "spec": {"crossplane": {"resourceRefs": [
            {"apiVersion": S3_API, "kind": "Bucket", "name": "bucket"},
        ]}},
        "status": {
            "bucketName": parameters["bucketName"],
            "(keys(@)[?@ != 'conditions'])": ["bucketName"],
            **status,
        },
    }


def case(name, parameters, policies, *, xr_name="shared", namespace="default",
         control_planes=(), observed=(), status=None):
    """The XR with these parameters composes the Bucket with these managementPolicies."""
    return ct.CompositionTest(
        metadata=k8s.ObjectMeta(name=name),
        spec=ct.Spec(
            compositionPath="apis/bucket/composition.yaml",
            xrdPath="apis/bucket/definition.yaml",
            timeoutSeconds=60,
            validate=True,
            xr={
                "apiVersion": XR_API,
                "kind": "Bucket",
                "metadata": {"name": xr_name, "namespace": namespace},
                "spec": {"parameters": parameters},
            },
            extraResources=list(control_planes) or None,
            observedResources=list(observed) or None,
            assertResources=[
                bucket(namespace, parameters, policies),
                composite(xr_name, namespace, parameters, status or {}),
            ],
        ),
    )


tests = [
    # No ResilientControlPlane at all: nobody is known to be the leader, so the Bucket is only
    # observed.
    case("bucket-composed-failsafe", MINIMAL, ["Observe"]),

    # On a leader, with the XRD's defaults and with every parameter set.
    case("leader-defaults", MINIMAL, ["*"], control_planes=[control_plane("default", "leader")]),
    case("leader-every-parameter", CUSTOM, ["Create", "Update", "Observe"],
         xr_name="archive", namespace="team-orders",
         control_planes=[control_plane("team-orders", "leader")]),
    # An empty list is a value of its own, not a missing one.
    case("leader-empty-policies", {**MINIMAL, "managementPolicies": []}, [],
         control_planes=[control_plane("default", "leader")]),

    # The bucket was observed under another name: the external name and the status follow the
    # XR's spec. The XR is Ready only because the observed Bucket is.
    case("leader-bucket-observed", MINIMAL, ["*"],
         control_planes=[control_plane("default", "leader")],
         observed=[{
             "apiVersion": S3_API,
             "kind": "Bucket",
             "metadata": {
                 "name": "bucket",
                 "namespace": "default",
                 "annotations": {
                     "crossplane.io/composition-resource-name": "bucket",
                     "crossplane.io/external-name": "previous-bucket",
                 },
             },
             "spec": {"forProvider": {"region": "us-east-1"}},
             "status": {
                 "atProvider": {"id": "previous-bucket"},
                 "conditions": [{
                     "type": "Ready",
                     "status": "True",
                     "reason": "Available",
                     "lastTransitionTime": "2026-01-01T00:00:00Z",
                 }],
             },
         }],
         status={"(conditions[?type == 'Ready'] | [0].status)": "True"}),

    # Not the leader: only observed, whatever the XR asks for.
    case("standby", CUSTOM, ["Observe"], control_planes=[control_plane("default", "standby")]),
    case("control-plane-without-role", CUSTOM, ["Observe"],
         control_planes=[control_plane("default")]),
    case("leader-in-another-namespace", CUSTOM, ["Observe"],
         control_planes=[control_plane("team-orders", "leader")]),
]

print(yaml.dump({"items": [t.model_dump(by_alias=True, exclude_none=True) for t in tests]}))
