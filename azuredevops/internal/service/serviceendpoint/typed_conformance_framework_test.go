//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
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
	missingProject := azuredevops.WrappedError{StatusCode: converter.Int(400), Message: converter.String("VS800075: The project does not exist")}
	for name, spec := range allKindSpecs() {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, missingProject)
			r := endpointResourceWithClient(spec, agg)
			resp := runReadFrom(t, r, se27State(t, r, kindState(t, r)))
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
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
