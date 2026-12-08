//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

const (
	seUUIDInputGoodID  = "6c1f1c3e-6b2a-4a43-9f0e-2f5d3f8f2d11"
	seUUIDInputBadName = "Contoso Web"
)

// seUUIDInputResources are the typed service endpoint resources whose
// project_id and id used to go through uuid.MustParse.
func seUUIDInputResources() map[string]func() resource.Resource {
	return map[string]func() resource.Resource{
		"argocd":                  NewServiceEndpointArgoCDResource,
		"artifactory":             NewServiceEndpointArtifactoryResource,
		"aws":                     NewServiceEndpointAwsResource,
		"azure_service_bus":       NewServiceEndpointAzureServiceBusResource,
		"azurerm":                 NewServiceEndpointAzureRMResource,
		"black_duck":              NewServiceEndpointBlackDuckResource,
		"checkmarx_one":           NewServiceEndpointCheckMarxOneResource,
		"checkmarx_sast":          NewServiceEndpointCheckMarxSASTResource,
		"checkmarx_sca":           NewServiceEndpointCheckMarxSCAResource,
		"dockerregistry":          NewServiceEndpointDockerRegistryResource,
		"dynamics_lifecycle":      NewServiceEndpointDynamicsLifecycleServicesResource,
		"gcp_terraform":           NewServiceEndpointGcpTerraformResource,
		"generic":                 NewServiceEndpointGenericResource,
		"generic_git":             NewServiceEndpointGenericGitResource,
		"github_enterprise":       NewServiceEndpointGitHubEnterpriseResource,
		"gitlab":                  NewServiceEndpointGitLabResource,
		"incomingwebhook":         NewServiceEndpointIncomingWebhookResource,
		"jenkins":                 NewServiceEndpointJenkinsResource,
		"jfrog_artifactory_v2":    NewServiceEndpointJFrogArtifactoryV2Resource,
		"jfrog_distribution_v2":   NewServiceEndpointJFrogDistributionV2Resource,
		"jfrog_platform_v2":       NewServiceEndpointJFrogPlatformV2Resource,
		"jfrog_xray_v2":           NewServiceEndpointJFrogXRayV2Resource,
		"kubernetes":              NewServiceEndpointKubernetesResource,
		"maven":                   NewServiceEndpointMavenResource,
		"nexus":                   NewServiceEndpointNexusResource,
		"nuget":                   NewServiceEndpointNuGetResource,
		"octopusdeploy":           NewServiceEndpointOctopusDeployResource,
		"openshift":               NewServiceEndpointOpenshiftResource,
		"runpipeline":             NewServiceEndpointRunPipelineResource,
		"servicefabric":           NewServiceEndpointServiceFabricResource,
		"snyk":                    NewServiceEndpointSnykResource,
		"sonarqube":               NewServiceEndpointSonarQubeResource,
		"ssh":                     NewServiceEndpointSSHResource,
		"visualstudiomarketplace": NewServiceEndpointVisualStudioMarketplaceResource,
	}
}

// seUUIDInputConfigured returns the resource wired to a client with no
// services behind it: a method that gets as far as calling one panics, so a
// malformed id has to be stopped before.
func seUUIDInputConfigured(t *testing.T, newResource func() resource.Resource) (resource.Resource, rschema.Schema) {
	t.Helper()
	ctx := context.Background()
	r := newResource()
	var sresp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)

	configurable, ok := r.(resource.ResourceWithConfigure)
	require.True(t, ok)
	var cresp resource.ConfigureResponse
	configurable.Configure(ctx, resource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &cresp)
	require.False(t, cresp.Diagnostics.HasError(), "%v", cresp.Diagnostics)
	return r, sresp.Schema
}

// seUUIDInputObject is an object value of the schema with every attribute null
// except the given strings.
func seUUIDInputObject(t *testing.T, s rschema.Schema, strs map[string]string) tftypes.Value {
	t.Helper()
	objType, ok := s.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range strs {
		vals[name] = tftypes.NewValue(tftypes.String, v)
	}
	return tftypes.NewValue(objType, vals)
}

// seUUIDInputRequireDiagnostic fails unless call returned an error attached to
// attr, without panicking.
func seUUIDInputRequireDiagnostic(t *testing.T, what string, attr string, call func() diag.Diagnostics) {
	t.Helper()
	var diags diag.Diagnostics
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				t.Errorf("%s panicked on a malformed %s: %v", what, attr, rec)
				diags = nil
			}
		}()
		diags = call()
	}()
	if diags == nil {
		return
	}
	require.True(t, diags.HasError(), "%s must return an error for a malformed %s", what, attr)
	for _, d := range diags.Errors() {
		if withPath, ok := d.(diag.DiagnosticWithPath); ok && withPath.Path().Equal(path.Root(attr)) {
			require.Contains(t, d.Detail(), attr)
			require.Contains(t, d.Detail(), "UUID")
			return
		}
	}
	t.Errorf("%s: no error is attached to %q: %v", what, attr, diags)
}

