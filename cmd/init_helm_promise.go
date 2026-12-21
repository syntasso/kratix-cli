package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/syntasso/kratix-cli/internal"
	"github.com/syntasso/kratix/api/v1alpha1"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/downloader"
	"helm.sh/helm/v4/pkg/getter"
	"helm.sh/helm/v4/pkg/registry"
	repo "helm.sh/helm/v4/pkg/repo/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

var intHelmPromiseCmd = &cobra.Command{
	Use:   "helm-promise PROMISE-NAME --chart-url HELM-CHART-URL --group PROMISE-API-GROUP --kind PROMISE-API-KIND [--chart-version]",
	Short: "Preview: Initialize a new Promise from a Helm chart",
	Long: "Preview: Initialize a new Promise from a Helm Chart. " +
		"This command is in preview, not supported under SLAs, and may change or break without notice.",
	Example: `  # initialize a new promise from an OCI Helm Chart
  kratix init helm-promise jenkins --chart-url oci://ghcr.io/jenkinsci/helm-charts/jenkins [--chart-version] --group syntasso.io --kind cicd

  # initialize a new promise from a Helm Chart repository
  kratix init helm-promise postgresql --chart-url https://fluxcd-community.github.io/helm-charts --chart-name flux2 [--chart-version] --group syntasso.io --kind database

  # initialize a new promise from a Helm Chart tar URL
  kratix init helm-promise postgresql --chart-url https://github.com/stefanprodan/podinfo/raw/gh-pages/podinfo-0.2.1.tgz --group syntasso.io --kind database

  # initialize a new promise from a Helm Chart directory or archive on local disk
  kratix init helm-promise postgresql --chart-url ./charts/postgresql --group syntasso.io --kind database
`,
	RunE: InitHelmPromise,
	Args: cobra.ExactArgs(1),
}

var chartURL, chartName, chartVersion string

func init() {
	initCmd.AddCommand(intHelmPromiseCmd)
	intHelmPromiseCmd.Flags().StringVarP(&chartURL, "chart-url", "", "", "The URL (supports OCI and tarball) or local path of the Helm chart")
	intHelmPromiseCmd.Flags().StringVarP(&chartVersion, "chart-version", "", "", "The Helm chart version. Default to latest")
	intHelmPromiseCmd.Flags().StringVarP(&chartName, "chart-name", "", "", "The Helm chart name. Required when using Helm repository")
	intHelmPromiseCmd.MarkFlagRequired("chart-url")
}

func InitHelmPromise(cmd *cobra.Command, args []string) error {
	printPreviewWarning()
	promiseName := args[0]
	resourceConfigure, err := generateHelmResourceConfigurePipeline()
	if err != nil {
		return err
	}

	crdSchema, err := schemaFromChart()
	if err != nil {
		return err
	}

	templateValues, err := generateTemplateValues(promiseName, "helm-promise", flags(), resourceConfigure, "[]", crdSchema)
	if err != nil {
		return err
	}

	templates := map[string]string{
		resourceFileName: "templates/promise/example-resource.yaml.tpl",
		"README.md":      "templates/promise/README.md.tpl",
	}

	if split {
		templates[apiFileName] = "templates/promise/api.yaml.tpl"
		templates[dependenciesFileName] = "templates/promise/dependencies.yaml"
		templates[resourceConfigureWorkflowFileName] = "templates/promise/workflow.yaml.tpl"
	} else {
		templates[promiseFileName] = "templates/promise/promise.yaml.tpl"
	}

	err = templateFiles(promiseTemplates, outputDir, templates, templateValues)
	if err != nil {
		return err
	}

	dirName := "the current directory"
	if outputDir != "." {
		dirName = outputDir
	}

	fmt.Printf("%s promise bootstrapped in %s\n", promiseName, dirName)
	return nil
}

func generateHelmResourceConfigurePipeline() (string, error) {
	envVars := []corev1.EnvVar{{Name: "CHART_URL", Value: chartURL}}
	if chartName != "" {
		envVars = append(envVars, corev1.EnvVar{Name: "CHART_NAME", Value: chartName})
	}

	if chartVersion != "" {
		envVars = append(envVars, corev1.EnvVar{Name: "CHART_VERSION", Value: chartVersion})
	}

	pipelines := []unstructured.Unstructured{
		{
			Object: map[string]interface{}{
				"apiVersion": "platform.kratix.io/v1alpha1",
				"kind":       "Pipeline",
				"metadata": map[string]interface{}{
					"name": "instance-configure",
				},
				"spec": map[string]interface{}{
					"containers": []interface{}{
						v1alpha1.Container{
							Name:  "instance-configure",
							Image: "ghcr.io/syntasso/kratix-cli/helm-resource-configure:v0.3.1", // x-release-please-version
							Env:   envVars,
						},
					},
				},
			},
		},
	}
	pipelineBytes, err := yaml.Marshal(pipelines)
	if err != nil {
		return "", err
	}
	return string(pipelineBytes), nil
}

func schemaFromChart() (string, error) {
	values, err := valuesFromChart()
	if err != nil {
		return "", err
	}
	schema, err := internal.HelmValuesToSchema(values)
	if err != nil {
		return "", fmt.Errorf("failed to convert helm values to schema: %w", err)
	}

	bytes, err := yaml.Marshal(*schema)
	if err != nil {
		return "", err
	}

	return string(bytes), nil
}

func valuesFromChart() (map[string]interface{}, error) {
	chartPath, err := locateChart()
	if err != nil {
		return nil, err
	}

	chart, err := loader.Load(chartPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load helm chart: %w", err)
	}
	return chart.Values, nil
}

func locateChart() (string, error) {
	if chartName == "" {
		if _, err := os.Stat(chartURL); err == nil {
			return chartURL, nil
		}
		if filepath.IsAbs(chartURL) || strings.HasPrefix(chartURL, ".") {
			return "", fmt.Errorf("path %q not found", chartURL)
		}
	}

	settings := cli.New()
	registryClient, _ := registry.NewClient()

	chartRef := chartURL
	if chartName != "" {
		var err error
		chartRef, err = repo.FindChartInRepoURL(chartURL, chartName, getter.All(settings), repo.WithChartVersion(chartVersion))
		if err != nil {
			return "", fmt.Errorf("failed to fetch helm chart: %w", err)
		}
	}

	if err := os.MkdirAll(settings.RepositoryCache, 0o755); err != nil {
		return "", err
	}
	dl := downloader.ChartDownloader{
		Out:              os.Stdout,
		Getters:          getter.All(settings),
		Options:          []getter.Option{getter.WithRegistryClient(registryClient)},
		RepositoryConfig: settings.RepositoryConfig,
		RepositoryCache:  settings.RepositoryCache,
		ContentCache:     settings.ContentCache,
		RegistryClient:   registryClient,
	}
	chartPath, _, err := dl.DownloadToCache(chartRef, chartVersion)
	if err != nil {
		return "", fmt.Errorf("failed to fetch helm chart: %w", err)
	}
	return chartPath, nil
}

func flags() string {
	flags := fmt.Sprintf("--chart-url %s", chartURL)
	if chartName != "" {
		flags += fmt.Sprintf(" --chart-name %s", chartName)
	}
	if chartVersion != "" {
		flags += fmt.Sprintf(" --chart-version %s", chartVersion)
	}

	return flags
}
