package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/syntasso/kratix/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

const (
	ackContainerName = "from-api-to-ack"

	// Every ACK API group looks like <service>.services.k8s.aws.
	ackGroupSuffix = "k8s.aws"

	// An ACK controller is a Kubernetes operator, and the request-to-resource
	// translation is identical, so we reuse the operator stage image rather than
	// publishing a copy of it.
	ackContainerImage = operatorContainerImage
)

var (
	ackDestinationSelectors = []v1alpha1.PromiseScheduling{{MatchLabels: map[string]string{"ack": "enabled"}}}

	ackPromiseCmd = &cobra.Command{
		Use:   "ack-promise PROMISE-NAME --group PROMISE-API-GROUP --kind PROMISE-API-KIND --crd-source ACK-CRD-SOURCE",
		Short: "Preview: Initialize a new Promise from an AWS Controllers for Kubernetes (ACK) CRD",
		Long: "Preview: Initialize a new Promise from an AWS Controllers for Kubernetes (ACK) CRD. " +
			"This command is in preview, not supported under SLAs, and may change or break without notice.",
		Example: `  # initialize a new promise from the ACK S3 Bucket CRD
  kratix init ack-promise s3buckets --crd-source bucket-crd.yaml --group syntasso.io --kind S3Bucket

  # initialize a new promise from a CRD published on GitHub
  kratix init ack-promise s3buckets --group syntasso.io --kind S3Bucket \
    --crd-source https://raw.githubusercontent.com/aws-controllers-k8s/s3-controller/v1.0.0/helm/crds/s3.services.k8s.aws_buckets.yaml
`,
		Args: cobra.ExactArgs(1),
		RunE: InitAckPromise,
	}

	ackCrdSource           string
	ackControllerManifests string
	ackSkipDependencies    bool
)

func init() {
	initCmd.AddCommand(ackPromiseCmd)
	ackPromiseCmd.Flags().StringVarP(&ackCrdSource, "crd-source", "c", "", "Path or http(s) URL of the ACK CRD file, for example the Bucket CRD from the ACK S3 controller")
	ackPromiseCmd.Flags().StringVarP(&ackControllerManifests, "controller-manifests", "m", "", "Path to a file or directory of ACK controller install manifests, added to the Promise as dependencies")
	ackPromiseCmd.Flags().BoolVarP(&ackSkipDependencies, "skip-dependencies", "s", false, "Skip generating dependencies. For when the ACK controller and CRD are already deployed to the destination")
	ackPromiseCmd.MarkFlagRequired("crd-source")
}

