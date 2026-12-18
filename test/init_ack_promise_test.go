package integration_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("InitAckPromise", func() {
	var r *runner
	var workingDir string
	var initPromiseCmd []string
	var session *gexec.Session

	BeforeEach(func() {
		var err error
		workingDir, err = os.MkdirTemp("", "kratix-test")
		Expect(err).NotTo(HaveOccurred())
		r = &runner{exitCode: 0}
		r.flags = map[string]string{
			"--group":      "syntasso.io",
			"--kind":       "S3Bucket",
			"--version":    "v1",
			"--crd-source": "assets/ack/bucket-crd.yaml",
			"--dir":        workingDir,
		}
		initPromiseCmd = []string{"init", "ack-promise", "s3buckets"}
	})

	AfterEach(func() {
		Expect(os.RemoveAll(workingDir)).To(Succeed())
	})

	When("called without required flags", func() {
		It("prints an error", func() {
			r.exitCode = 1
			r.flags = map[string]string{}
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: required flag\(s\) "crd-source", "group", "kind" not set`))
		})
	})

	When("called without required arguments", func() {
		It("prints an error", func() {
			r.exitCode = 1
			session := r.run("init", "ack-promise")
			Expect(session.Err).To(gbytes.Say(`Error: accepts 1 arg\(s\), received 0`))
		})
	})

	When("the CRD file does not exist", func() {
		It("returns an error", func() {
			r.flags["--crd-source"] = "does-not-exist"
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: --crd-source "does-not-exist" is not a file or an http\(s\) URL; check the path exists \(relative paths are resolved from the current directory\)`))
		})
	})

	When("the file contains no CRD", func() {
		It("returns an error", func() {
			r.flags["--crd-source"] = "assets/ack/no-crd.yaml"
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: expected exactly one CustomResourceDefinition in assets/ack/no-crd.yaml, found 0`))
		})
	})

	When("the file contains more than one CRD", func() {
		It("returns an error", func() {
			r.flags["--crd-source"] = "assets/ack/two-crds.yaml"
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: expected exactly one CustomResourceDefinition in assets/ack/two-crds.yaml, found 2; use --controller-manifests for any other ACK resources`))
		})
	})

	When("the CRD is not an ACK CRD", func() {
		It("returns an error", func() {
			r.flags["--crd-source"] = "assets/ack/non-ack-crd.yaml"
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: CRD buckets.example.com is not an ACK CRD: expected an API group ending in k8s.aws, got example.com`))
		})
	})

	When("the CRD has no versions", func() {
		It("names the file in the error", func() {
			r.flags["--crd-source"] = "assets/ack/no-versions-crd.yaml"
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: no versions found in CRD in assets/ack/no-versions-crd.yaml`))
		})
	})

	When("the stored version of the CRD has no schema", func() {
		It("returns an error instead of crashing", func() {
			r.flags["--crd-source"] = "assets/ack/no-schema-crd.yaml"
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: version v1alpha1 of CRD buckets.s3.services.k8s.aws in assets/ack/no-schema-crd.yaml has no schema`))
		})
	})

	When("the stored version of the CRD has a schema without properties", func() {
		It("returns an error instead of crashing", func() {
			r.flags["--crd-source"] = "assets/ack/no-properties-crd.yaml"
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: version v1alpha1 of CRD buckets.s3.services.k8s.aws in assets/ack/no-properties-crd.yaml has no schema properties`))
		})
	})

	When("the CRD has several versions", func() {
		It("uses the stored version for the Promise and the workflow", func() {
			r.flags["--crd-source"] = "assets/ack/multi-version-crd.yaml"
			session = r.run(initPromiseCmd...)
			promise := cat(filepath.Join(workingDir, "promise.yaml"))
			Expect(promise).To(SatisfyAll(
				ContainSubstring("name: OPERATOR_VERSION\n              value: v1beta1"),
				ContainSubstring("- name: v1\n"),
			))
			Expect(promise).NotTo(ContainSubstring("value: v1alpha1"))
		})
	})

	Describe("when --crd-source is a URL", func() {
		var server *httptest.Server

		BeforeEach(func() {
			assets, err := filepath.Abs("assets/ack")
			Expect(err).NotTo(HaveOccurred())
			server = httptest.NewServer(http.FileServer(http.Dir(assets)))
		})

		AfterEach(func() {
			server.Close()
		})

		It("generates the same promise as the equivalent file", func() {
			r.flags["--crd-source"] = server.URL + "/bucket-crd.yaml"
			session = r.run(initPromiseCmd...)
			expectFilesEqual(workingDir, "assets/ack/expected-output", []string{"promise.yaml", "example-resource.yaml"})
			Expect(cat(filepath.Join(workingDir, "README.md"))).To(
				ContainSubstring("--crd-source " + server.URL + "/bucket-crd.yaml"),
			)
			Expect(session.Out).To(gbytes.Say(`ACK Promise generated successfully.`))
		})

		It("explains when the URL cannot be found", func() {
			r.flags["--crd-source"] = server.URL + "/missing.yaml"
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: failed to fetch ` + server.URL + `/missing.yaml: server responded 404 Not Found`))
		})

		It("explains when the server cannot be reached", func() {
			url := server.URL + "/bucket-crd.yaml"
			server.Close()
			r.flags["--crd-source"] = url
			r.exitCode = 1
			session := r.run(initPromiseCmd...)
			Expect(session.Err).To(gbytes.Say(`Error: failed to fetch ` + url))
		})
	})

	Describe("generating a promise from an ACK CRD", func() {
		It("generates the promise, example resource and README", func() {
			session = r.run(initPromiseCmd...)
			Expect(getFiles(workingDir)).To(ConsistOf("promise.yaml", "example-resource.yaml", "README.md"))
			expectFilesEqual(workingDir, "assets/ack/expected-output", []string{"promise.yaml", "example-resource.yaml"})
			Expect(cat(filepath.Join(workingDir, "README.md"))).To(SatisfyAll(
				ContainSubstring("kratix init ack-promise s3buckets"),
				ContainSubstring("--crd-source assets/ack/bucket-crd.yaml --group syntasso.io --kind S3Bucket"),
			))
			Expect(session.Out).To(gbytes.Say(`ACK Promise generated successfully.`))
		})

		Describe("with the --split flag", func() {
			It("generates the expected files", func() {
				r.flags["--split"] = ""
				session = r.run(initPromiseCmd...)
				Expect(getFiles(workingDir)).To(ConsistOf("api.yaml", "workflows", "example-resource.yaml", "README.md", "dependencies.yaml"))
				expected := "assets/ack/expected-output-with-split"
				expectFilesEqual(workingDir, expected, []string{
					"api.yaml",
					"dependencies.yaml",
					"example-resource.yaml",
					"workflows/resource/configure/workflow.yaml",
				})
				Expect(session.Out).To(gbytes.Say(`ACK Promise generated successfully.`))
			})
		})

		Describe("with --controller-manifests", func() {
			It("adds the controller manifests and the CRD, once, as dependencies", func() {
				r.flags["--controller-manifests"] = "assets/ack/controller"
				session = r.run(initPromiseCmd...)
				expectFilesEqual(workingDir, "assets/ack/expected-output-with-controller-manifests", []string{"promise.yaml", "example-resource.yaml"})
				Expect(cat(filepath.Join(workingDir, "README.md"))).To(
					ContainSubstring("--crd-source assets/ack/bucket-crd.yaml --controller-manifests assets/ack/controller"),
				)
			})
		})

		Describe("with a controller manifests file that already holds the CRD", func() {
			It("adds the CRD once", func() {
				r.flags["--controller-manifests"] = "assets/ack/controller-with-crd.yaml"
				session = r.run(initPromiseCmd...)
				promise := cat(filepath.Join(workingDir, "promise.yaml"))
				Expect(strings.Count(promise, "name: buckets.s3.services.k8s.aws")).To(Equal(1))
				Expect(promise).To(ContainSubstring("name: ack-s3-controller"))
			})
		})

		Describe("with --skip-dependencies", func() {
			It("generates a promise without dependencies", func() {
				r.flags["--skip-dependencies"] = ""
				session = r.run(initPromiseCmd...)
				expectFilesEqual(workingDir, "assets/ack/expected-output-with-skip-dependencies", []string{"promise.yaml", "example-resource.yaml"})
				Expect(cat(filepath.Join(workingDir, "README.md"))).To(
					ContainSubstring("--crd-source assets/ack/bucket-crd.yaml --skip-dependencies"),
				)
			})
		})

		It("explains in the README what the destination needs for ACK", func() {
			session = r.run(initPromiseCmd...)
			Expect(cat(filepath.Join(workingDir, "README.md"))).To(SatisfyAll(
				ContainSubstring("AWS Controllers for Kubernetes (ACK)"),
				ContainSubstring("ack=enabled"),
			))
		})

		It("does not warn about required fields without a default", func() {
			session = r.run(initPromiseCmd...)
			Expect(string(session.Out.Contents())).NotTo(ContainSubstring("warning"))
		})

		It("fills the required fields in the example resource", func() {
			session = r.run(initPromiseCmd...)
			Expect(cat(filepath.Join(workingDir, "example-resource.yaml"))).To(ContainSubstring("name: example-name"))
		})
	})
})
