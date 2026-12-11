//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// The kinds say the same thing in the same words. These tests run every kind through the same requests.

func allKindSpecs() map[string]endpointSpec {
	return map[string]endpointSpec{
		"serviceEndpointAppCenterSpec":                   serviceEndpointAppCenterSpec(),
		"serviceEndpointArgoCDSpec":                      serviceEndpointArgoCDSpec(),
		"serviceEndpointArtifactorySpec":                 serviceEndpointArtifactorySpec(),
		"serviceEndpointAwsSpec":                         serviceEndpointAwsSpec(),
		"serviceEndpointAwsTerraformSpec":                serviceEndpointAwsTerraformSpec(),
		"serviceEndpointAzureCRSpec":                     serviceEndpointAzureCRSpec(),
		"serviceEndpointAzureClassicSpec":                serviceEndpointAzureClassicSpec(),
		"serviceEndpointAzureDevOpsWorkloadIdentitySpec": serviceEndpointAzureDevOpsWorkloadIdentitySpec(),
		"serviceEndpointAzureRMSpec":                     serviceEndpointAzureRMSpec(),
		"serviceEndpointAzureServiceBusSpec":             serviceEndpointAzureServiceBusSpec(),
		"serviceEndpointBitBucketSpec":                   serviceEndpointBitBucketSpec(),
		"serviceEndpointBlackDuckSpec":                   serviceEndpointBlackDuckSpec(),
		"serviceEndpointCargoSpec":                       serviceEndpointCargoSpec(),
		"serviceEndpointCheckMarxOneSpec":                serviceEndpointCheckMarxOneSpec(),
		"serviceEndpointCheckMarxSASTSpec":               serviceEndpointCheckMarxSASTSpec(),
		"serviceEndpointCheckMarxSCASpec":                serviceEndpointCheckMarxSCASpec(),
		"serviceEndpointChefSpec":                        serviceEndpointChefSpec(),
		"serviceEndpointDockerRegistrySpec":              serviceEndpointDockerRegistrySpec(),
		"serviceEndpointDockerhostSpec":                  serviceEndpointDockerhostSpec(),
		"serviceEndpointDynamicsLifecycleServicesSpec":   serviceEndpointDynamicsLifecycleServicesSpec(),
		"serviceEndpointExternalTFSSpec":                 serviceEndpointExternalTFSSpec(),
		"serviceEndpointGcpTerraformSpec":                serviceEndpointGcpTerraformSpec(),
		"serviceEndpointGenericGitSpec":                  serviceEndpointGenericGitSpec(),
		"serviceEndpointGenericSpec":                     serviceEndpointGenericSpec(),
		"serviceEndpointGitHubEnterpriseCloudSpec":       serviceEndpointGitHubEnterpriseCloudSpec(),
		"serviceEndpointGitHubEnterpriseSpec":            serviceEndpointGitHubEnterpriseSpec(),
		"serviceEndpointGitHubSpec":                      serviceEndpointGitHubSpec(),
		"serviceEndpointGitLabSpec":                      serviceEndpointGitLabSpec(),
		"serviceEndpointIncomingWebhookSpec":             serviceEndpointIncomingWebhookSpec(),
		"serviceEndpointJFrogArtifactoryV2Spec":          serviceEndpointJFrogArtifactoryV2Spec(),
		"serviceEndpointJFrogDistributionV2Spec":         serviceEndpointJFrogDistributionV2Spec(),
		"serviceEndpointJFrogPlatformV2Spec":             serviceEndpointJFrogPlatformV2Spec(),
		"serviceEndpointJFrogXRayV2Spec":                 serviceEndpointJFrogXRayV2Spec(),
		"serviceEndpointJenkinsSpec":                     serviceEndpointJenkinsSpec(),
		"serviceEndpointKubernetesSpec":                  serviceEndpointKubernetesSpec(),
		"serviceEndpointMavenSpec":                       serviceEndpointMavenSpec(),
		"serviceEndpointNexusSpec":                       serviceEndpointNexusSpec(),
		"serviceEndpointNpmSpec":                         serviceEndpointNpmSpec(),
		"serviceEndpointNuGetSpec":                       serviceEndpointNuGetSpec(),
		"serviceEndpointOCITerraformSpec":                serviceEndpointOCITerraformSpec(),
		"serviceEndpointOctopusDeploySpec":               serviceEndpointOctopusDeploySpec(),
		"serviceEndpointOpenshiftSpec":                   serviceEndpointOpenshiftSpec(),
		"serviceEndpointPythonDownloadSpec":              serviceEndpointPythonDownloadSpec(),
		"serviceEndpointPythonUploadSpec":                serviceEndpointPythonUploadSpec(),
		"serviceEndpointRunPipelineSpec":                 serviceEndpointRunPipelineSpec(),
		"serviceEndpointSSHSpec":                         serviceEndpointSSHSpec(),
		"serviceEndpointServiceFabricSpec":               serviceEndpointServiceFabricSpec(),
		"serviceEndpointSnykSpec":                        serviceEndpointSnykSpec(),
		"serviceEndpointSonarCloudSpec":                  serviceEndpointSonarCloudSpec(),
		"serviceEndpointSonarQubeSpec":                   serviceEndpointSonarQubeSpec(),
		"serviceEndpointSubversionSpec":                  serviceEndpointSubversionSpec(),
		"serviceEndpointVisualStudioMarketplaceSpec":     serviceEndpointVisualStudioMarketplaceSpec(),
	}
}

