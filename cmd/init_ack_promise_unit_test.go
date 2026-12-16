package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

// The ACK promise deliberately reuses the operator stage image. If someone
// points it at a different image, this fails so they make that choice on purpose.
func TestAckPromiseUsesTheOperatorStageImage(t *testing.T) {
	if ackContainerImage != operatorContainerImage {
		t.Fatalf("ackContainerImage = %q, want the operator image %q", ackContainerImage, operatorContainerImage)
	}
}

func serveBody(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestFetchCrdSourceLeavesFilePathsAlone(t *testing.T) {
	existing := filepath.Join(t.TempDir(), "crd.yaml")
	if err := os.WriteFile(existing, []byte("kind: CustomResourceDefinition\n"), 0o600); err != nil {
		t.Fatalf("could not write test file: %v", err)
	}

	path, cleanup, err := fetchCrdSource(existing)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer cleanup()
	if path != existing {
		t.Fatalf("path = %q, want the original path", path)
	}
}

func TestFetchCrdSourceExplainsAMissingFile(t *testing.T) {
	_, cleanup, err := fetchCrdSource("does-not-exist")
	defer cleanup()
	if err == nil {
		t.Fatal("expected an error for a missing file")
	}
	want := `--crd-source "does-not-exist" is not a file or an http(s) URL`
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %q, want it to contain %q", err.Error(), want)
	}
}

func TestFetchCrdSourceDownloadsAUrlToATemporaryFile(t *testing.T) {
	server := serveBody(t, http.StatusOK, "kind: CustomResourceDefinition\n")

	path, cleanup, err := fetchCrdSource(server.URL + "/crd.yaml")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("could not read downloaded file: %v", err)
	}
	if string(contents) != "kind: CustomResourceDefinition\n" {
		t.Fatalf("downloaded contents = %q", contents)
	}

	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected cleanup to remove %s, stat error: %v", path, err)
	}
}

func TestFetchCrdSourceReportsUnsuccessfulResponses(t *testing.T) {
	server := serveBody(t, http.StatusNotFound, "nope")
	url := server.URL + "/missing.yaml"

	_, _, err := fetchCrdSource(url)
	if err == nil {
		t.Fatal("expected an error")
	}
	want := "failed to fetch " + url + ": server responded 404 Not Found"
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
}

func TestFetchCrdSourceTimesOut(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })

	original := crdFetchTimeout
	crdFetchTimeout = 50 * time.Millisecond
	t.Cleanup(func() { crdFetchTimeout = original })

	_, _, err := fetchCrdSource(server.URL + "/slow.yaml")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "timed out after 50ms") {
		t.Fatalf("error = %q, want it to mention the timeout", err)
	}
}

func TestFetchCrdSourceReportsUnreachableServers(t *testing.T) {
	server := serveBody(t, http.StatusOK, "")
	url := server.URL
	server.Close()

	_, _, err := fetchCrdSource(url + "/crd.yaml")
	if err == nil || !strings.Contains(err.Error(), "failed to fetch "+url+"/crd.yaml") {
		t.Fatalf("error = %v, want a failed to fetch error", err)
	}
}

func TestFetchCrdSourceRejectsOversizedResponses(t *testing.T) {
	server := serveBody(t, http.StatusOK, strings.Repeat("a", maxCrdBytes+1))
	url := server.URL + "/huge.yaml"

	_, _, err := fetchCrdSource(url)
	if err == nil || !strings.Contains(err.Error(), "failed to fetch "+url+": response is larger than") {
		t.Fatalf("error = %v, want a response too large error", err)
	}
}

func raw(value string) *apiextensionsv1.JSON {
	return &apiextensionsv1.JSON{Raw: []byte(value)}
}

func TestAckExampleSpecFillsRequiredFieldsWithValidValues(t *testing.T) {
	minimum := float64(3)
	minItems := int64(1)

	schema := apiextensionsv1.JSONSchemaProps{
		Type:     "object",
		Required: []string{"name", "size", "ratio", "enabled", "mode", "region", "tags", "config", "nodes", "flexible"},
		Properties: map[string]apiextensionsv1.JSONSchemaProps{
			"name":    {Type: "string"},
			"size":    {Type: "integer", Minimum: &minimum},
			"ratio":   {Type: "number"},
			"enabled": {Type: "boolean"},
			"mode":    {Type: "string", Enum: []apiextensionsv1.JSON{*raw(`"fast"`), *raw(`"slow"`)}},
			"region":  {Type: "string", Default: raw(`"eu-west-2"`)},
			"tags":    {Type: "array", Items: &apiextensionsv1.JSONSchemaPropsOrArray{Schema: &apiextensionsv1.JSONSchemaProps{Type: "string"}}},
			"nodes": {
				Type:     "array",
				MinItems: &minItems,
				Items:    &apiextensionsv1.JSONSchemaPropsOrArray{Schema: &apiextensionsv1.JSONSchemaProps{Type: "string"}},
			},
			"config": {
				Type:     "object",
				Required: []string{"key"},
				Properties: map[string]apiextensionsv1.JSONSchemaProps{
					"key":      {Type: "string"},
					"optional": {Type: "string"},
				},
			},
			"flexible": {XIntOrString: true},
			"optional": {Type: "string"},
		},
	}

	want := map[string]any{
		"name":     "example-name",
		"size":     int64(3),
		"ratio":    float64(1),
		"enabled":  false,
		"mode":     "fast",
		"region":   "eu-west-2",
		"tags":     []any{},
		"nodes":    []any{"example-nodes"},
		"config":   map[string]any{"key": "example-key"},
		"flexible": "example-flexible",
	}

	got := ackExampleSpec(schema)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ackExampleSpec() =\n%#v\nwant\n%#v", got, want)
	}
}

func TestAckExampleSpecIsEmptyWhenNothingIsRequired(t *testing.T) {
	schema := apiextensionsv1.JSONSchemaProps{
		Type:       "object",
		Properties: map[string]apiextensionsv1.JSONSchemaProps{"acl": {Type: "string"}},
	}

	got := ackExampleSpec(schema)
	if !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("ackExampleSpec() = %#v, want an empty map", got)
	}
}
