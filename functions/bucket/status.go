package main

// statusOf is the XR's status by field path. The name is the one from the spec:
// it doesn't say that the bucket exists.
func statusOf(in *input) map[string]any {
	return map[string]any{"status.bucketName": *in.bucketName}
}