func kindState(t *testing.T, r resource.Resource) map[string]any {
	t.Helper()
	return map[string]any{"id": importTestEndpointID.String(), "project_id": importTestProjectID.String()}
}

func TestEveryKind_DeletingAGoneEndpointSucceeds(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(azuredevops.WrappedError{StatusCode: converter.Int(404)})
			r := endpointResourceWithClient(spec, agg)
			resp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: se27State(t, r, kindState(t, r))}, resp)
			assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestEveryKind_ReadTreatsTheServicesNotFoundAnswersAsGone(t *testing.T) {
	answers := map[string]struct {
		ep  *serviceendpoint.ServiceEndpoint
		err error
	}{
		"missing project": {err: azuredevops.WrappedError{StatusCode: converter.Int(400), Message: converter.String("VS800075: The project does not exist")}},
		"404":             {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
		"empty body":      {},
	}
	for name, spec := range allKindSpecs() {
		for answer, result := range answers {
			t.Run(name+"/"+answer, func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
				r := endpointResourceWithClient(spec, agg)
				resp := runReadFrom(t, r, se27State(t, r, kindState(t, r)))
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.True(t, resp.State.Raw.IsNull(), "a deleted endpoint must be removed from state")
			})
		}
	}
}

func TestEveryKind_APIErrorsAndBadIDsAreWordedTheSameWay(t *testing.T) {
	boom := errors.New("the service said no")
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, boom)
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(boom)
			r := endpointResourceWithClient(spec, agg)

			read := runReadFrom(t, r, se27State(t, r, kindState(t, r)))
			require.Len(t, read.Diagnostics.Errors(), 1)
			assert.Equal(t, "Error reading service endpoint", read.Diagnostics.Errors()[0].Summary())
			assert.Equal(t, boom.Error(), read.Diagnostics.Errors()[0].Detail())

			del := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: se27State(t, r, kindState(t, r))}, del)
			require.Len(t, del.Diagnostics.Errors(), 1)
			assert.Equal(t, "Error deleting service endpoint", del.Diagnostics.Errors()[0].Summary())
			assert.Equal(t, boom.Error(), del.Diagnostics.Errors()[0].Detail())

			bad := runReadFrom(t, r, se27State(t, r, map[string]any{"id": "not-a-uuid", "project_id": importTestProjectID.String()}))
			require.Len(t, bad.Diagnostics.Errors(), 1)
			assert.Equal(t, "Invalid UUID", bad.Diagnostics.Errors()[0].Summary())
		})
	}
}

