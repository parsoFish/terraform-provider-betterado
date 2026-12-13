package graph_test

// Unit tests for validator wiring on betterado_group and betterado_group_membership.
//
// These tests use resource.UnitTest (no TF_ACC required) to verify that the
// conflict-triangle on betterado_group and the mode-enum on
// betterado_group_membership raise the expected diagnostics.
//
// The minimal provider factory serves only the two resources under test so the
// tests have no network dependency.

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	tftest "github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/graph"
)

// ── minimal test provider ─────────────────────────────────────────────────────

// validatorTestProvider is a bare-minimum provider that exposes the two graph
// resources. It never calls Configure so it works without credentials.
type validatorTestProvider struct{}

func (p *validatorTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "betterado"
}

func (p *validatorTestProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{}
}

func (p *validatorTestProvider) Configure(_ context.Context, _ provider.ConfigureRequest, _ *provider.ConfigureResponse) {
}

func (p *validatorTestProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		graph.NewGroupResource,
		graph.NewGroupMembershipResource,
	}
}

func (p *validatorTestProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}

func providerFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"betterado": providerserver.NewProtocol6WithError(&validatorTestProvider{}),
	}
}

// requireTerraformBinary fails the test when no terraform binary is available:
// these tests only check anything by running it, so a skip would let the gate
// pass without running them.
func requireTerraformBinary(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("terraform"); err != nil && os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		t.Fatal("terraform binary not found on PATH and TF_ACC_TERRAFORM_PATH is not set: these tests run it")
	}
}

// TestGroupValidators verifies that the conflict triangle on betterado_group
// and the validators on betterado_group_membership reject invalid
// configuration at validation time.
func TestGroupValidators(t *testing.T) {
	requireTerraformBinary(t)
	cases := []struct {
		name        string
		config      string
		errorRegexp string
	}{
		{
			name: "origin_id and mail",
			config: `
resource "betterado_group" "test" {
  origin_id = "some-origin-id"
  mail      = "group@example.com"
}
`,
			errorRegexp: `(?i)(Invalid Attribute Combination|cannot be configured together)`,
		},
		{
			name: "origin_id and display_name",
			config: `
resource "betterado_group" "test" {
  origin_id    = "some-origin-id"
  display_name = "My Group"
}
`,
			errorRegexp: `(?i)(Invalid Attribute Combination|cannot be configured together)`,
		},
		{
			name: "mail and display_name",
			config: `
resource "betterado_group" "test" {
  mail         = "group@example.com"
  display_name = "My Group"
}
`,
			errorRegexp: `(?i)(Invalid Attribute Combination|cannot be configured together)`,
		},
		{
			name: "origin_id and scope",
			config: `
resource "betterado_group" "test" {
  origin_id = "some-origin-id"
  scope     = "00000000-0000-0000-0000-000000000001"
}
`,
			errorRegexp: `(?i)(Invalid Attribute Combination|cannot be configured together)`,
		},
		{
			name: "mail and scope",
			config: `
resource "betterado_group" "test" {
  mail  = "group@example.com"
  scope = "00000000-0000-0000-0000-000000000001"
}
`,
			errorRegexp: `(?i)(Invalid Attribute Combination|cannot be configured together)`,
		},
		{
			name: "membership invalid mode",
			config: `
resource "betterado_group_membership" "test" {
  group   = "vssgp.some-descriptor"
  mode    = "replace"
  members = []
}
`,
			errorRegexp: `(?i)(invalid|value must be one of)`,
		},
		{
			name: "membership empty group descriptor",
			config: `
resource "betterado_group_membership" "test" {
  group   = ""
  members = []
}
`,
			errorRegexp: `(?i)(invalid|length|must be at least|empty)`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tftest.UnitTest(t, tftest.TestCase{
				ProtoV6ProviderFactories: providerFactories(),
				Steps: []tftest.TestStep{
					{
						Config:      tc.config,
						ExpectError: regexp.MustCompile(tc.errorRegexp),
					},
				},
			})
		})
	}
}