func InitAckPromise(cmd *cobra.Command, args []string) error {
	printPreviewWarning()
	promiseName := args[0]
	if plural == "" {
		plural = fmt.Sprintf("%ss", strings.ToLower(kind))
	}

	crdPath, cleanup, err := fetchCrdSource(ackCrdSource)
	if err != nil {
		return err
	}
	defer cleanup()

	ackCrds, err := extractDepFromFile(crdPath)
	if err != nil {
		return fmt.Errorf("failed to read CRD from --crd-source %s: %w", ackCrdSource, err)
	}
	ackCrd, err := findOnlyCRD(ackCrdSource, ackCrds)
	if err != nil {
		return err
	}

	storedVersionIdx := findStoredVersionIdx(ackCrd)
	ackVersion := ackCrd.Spec.Versions[storedVersionIdx].Name
	envs := []corev1.EnvVar{
		{Name: "OPERATOR_GROUP", Value: ackCrd.Spec.Group},
		{Name: "OPERATOR_VERSION", Value: ackVersion},
		{Name: "OPERATOR_KIND", Value: ackCrd.Spec.Names.Kind},
	}

	var dependencies []v1alpha1.Dependency
	if !ackSkipDependencies {
		dependencies, err = ackDependencies(ackCrds, ackControllerManifests)
		if err != nil {
			return err
		}
	}

	promiseCrd := ackCrd.DeepCopy()
	names := apiextensionsv1.CustomResourceDefinitionNames{
		Plural:   plural,
		Singular: strings.ToLower(kind),
		Kind:     kind,
	}
	updateOperatorCrd(promiseCrd, storedVersionIdx, group, names, version)

	pipelines := generateResourceConfigurePipelines(ackContainerName, ackContainerImage, envs)
	exampleResource := generateExampleResource(promiseCrd)
	exampleResource.Object["spec"] = ackExampleSpec(promiseCrd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"])

	flags := fmt.Sprintf("--crd-source %s", ackCrdSource)
	if ackControllerManifests != "" {
		flags = fmt.Sprintf("%s --controller-manifests %s", flags, ackControllerManifests)
	}
	if ackSkipDependencies {
		flags = fmt.Sprintf("%s --skip-dependencies", flags)
	}
	filesToWrite, err := getFilesToWrite("ack-promise", promiseName, split, workflowDirectory, flags, ackDestinationSelectors, dependencies, promiseCrd, pipelines, exampleResource, nil)
	if err != nil {
		return err
	}

	if err := writePromiseFiles(outputDir, filesToWrite); err != nil {
		return err
	}

	fmt.Println("ACK Promise generated successfully.")
	return nil
}

// crdFetchTimeout bounds the whole download so a stalled server cannot hang the CLI.
// It is a variable so tests can shorten it.
var crdFetchTimeout = 30 * time.Second

// maxCrdBytes stops an unexpectedly large response filling the disk. Real ACK CRDs are well under 1MiB.
const maxCrdBytes = 10 << 20

// fetchCrdSource returns a local file path for the CRD source. A file path is
// returned unchanged; an http(s) URL is downloaded to a temporary file. The
// returned function removes any temporary file and is always safe to call.
func fetchCrdSource(source string) (string, func(), error) {
	noCleanup := func() {}
	if !strings.HasPrefix(source, "http://") && !strings.HasPrefix(source, "https://") {
		// Check the file exists here so a typo gets one clear message, rather
		// than the layered "failed to open dependency file" error from later on.
		if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
			return "", noCleanup, fmt.Errorf("--crd-source %q is not a file or an http(s) URL; check the path exists (relative paths are resolved from the current directory)", source)
		}
		return source, noCleanup, nil
	}

	client := &http.Client{Timeout: crdFetchTimeout}
	response, err := client.Get(source)
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return "", noCleanup, fmt.Errorf("failed to fetch %s: timed out after %s", source, crdFetchTimeout)
		}
		return "", noCleanup, fmt.Errorf("failed to fetch %s: %w", source, err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return "", noCleanup, fmt.Errorf("failed to fetch %s: server responded %s", source, response.Status)
	}

	file, err := os.CreateTemp("", "kratix-ack-crd-*.yaml")
	if err != nil {
		return "", noCleanup, fmt.Errorf("failed to create a temporary file for %s: %w", source, err)
	}
	cleanup := func() { os.Remove(file.Name()) }

	// Read one byte past the limit so an oversized response is an error, not a silent truncation.
	written, err := io.Copy(file, io.LimitReader(response.Body, maxCrdBytes+1))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		cleanup()
		return "", noCleanup, fmt.Errorf("failed to download %s: %w", source, err)
	}
	if written > maxCrdBytes {
		cleanup()
		return "", noCleanup, fmt.Errorf("failed to fetch %s: response is larger than %d bytes", source, maxCrdBytes)
	}
	return file.Name(), cleanup, nil
}

// ackExampleSpec builds the spec for the example resource: every required field
// gets a value of the right type, so the example is a valid request as generated.
// Optional fields are left out to keep it short.
func ackExampleSpec(spec apiextensionsv1.JSONSchemaProps) map[string]any {
	example, _ := exampleValue("spec", spec).(map[string]any)
	if example == nil {
		return map[string]any{}
	}
	return example
}

