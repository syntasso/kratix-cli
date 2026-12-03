package cmd

import (
	"fmt"
	"strings"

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
		Use:   "ack-promise PROMISE-NAME --group PROMISE-API-GROUP --kind PROMISE-API-KIND --crd ACK-CRD-FILE",
		Short: "Preview: Initialize a new Promise from an AWS Controllers for Kubernetes (ACK) CRD",
		Long: "Preview: Initialize a new Promise from an AWS Controllers for Kubernetes (ACK) CRD. " +
			"This command is in preview, not supported under SLAs, and may change or break without notice.",
		Example: `  # initialize a new promise from the ACK S3 Bucket CRD
  kratix init ack-promise s3buckets --crd bucket-crd.yaml --group syntasso.io --kind S3Bucket
`,
		Args: cobra.ExactArgs(1),
		RunE: InitAckPromise,
	}

	ackCrdPath string
)

func init() {
	initCmd.AddCommand(ackPromiseCmd)
	ackPromiseCmd.Flags().StringVarP(&ackCrdPath, "crd", "c", "", "Filepath to the ACK CRD file, for example the Bucket CRD from the ACK S3 controller")
	ackPromiseCmd.MarkFlagRequired("crd")
}

func InitAckPromise(cmd *cobra.Command, args []string) error {
	printPreviewWarning()
	promiseName := args[0]
	if plural == "" {
		plural = fmt.Sprintf("%ss", strings.ToLower(kind))
	}

	ackCrds, err := extractDepFromFile(ackCrdPath)
	if err != nil {
		return err
	}
	ackCrd, err := findOnlyCRD(ackCrdPath, ackCrds)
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

	dependencies := ackCrds

	promiseCrd := ackCrd.DeepCopy()
	names := apiextensionsv1.CustomResourceDefinitionNames{
		Plural:   plural,
		Singular: strings.ToLower(kind),
		Kind:     kind,
	}
	updateOperatorCrd(promiseCrd, storedVersionIdx, group, names, version)

	pipelines := generateResourceConfigurePipelines(ackContainerName, ackContainerImage, envs)
	exampleResource := generateExampleResource(promiseCrd)
	warnFieldsWithoutDefaults(promiseCrd)

	flags := fmt.Sprintf("--crd %s", ackCrdPath)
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
		return nil, fmt.Errorf("expected exactly one CustomResourceDefinition in %s, found %d", path, len(found))
	}

	crd := &apiextensionsv1.CustomResourceDefinition{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(found[0].Object, crd); err != nil {
		return nil, fmt.Errorf("failed to parse CRD in %s: %w", path, err)
	}
	if len(crd.Spec.Versions) == 0 {
		return nil, fmt.Errorf("no versions found in CRD")
	}
	if !strings.HasSuffix(crd.Spec.Group, ackGroupSuffix) {
		return nil, fmt.Errorf("CRD %s is not an ACK CRD: expected an API group ending in %s, got %s", crd.Name, ackGroupSuffix, crd.Spec.Group)
	}
	return crd, nil
}
