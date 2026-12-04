# Kratix CLI

The best tool you'll ever find to build your Promises!

## Installation

### Homebrew

```bash
brew install syntasso/tap/kratix
```

### Krew

The CLI is also distributed as a [krew](https://krew.sigs.k8s.io/) plugin, which
makes it available as `kubectl kratix`:

```bash
kubectl krew index add syntasso https://github.com/syntasso/krew-index
kubectl krew install syntasso/kratix
```

### Go

```bash
go install github.com/syntasso/kratix-cli/cmd/kratix@latest
```

## Build
To build a dev version of the CLI, run:

```bash
make build
```

The binary will be available at `./bin/kratix`.

## Usage

### Initializing promise

To bootstrap the Promise, you can use `kratix init promise` command:
```
kratix init promise PROMISE-NAME --group API-GROUP --kind API-KIND [--version] [--plural] [--split]
```

### Initializing a promise from an ACK CRD (Preview)

To bootstrap a Promise for an AWS resource managed by [AWS Controllers for
Kubernetes (ACK)](https://aws-controllers-k8s.github.io/community/), use
`kratix init ack-promise` with the ACK CRD for that resource (for example the
`Bucket` CRD from the ACK S3 controller):

```
kratix init ack-promise PROMISE-NAME --group API-GROUP --kind API-KIND --crd-source ACK-CRD-SOURCE [--controller-manifests PATH] [--skip-dependencies] [--version] [--plural] [--split]
```

`--crd-source` is a file path or an `http(s)` URL, such as a raw GitHub link to
the CRD in the ACK controller's `helm/crds` directory. A URL is downloaded with a
30 second timeout.

The Promise API is the CRD's schema under your group and kind, and each request
is turned into the matching ACK resource. By default the ACK CRD (and the
controller manifests, if given) are added as Promise dependencies; use
`--skip-dependencies` when ACK is already installed on the destination. The
Promise is scheduled to destinations labelled `ack=enabled`.

The destination still needs the ACK controller running with AWS credentials
(usually an IAM role); the generated README covers this. A worked example is in
`examples/ack`.

### Updating API properties

To update the Promise API, you can use the `kratix update api` command:

```
kratix update api --property PROPERTY-NAME:string -p PROPERTY-NAME:number [-p PROPERTY-NAME-] [--kind]
```

### Updating Workflows

To add workflow containers, you can use the `kratix add container` command:

```
kratix add container WORKFLOW/ACTION/PIPELINENAME --image CONTAINER-IMAGE [--name] [--language]
```

### Building Containers

If you added containers with `kratix add container` command, you can build and push these containers by running:
```
kratix build container LIFECYCLE/ACTION/PIPELINE-NAME [flags]
```

This command supports `docker` and `podman` as the build engine, and you can provide an optional flag `--push` to
push the container after building it.

### Updating Dependencies

To add Promise dependencies, you can run the `kratix update dependencies dependencies` command:
```
kratix update dependencies DEPENDENCIES-DIRECTORY/
```

### Updating Destination selectors

To update Destination selectors of the Promise, you can use the `kratix update destination-selector` command:
```
kratix update destination-selector env=dev
```

### Building Promise

If you initialized the Promise by providing `--split` flag in `kratix init promise` command, run
the `kratix build promise` command to combine the Promise api, workflow, and dependencies:
```
kratix build promise PROMISE-NAME
```

To see helpful messages about using the cli, you can run:
```
kratix help
kratix help init
kratix help update api
kratix add container --help
```

## Testing

To run the tests, run:

```bash
make test
```

# Releasing

To release merge the auto-created Release PR
([example](https://github.com/syntasso/kratix-cli/pull/48)). This PR is auto
created by the [Release Please](https://github.com/googleapis/release-please)
Github Action we have in our `.github/workflows/release.yml` file. When this PR
is merged the following happens:

- A tag and Github release is created. The release notes is equal to the
   contents of the PRs description (**NOT the contents of the file committed**).
- Goreleaser gets triggered in Github actions, creating and uploading the binaries to the
   existing release.
- Goreleaser then runs its publish phase (`make publish`), which commits an
   updated `kratix` formula to
   [syntasso/homebrew-tap](https://github.com/syntasso/homebrew-tap) and an
   updated plugin manifest to
   [syntasso/krew-index](https://github.com/syntasso/krew-index). Both are
   pushed over SSH, which requires the `HOMEBREW_TAP_DEPLOY_KEY` and
   `KREW_INDEX_DEPLOY_KEY` repository secrets. Each holds the private half of a
   write-enabled deploy key on the respective repo, and must not be
   passphrase-protected. Deploy keys are used rather than a PAT so the
   credential belongs to the target repo rather than to a person (the default
   `GITHUB_TOKEN` is scoped to this repo only).

## Sub-command images

The stages used within the `init_crossplane_promise`, `init_helm_promise`, `init_tf_module_promise` and `init-operator-promise` sub-commands and build and released by their own release PR. When a new release is
cut, update the templated version of these image to ensure they are used by the cli.

The `init_ack_promise` sub-command has no stage of its own: it reuses the
`from-api-to-operator` image, so it is released with `operator-promise`.