func TestEveryKind_SharedAttributesAreDeclaredTheSameWay(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			schema := spec.resourceSchema()
			assert.Equal(t, []validator.String{validate.UUIDString()}, schema.Attributes[attrEndpointProj].(rschema.StringAttribute).Validators, "project_id")
			auth := schema.Attributes[attrEndpointAuth].GetDescription()
			assert.Equal(t, endpointAuthorizationDescription, auth)
			for _, shared := range []string{attrEndpointID, attrEndpointProj, attrEndpointName, attrEndpointDesc} {
				assert.NotEmpty(t, schema.Attributes[shared].GetDescription(), shared)
			}
			data := spec.dataSchema()
			require.Contains(t, data.Attributes, attrEndpointAuth)
			assert.Equal(t, endpointAuthorizationDescription, data.Attributes[attrEndpointAuth].GetDescription())
			assert.True(t, data.Attributes[attrEndpointAuth].IsComputed())
		})
	}
}

func TestEveryKindDataSource_ChecksTheTypeAndRequiresExactlyOneOfIDAndName(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			d := newEndpointDataSource(spec)
			assert.NotEmpty(t, d.ConfigValidators(context.Background()), "exactly one of id and name")

			se, _, agg := newImportMocks(t)
			d.client = agg
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{
				Id: &importTestEndpointID, Type: converter.String("some-other-type"),
			}, nil)
			resp := readDS(t, d, map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()})
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "some-other-type")
		})
	}
}

// The 400 that says a project does not exist means the endpoint is gone; the 400s that say a work item type or a
// permission is missing do not.
func TestEveryKind_OnlyANotFoundOrAMissingProjectMeansGone(t *testing.T) {
	noPermission := azuredevops.WrappedError{StatusCode: converter.Int(400), Message: converter.String("VS1640142: not found or you do not have permission")}
	pointer404 := &azuredevops.WrappedError{StatusCode: converter.Int(404)}
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, noPermission)
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(noPermission)
			r := endpointResourceWithClient(spec, agg)

			read := runReadFrom(t, r, se27State(t, r, kindState(t, r)))
			assert.True(t, read.Diagnostics.HasError(), "a read that fails on a permission is an error, not a removal")
			assert.False(t, read.State.Raw.IsNull())

			del := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: se27State(t, r, kindState(t, r))}, del)
			assert.True(t, del.Diagnostics.HasError(), "a delete that fails on a permission is an error")
		})
	}
	assert.True(t, utils.ResponseWasNotFound(pointer404))
	assert.True(t, utils.ResponseWasNotFound(azuredevops.WrappedError{StatusCode: converter.Int(404)}))
	assert.False(t, utils.ResponseWasNotFound(errors.New("boom")))
	assert.False(t, utils.ResponseWasNotFound(nil))
}

// kindEndpoint is the smallest endpoint a read of the kind can refresh from.
func kindEndpoint(spec endpointSpec) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id: &importTestEndpointID, Name: converter.String("ep-name"), Type: converter.String(spec.EndpointType),
		Description:   converter.String("ep description"),
		Url:           converter.String("https://ep.example.com"),
		Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String(kindScheme(spec))},
	}
}

// kindScheme is the authorization scheme a read reports for the kind. The workload identity kind reports its own
// whatever the service answers.
func kindScheme(spec endpointSpec) string {
	if spec.TypeName == "azuredevops_workload_identity" {
		return serviceEndpointWorkloadIdentityScheme
	}
	return "Token"
}

// assertURLWhereTheKindHasOne checks the url a read copies into the attribute the kind keeps it in, if it has one.
func assertURLWhereTheKindHasOne(t *testing.T, spec endpointSpec, state tfsdk.State) {
	t.Helper()
	var url types.String
	if state.GetAttribute(context.Background(), path.Root(spec.urlAttr()), &url).HasError() {
		return
	}
	assert.Equal(t, "https://ep.example.com", url.ValueString(), spec.urlAttr())
}

func importID() string { return importTestProjectID.String() + "/" + importTestEndpointID.String() }