func TestServiceEndpointUUIDInput_projectIDRejectedAtPlan(t *testing.T) {
	for name, newResource := range seUUIDInputResources() {
		t.Run(name, func(t *testing.T) {
			_, s := seUUIDInputConfigured(t, newResource)
			attr, ok := s.Attributes["project_id"].(rschema.StringAttribute)
			require.True(t, ok)

			run := func(v types.String) diag.Diagnostics {
				var all diag.Diagnostics
				for _, val := range attr.Validators {
					resp := &validator.StringResponse{}
					val.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("project_id"), ConfigValue: v}, resp)
					all.Append(resp.Diagnostics...)
				}
				return all
			}

			require.NotEmpty(t, attr.Validators, "project_id has no validator, so a bad value is only found at apply")
			require.False(t, run(types.StringValue(seUUIDInputGoodID)).HasError())
			require.False(t, run(types.StringUnknown()).HasError(), "a value unknown at plan time must pass")

			diags := run(types.StringValue(seUUIDInputBadName))
			require.True(t, diags.HasError(), "a project name must be rejected")
			detail := diags.Errors()[0].Detail()
			require.Contains(t, detail, "project_id")
			require.Contains(t, detail, "UUID")
			require.Contains(t, detail, "not its name")
			require.Contains(t, detail, "data.betterado_project")
		})
	}
}

func TestServiceEndpointUUIDInput_methodsReturnDiagnosticOnMalformedID(t *testing.T) {
	ctx := context.Background()
	for name, newResource := range seUUIDInputResources() {
		t.Run(name, func(t *testing.T) {
			r, s := seUUIDInputConfigured(t, newResource)
			plan := func(strs map[string]string) tfsdk.Plan {
				return tfsdk.Plan{Schema: s, Raw: seUUIDInputObject(t, s, strs)}
			}
			state := func(strs map[string]string) tfsdk.State {
				return tfsdk.State{Schema: s, Raw: seUUIDInputObject(t, s, strs)}
			}
			badProject := map[string]string{"project_id": seUUIDInputBadName, "id": seUUIDInputGoodID}
			badID := map[string]string{"project_id": seUUIDInputGoodID, "id": seUUIDInputBadName}

			seUUIDInputRequireDiagnostic(t, "Create", "project_id", func() diag.Diagnostics {
				resp := &resource.CreateResponse{State: state(nil)}
				r.Create(ctx, resource.CreateRequest{Plan: plan(badProject)}, resp)
				return resp.Diagnostics
			})
			seUUIDInputRequireDiagnostic(t, "Read", "id", func() diag.Diagnostics {
				resp := &resource.ReadResponse{State: state(badID)}
				r.Read(ctx, resource.ReadRequest{State: state(badID)}, resp)
				return resp.Diagnostics
			})
			seUUIDInputRequireDiagnostic(t, "Update", "id", func() diag.Diagnostics {
				resp := &resource.UpdateResponse{State: state(badID)}
				r.Update(ctx, resource.UpdateRequest{Plan: plan(badID), State: state(badID)}, resp)
				return resp.Diagnostics
			})
			seUUIDInputRequireDiagnostic(t, "Update", "project_id", func() diag.Diagnostics {
				resp := &resource.UpdateResponse{State: state(badProject)}
				r.Update(ctx, resource.UpdateRequest{Plan: plan(badProject), State: state(badProject)}, resp)
				return resp.Diagnostics
			})
			seUUIDInputRequireDiagnostic(t, "Delete", "id", func() diag.Diagnostics {
				resp := &resource.DeleteResponse{State: state(badID)}
				r.Delete(ctx, resource.DeleteRequest{State: state(badID)}, resp)
				return resp.Diagnostics
			})
		})
	}
}

func TestServiceEndpointUUIDInput_importStateRejectsMalformedID(t *testing.T) {
	ctx := context.Background()
	importIDs := []string{
		"",
		seUUIDInputBadName,
		seUUIDInputGoodID,
		seUUIDInputGoodID + "/",
		seUUIDInputGoodID + "/" + seUUIDInputBadName,
		seUUIDInputGoodID + "/" + seUUIDInputGoodID + "/extra",
	}
	for name, newResource := range seUUIDInputResources() {
		t.Run(name, func(t *testing.T) {
			r, s := seUUIDInputConfigured(t, newResource)
			importer, ok := r.(resource.ResourceWithImportState)
			require.True(t, ok)
			for _, id := range importIDs {
				t.Run(fmt.Sprintf("%q", id), func(t *testing.T) {
					var diags diag.Diagnostics
					func() {
						defer func() {
							if rec := recover(); rec != nil {
								t.Errorf("ImportState panicked on %q: %v", id, rec)
							}
						}()
						resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: seUUIDInputObject(t, s, nil)}}
						importer.ImportState(ctx, resource.ImportStateRequest{ID: id}, resp)
						diags = resp.Diagnostics
					}()
					require.True(t, diags.HasError(), "ImportState(%q) must return an error", id)
				})
			}
		})
	}
}