// exampleValue returns a valid value for the schema, preferring what the CRD
// says (default, then first enum value) over a placeholder for the type.
func exampleValue(name string, schema apiextensionsv1.JSONSchemaProps) any {
	if schema.Default != nil {
		if value, ok := decodeJSON(schema.Default); ok {
			return value
		}
	}
	if len(schema.Enum) > 0 {
		if value, ok := decodeJSON(&schema.Enum[0]); ok {
			return value
		}
	}

	switch schema.Type {
	case "string":
		return "example-" + name
	case "integer":
		return int64(atLeastMinimum(1, schema))
	case "number":
		return atLeastMinimum(1, schema)
	case "boolean":
		return false
	case "array":
		items := []any{}
		if schema.MinItems != nil && *schema.MinItems > 0 && schema.Items != nil && schema.Items.Schema != nil {
			items = append(items, exampleValue(name, *schema.Items.Schema))
		}
		return items
	case "object":
		object := map[string]any{}
		for _, field := range schema.Required {
			if property, ok := schema.Properties[field]; ok {
				object[field] = exampleValue(field, property)
			}
		}
		return object
	}

	if schema.XIntOrString {
		return "example-" + name
	}
	return nil
}

func atLeastMinimum(value float64, schema apiextensionsv1.JSONSchemaProps) float64 {
	if schema.Minimum != nil && value < *schema.Minimum {
		return *schema.Minimum
	}
	return value
}

func decodeJSON(raw *apiextensionsv1.JSON) (any, bool) {
	var value any
	if err := json.Unmarshal(raw.Raw, &value); err != nil {
		return nil, false
	}
	return value, true
}

// findOnlyCRD returns the single CustomResourceDefinition in the file. A Promise
// exposes one API, so a file with zero or several CRDs is ambiguous.
func findOnlyCRD(path string, objects []v1alpha1.Dependency) (*apiextensionsv1.CustomResourceDefinition, error) {
	var found []unstructured.Unstructured
	for _, obj := range objects {
		if obj.GetKind() == "CustomResourceDefinition" {
			found = append(found, obj.Unstructured)
		}
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("expected exactly one CustomResourceDefinition in %s, found %d; use --controller-manifests for any other ACK resources", path, len(found))
	}

	crd := &apiextensionsv1.CustomResourceDefinition{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(found[0].Object, crd); err != nil {
		return nil, fmt.Errorf("failed to parse CRD in %s: %w", path, err)
	}
	if len(crd.Spec.Versions) == 0 {
		return nil, fmt.Errorf("no versions found in CRD in %s", path)
	}

	// updateOperatorCrd edits the stored version's schema in place, so reject
	// a CRD it cannot edit with a clear message rather than a crash.
	stored := crd.Spec.Versions[findStoredVersionIdx(crd)]
	if stored.Schema == nil || stored.Schema.OpenAPIV3Schema == nil {
		return nil, fmt.Errorf("version %s of CRD %s in %s has no schema", stored.Name, crd.Name, path)
	}
	if stored.Schema.OpenAPIV3Schema.Properties == nil {
		return nil, fmt.Errorf("version %s of CRD %s in %s has no schema properties", stored.Name, crd.Name, path)
	}
	if !strings.HasSuffix(crd.Spec.Group, ackGroupSuffix) {
		return nil, fmt.Errorf("CRD %s is not an ACK CRD: expected an API group ending in %s, got %s", crd.Name, ackGroupSuffix, crd.Spec.Group)
	}
	return crd, nil
}

// ackDependencies lists what the destination needs installed: the controller
// manifests (if given) followed by the ACK CRD. The CRD is left out when the
// controller manifests already contain it, so it is not applied twice.
func ackDependencies(ackCrds []v1alpha1.Dependency, controllerManifests string) ([]v1alpha1.Dependency, error) {
	var dependencies []v1alpha1.Dependency
	if controllerManifests != "" {
		var err error
		dependencies, err = buildDependencies(controllerManifests)
		if err != nil {
			return nil, err
		}
	}

	for _, crd := range ackCrds {
		if !containsDependency(dependencies, crd) {
			dependencies = append(dependencies, crd)
		}
	}
	return dependencies, nil
}

func containsDependency(dependencies []v1alpha1.Dependency, wanted v1alpha1.Dependency) bool {
	for _, dep := range dependencies {
		if dep.GetKind() == wanted.GetKind() && dep.GetName() == wanted.GetName() {
			return true
		}
	}
	return false
}
