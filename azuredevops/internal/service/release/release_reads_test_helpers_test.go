//go:build all || data_release_reads

package release

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// releaseReadsFakeClient is a releasereads.Client whose calls are plain functions.
type releaseReadsFakeClient struct {
	artifactTypes func(releasereads.GetArtifactTypesArgs) (*[]releaseapi.ArtifactTypeDefinition, error)
	changes       func(releasereads.GetReleaseChangesArgs) (*[]releaseapi.Change, error)
	templates     func(releasereads.ListEnvironmentTemplatesArgs) (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error)
	environments  func(releasereads.GetDefinitionEnvironmentsArgs) (*[]releaseapi.DefinitionEnvironmentReference, error)
}

func (f *releaseReadsFakeClient) GetArtifactTypes(_ context.Context, a releasereads.GetArtifactTypesArgs) (*[]releaseapi.ArtifactTypeDefinition, error) {
	return f.artifactTypes(a)
}

func (f *releaseReadsFakeClient) GetReleaseChanges(_ context.Context, a releasereads.GetReleaseChangesArgs) (*[]releaseapi.Change, error) {
	return f.changes(a)
}

func (f *releaseReadsFakeClient) ListEnvironmentTemplates(_ context.Context, a releasereads.ListEnvironmentTemplatesArgs) (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	return f.templates(a)
}

func (f *releaseReadsFakeClient) GetDefinitionEnvironments(_ context.Context, a releasereads.GetDefinitionEnvironmentsArgs) (*[]releaseapi.DefinitionEnvironmentReference, error) {
	return f.environments(a)
}

// releaseReadsTestConfig builds the config a practitioner's arguments make for a data source.
func releaseReadsTestConfig(t *testing.T, ds datasource.DataSource, input any) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema diagnostics: %v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError(), "%v", schemaResp.Schema.ValidateImplementation(ctx))

	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, input).HasError())
	return tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}
}

// releaseReadsTestRead configures the data source with clients, reads it with a config built from
// input and decodes the state into output (when the read succeeded and output is set).
func releaseReadsTestRead(t *testing.T, ds datasource.DataSource, clients *client.AggregatedClient, input, output any) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	config := releaseReadsTestConfig(t, ds, input)

	var configureResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: clients}, &configureResp)
	require.False(t, configureResp.Diagnostics.HasError(), "configure diagnostics: %v", configureResp.Diagnostics)

	resp := datasource.ReadResponse{
		State: tfsdk.State{Schema: config.Schema, Raw: tftypes.NewValue(config.Schema.Type().TerraformType(ctx), nil)},
	}
	ds.Read(ctx, datasource.ReadRequest{Config: config}, &resp)
	if !resp.Diagnostics.HasError() && output != nil {
		require.False(t, resp.State.Get(ctx, output).HasError())
	}
	return resp
}

// releaseReadsTestValidate runs the config validators and ValidateConfig of a data source over the
// config built from input and reports whether they raised an error.
func releaseReadsTestValidate(t *testing.T, ds datasource.DataSource, input any) bool {
	t.Helper()
	ctx := context.Background()
	config := releaseReadsTestConfig(t, ds, input)
	resp := datasource.ValidateConfigResponse{}
	if v, ok := ds.(datasource.DataSourceWithConfigValidators); ok {
		for _, cv := range v.ConfigValidators(ctx) {
			cv.ValidateDataSource(ctx, datasource.ValidateConfigRequest{Config: config}, &resp)
		}
	}
	if v, ok := ds.(datasource.DataSourceWithValidateConfig); ok {
		v.ValidateConfig(ctx, datasource.ValidateConfigRequest{Config: config}, &resp)
	}
	return resp.Diagnostics.HasError()
}

// releaseReadsTestValidateConfig runs ValidateConfig of a data source over a ready-made config.
func releaseReadsTestValidateConfig(t *testing.T, ds datasource.DataSource, config tfsdk.Config) datasource.ValidateConfigResponse {
	t.Helper()
	resp := datasource.ValidateConfigResponse{}
	v, ok := ds.(datasource.DataSourceWithValidateConfig)
	require.True(t, ok)
	v.ValidateConfig(context.Background(), datasource.ValidateConfigRequest{Config: config}, &resp)
	return resp
}

func releaseReadsPtr[T any](v T) *T { return &v }