func TestEveryKind_ImportThenReadFillsTheSharedAttributes(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(kindEndpoint(spec), nil)
			r := endpointResourceWithClient(spec, agg)
			_, ok := resource.Resource(r).(resource.ResourceWithImportState)
			require.True(t, ok)

			imp := runImport(t, r, importID())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull(), "state must survive Read")
			for attr, want := range map[string]string{
				attrEndpointProj: importTestProjectID.String(), attrEndpointID: importTestEndpointID.String(),
				attrEndpointName: "ep-name", attrEndpointDesc: "ep description",
			} {
				assert.Equal(t, want, stringAttr(t, read.State, attr).ValueString(), attr)
			}
			assertURLWhereTheKindHasOne(t, spec, read.State)
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root(attrEndpointAuth), &auth).HasError())
			assert.Equal(t, kindScheme(spec), auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestEveryKind_ImportResolvesAProjectName(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			_, co, agg := newImportMocks(t)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
					require.NotNil(t, args.ProjectId)
					assert.Equal(t, "my project", *args.ProjectId)
					return &core.TeamProject{Id: &importTestProjectID}, nil
				},
			)
			imp := runImport(t, endpointResourceWithClient(spec, agg), "my project/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, attrEndpointProj).ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, attrEndpointID).ValueString())
		})
	}
}

func TestEveryKind_ImportReportsAFailedProjectLookup(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			_, co, agg := newImportMocks(t)
			co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
			imp := runImport(t, endpointResourceWithClient(spec, agg), "missing/"+importTestEndpointID.String())
			require.True(t, imp.Diagnostics.HasError())
			assert.Contains(t, imp.Diagnostics.Errors()[0].Detail(), "boom")
		})
	}
}

func TestEveryKind_ImportRejectsABadID(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			// A malformed ID makes no API call: the mocks fail the test on any call.
			_, _, agg := newImportMocks(t)
			r := endpointResourceWithClient(spec, agg)
			for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid", "p/" + importTestEndpointID.String() + "/x"} {
				assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
			}
		})
	}
}

func TestEveryKind_ReadKeepsTheStateOnAServerError(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
				Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
			r := endpointResourceWithClient(spec, agg)
			read := runReadFrom(t, r, se27State(t, r, kindState(t, r)))
			assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
			assert.False(t, read.State.Raw.IsNull())
		})
	}
}

func TestEveryKind_ReadWithoutAClientFails(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			r := newEndpointResource(spec)
			read := runReadFrom(t, r, se27State(t, r, kindState(t, r)))
			assert.True(t, read.Diagnostics.HasError())
			d := newEndpointDataSource(spec)
			assert.True(t, readDS(t, d, map[string]string{"project_id": "p", "service_endpoint_name": "n"}).Diagnostics.HasError())
		})
	}
}

func TestEveryKindDataSource_RequiresExactlyOneOfIDAndName(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			ds := newEndpointDataSource(spec)
			validate := func(values map[string]string) bool {
				failed := false
				for _, v := range ds.ConfigValidators(context.Background()) {
					resp := &datasource.ValidateConfigResponse{}
					v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: dataSourceConfig(t, ds, values)}, resp)
					failed = failed || resp.Diagnostics.HasError()
				}
				return failed
			}
			assert.False(t, validate(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}))
			assert.False(t, validate(map[string]string{"project_id": "p", "service_endpoint_name": "n"}))
			assert.True(t, validate(map[string]string{"project_id": "p"}))
			assert.True(t, validate(map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String(), "service_endpoint_name": "n"}))
		})
	}
}

func TestEveryKindDataSource_ReadsByIDAndByName(t *testing.T) {
	for name, spec := range allKindSpecs() {
		t.Run(name+"/by id", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(kindEndpoint(spec), nil)
			resp := readDS(t, endpointDataSourceWithClient(spec, agg), map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "service_endpoint_id").ValueString())
			assert.Equal(t, "ep-name", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
			assert.Equal(t, "ep description", stringAttr(t, resp.State, "description").ValueString())
			if !spec.DataOwnURL {
				assertURLWhereTheKindHasOne(t, spec, resp.State)
			}
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, kindScheme(spec), auth.Elements()["scheme"].(types.String).ValueString())
		})
		t.Run(name+"/by name", func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			wantArgs := serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(spec.EndpointType),
			}
			if spec.DataType != "" {
				wantArgs.Type = converter.String(spec.DataType)
			}
			if spec.DataIncludeFailed {
				wantArgs.IncludeFailed = converter.Bool(true)
			}
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), wantArgs).Return(&[]serviceendpoint.ServiceEndpoint{*kindEndpoint(spec)}, nil)
			resp := readDS(t, endpointDataSourceWithClient(spec, agg), map[string]string{"project_id": "p", "service_endpoint_name": "the-name"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, "ep-name", stringAttr(t, resp.State, "service_endpoint_name").ValueString())
			assert.Equal(t, importTestEndpointID.String(), stringAttr(t, resp.State, "service_endpoint_id").ValueString())
		})
	}
}

