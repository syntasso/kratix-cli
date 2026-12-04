# ACK example

Generate a Promise for the ACK S3 `Bucket` from the CRD in this directory:

```bash
kratix init ack-promise s3buckets \
  --crd-source bucket-crd.yaml \
  --group syntasso.io --kind S3Bucket \
  --dir s3buckets
```

`--crd-source` also accepts a URL, for example the same CRD from the ACK S3
controller repository:

```bash
kratix init ack-promise s3buckets --group syntasso.io --kind S3Bucket \
  --crd-source https://raw.githubusercontent.com/aws-controllers-k8s/s3-controller/v1.0.0/helm/crds/s3.services.k8s.aws_buckets.yaml
```

The CLI warns that `spec.name` is required but has no default. Add one to the
Promise API before installing it (a CRD requires defaults on required top-level
fields), then apply `promise.yaml` and `example-resource.yaml`. The destination
must be labelled `ack=enabled` and run the ACK S3 controller with AWS credentials.
