# configuration-aws-s3

A Crossplane v2 configuration that offers one namespaced API, `Bucket`
(`s3.aws.platform.upbound.io/v1alpha1`): **one S3 bucket, shared by a set of
control planes**. The leader of the set manages the bucket, every other control
plane only observes it. The leader is determined by
[`configuration-resilient-ctp`](https://github.com/upbound/configuration-resilient-ctp).

This isn't a bucket API for a single control plane: without a leader, no bucket
is created.

## Prerequisites

On every control plane that has a `Bucket`:

- **Crossplane v2.0.3 or later.**
- **The type `ResilientControlPlane`** (`resilient.platform.upbound.io/v1alpha1`).
  `configuration-resilient-ctp` installs it. This package doesn't depend on that
  configuration, so install it yourself.
- **A `ResilientControlPlane` in the namespace of the `Bucket`.** On the leader
  its `status.role` is `leader`; `configuration-resilient-ctp` writes the role.
- **An AWS `ProviderConfig`** (`aws.m.upbound.io/v1beta1`) in the namespace of
  the `Bucket`, named `default` or as set in `spec.parameters.providerConfigName`.
  If it reads its credentials from a Secret, the Secret has to be in the same
  namespace. A `ClusterProviderConfig` can't be used.

## Installation

The package has no release yet: `xpkg.upbound.io/upbound/configuration-aws-s3`
has only development builds (`v0.0.0-*`). `up project build` builds it from
source.

## Usage

Apply the same `Bucket` on every control plane of the set:

```yaml
apiVersion: s3.aws.platform.upbound.io/v1alpha1
kind: Bucket
metadata:
  name: shared
  namespace: default
spec:
  parameters:
    region: us-east-1
    # Globally unique. Use the same value on every control plane of the set, so
    # that they all refer to one bucket.
    bucketName: my-globally-unique-bucket
    # What the leader may do with the bucket. Defaults to ["*"], everything.
    # Delete is left out here: see below.
    managementPolicies:
      - Create
      - Update
      - Observe
```

**Deleting a `Bucket` can delete the S3 bucket.** With the default `["*"]`, or
with `Delete` in the list, deleting the `Bucket` on the leader deletes the S3
bucket that the whole set shares. AWS refuses while the bucket holds objects,
and the deletion then doesn't finish. The example leaves `Delete` out, so the S3
bucket stays when the `Bucket` is deleted.

[`examples/bucket.yaml`](examples/bucket.yaml) uses the default instead.

## How it works

The composition is a pipeline of three functions:

1. The embedded Go function in [`functions/bucket/`](functions/bucket/) composes
   one `Bucket` of the AWS provider (`s3.aws.m.upbound.io/v1beta1`). Its external
   name is `bucketName`, so every control plane refers to the same S3 bucket, and
   its `managementPolicies` are the ones the `Bucket` asks for.
2. `function-management-policies`
   (`xpkg.upbound.io/upbound/function-management-policies`) reads `status.role` of
   the `ResilientControlPlane` in the namespace of the `Bucket`. Unless the role is
   `leader`, it replaces the `managementPolicies` with `["Observe"]`.
3. `function-auto-ready` makes the `Bucket` Ready once the composed one is.

What that means for a control plane:

| Control plane | What happens |
|---|---|
| Leader: `status.role` is `leader` | It manages the S3 bucket with exactly the `managementPolicies` of the `Bucket`. |
| Standby: any other role, or none yet | It only observes the S3 bucket. The `Bucket` becomes Ready only if the S3 bucket exists. |
| No `ResilientControlPlane` in the namespace | The same as on a standby. One in another namespace doesn't count. |
| The type `ResilientControlPlane` isn't installed | Nothing is composed, and the `Bucket` stays `Synced=False` with `no matches for kind "ResilientControlPlane"`. |

When the leadership moves to another control plane, the new leader manages the
same S3 bucket with the same policies, and the old one observes it.

`status.bucketName` repeats the name from the spec. It doesn't say that the S3
bucket exists.

## Testing

Build the project, then run the composition tests in
[`tests/test-bucket/`](tests/test-bucket/). They need Docker, but no control plane
and no AWS account:

```bash
up project build
up test run tests/*
```

The end-to-end test in [`tests/e2etest-bucket/`](tests/e2etest-bucket/) **creates
a real S3 bucket** and deletes it again:

```bash
up test run tests/* --e2e
```

It brings its own stand-in for the leader, a minimal `ResilientControlPlane` type
and one object with `status.role: leader`, so it doesn't need
`configuration-resilient-ctp` and doesn't test a failover. Its `ProviderConfig`
assumes an AWS role by Upbound web identity, and its bucket name is fixed: change
the role and the name in `main.go` to run it in your own AWS account.