func TestEveryKindDataSource_ReportsWhatWentWrong(t *testing.T) {
	byID := map[string]string{"project_id": "p", "service_endpoint_id": importTestEndpointID.String()}
	byName := map[string]string{"project_id": "p", "service_endpoint_name": "n"}
	cases := map[string]struct {
		cfg   map[string]string
		setup func(se *azdosdkmocks.MockServiceendpointClient, spec endpointSpec)
		want  string
	}{
		"invalid id": {
			cfg:   map[string]string{"project_id": "p", "service_endpoint_id": "not-a-uuid"},
			setup: func(*azdosdkmocks.MockServiceendpointClient, endpointSpec) {},
			want:  "invalid service endpoint ID",
		},
		"empty body by id": {
			cfg: byID,
			setup: func(se *azdosdkmocks.MockServiceendpointClient, _ endpointSpec) {
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil)
			},
			want: "was not found",
		},
		"api error by id": {
			cfg: byID,
			setup: func(se *azdosdkmocks.MockServiceendpointClient, _ endpointSpec) {
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
			},
			want: "kaboom",
		},
		"404 by id": {
			cfg: byID,
			setup: func(se *azdosdkmocks.MockServiceendpointClient, _ endpointSpec) {
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
			},
			want: "no service endpoint with ID",
		},
		"wrong type by id": {
			cfg: byID,
			setup: func(se *azdosdkmocks.MockServiceendpointClient, spec endpointSpec) {
				wrongType := kindEndpoint(spec)
				wrongType.Type = converter.String("someothertype")
				se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(wrongType, nil)
			},
			want: "someothertype",
		},
		"no match by name": {
			cfg: byName,
			setup: func(se *azdosdkmocks.MockServiceendpointClient, _ endpointSpec) {
				se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
			},
			want: "found in project",
		},
		"api error by name": {
			cfg: byName,
			setup: func(se *azdosdkmocks.MockServiceendpointClient, _ endpointSpec) {
				se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
			},
			want: "kaboom",
		},
	}
	for name, spec := range allKindSpecs() {
		for caseName, c := range cases {
			t.Run(name+"/"+caseName, func(t *testing.T) {
				se, _, agg := newImportMocks(t)
				c.setup(se, spec)
				resp := readDS(t, endpointDataSourceWithClient(spec, agg), c.cfg)
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), c.want)
			})
		}
	}
}

// These data sources are built through their constructors nowhere else in this package.
func TestDataSourceConstructors_BuildTheDataSource(t *testing.T) {
	for typeName, build := range map[string]func() datasource.DataSource{
		"betterado_serviceendpoint_artifactory":             NewServiceEndpointArtifactoryDataSource,
		"betterado_serviceendpoints":                        NewServiceEndpointsDataSource,
		"betterado_serviceendpoint_visualstudiomarketplace": NewServiceEndpointVisualStudioMarketplaceDataSource,
		"betterado_serviceendpoint_jfrog_artifactory_v2":    NewServiceEndpointJFrogArtifactoryV2DataSource,
		"betterado_serviceendpoint_jfrog_distribution_v2":   NewServiceEndpointJFrogDistributionV2DataSource,
		"betterado_serviceendpoint_jfrog_platform_v2":       NewServiceEndpointJFrogPlatformV2DataSource,
		"betterado_serviceendpoint_jfrog_xray_v2":           NewServiceEndpointJFrogXRayV2DataSource,
	} {
		t.Run(typeName, func(t *testing.T) {
			ds := build()
			require.NotNil(t, ds)
			var meta datasource.MetadataResponse
			ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, typeName, meta.TypeName)
		})
	}
}
