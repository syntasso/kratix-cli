# Design

## Overall syntax

```
kratix [VERB] [OBJECT] [NAME] [FLAGS]
```

where `VERB`, `TYPE`, `NAME`, and `FLAGS` are:

- `VERB`: Specifies the operation that you want to perform, for example `init`, `update` or `add`. `Update` indicates update and delete existing values are possible, whereas `add` suggest this operation is append-only.
- `OBJECT`: Specifies the object to run the operation on, for example `promise`, `api`, `dependencies` and `container`.
- `NAME`: Specifies the name of the object. Some command may have name omitted, such as `kratix update api|dependencies` because each promise can only have one `api` and `dependencies` section.
- `FLAGS`: Specifies flags for the command. Preferably, all flags should have a shorter name. For example `--property FIELDNAME` can also be `--property=FIELDNAME` or `-p FIELDNAME`.

## Commands

### help

```
kratix help
```

### init

```bash
kratix init promise PROMISENAME --group myorg.com --kind database [--version v1] [--plural postgreses] [--split]
```

### update api

```
kratix update api --property FIELDNAME:FIELDTYPE [-p FIELDNAME:FIELDTYPE] [--property FIELDNAME-] [--group myorg.com] [--kind database] [--plural postgreses]
```

### add container workflow

```
kratix add container resource/configure/PIPELINENAME --image syntasso/postgres-resource:v1.0.0 [--name CONTAINERNAME]
```

### update dependencies

```
kratix update dependencies PATH-TO-LOCAL-DIR
```

### init from helm

```
kratix init helm-promise PROMISENAME --group myorg.com --kind database [--version v1] [--plural postgreses] --values-file PATHTO-VALUES-FILE --url chartURL
```

### init from operator

```
kratix init operator-promise PROMISENAME --group myorg.com --kind database [--version v1] [--plural postgreses] --operator-manifests PATH-TO-OPERATOR-RELEASE-MANIFEST --api-schema-from CRD-FULLNAME(needs to exist in operator release manifest)
```

### init from ack (Preview)

```
kratix init ack-promise PROMISENAME --group myorg.com --kind bucket --crd-source PATH-OR-URL-TO-ACK-CRD [--controller-manifests PATH] [--skip-dependencies] [--version v1] [--plural buckets] [--split]
```

Preview caveats:
- This command is preview-only and may change without notice.
- `--crd-source` is a file path or `http(s)` URL (30 second timeout, 10MiB limit) and must hold exactly one CRD, in an ACK API group (`*.k8s.aws`).
- The `configure` workflow reuses the `from-api-to-operator` stage image, as an ACK controller is an operator.
- The destination needs the ACK controller running with AWS credentials. The Promise is scheduled to destinations labelled `ack=enabled`.

### init from pulumi component (Preview)

```bash
kratix init pulumi-component-promise PROMISENAME --schema PATH_OR_URL --group myorg.com --kind database [--component TOKEN] [--schema-bearer-token-secret SECRET_NAME:KEY] [--stack-access-token-secret SECRET_NAME:KEY] [--version v1] [--plural postgreses] [--split]
```

Preview caveats:
- This command is preview-only and may change without notice.
- The generated resource `configure` workflow runs in cluster and expects Pulumi Kubernetes Operator APIs to be available.
- `PULUMI_SCHEMA_SOURCE` must be reachable by the workflow container at runtime.
- Use `--schema-bearer-token-secret SECRET_NAME:KEY` when an HTTPS schema URL needs a bearer token. This wires `PULUMI_ACCESS_TOKEN` from a Kubernetes Secret into the generated `pulumi-program-generator` container. Bearer-token schema auth is rejected for insecure `http://` URLs.
- Use `--stack-access-token-secret SECRET_NAME:KEY` when the generated `Stack` must authenticate to Pulumi Cloud. The referenced Secret must exist in the scheduled destination cluster because that is where the Stack is reconciled.

Examples:
```bash
# flat output (promise.yaml)
kratix init pulumi-component-promise mypromise --schema ./schema.json --group syntasso.io --kind Database

# split output (api.yaml + workflows)
kratix init pulumi-component-promise mypromise --schema ./schema.json --group syntasso.io --kind Database --split
```
