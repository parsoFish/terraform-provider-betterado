//go:build all || data_release_definition_environment_template

package release

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func releaseEnvTemplateDataRead(t *testing.T, fake *releaseEnvTemplateFake, cfg releaseEnvTemplateDataModel) datasource.ReadResponse {
	t.Helper()
	ds := &releaseEnvTemplateDataSource{client: &client.AggregatedClient{Ctx: context.Background(), ReleaseEnvTemplateClient: fake}}
	var schemaResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())

	raw := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: schemaResp.Schema, Raw: raw}
	require.False(t, st.Set(context.Background(), &cfg).HasError())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}}, &resp)
	return resp
}

func releaseEnvTemplateDataConfig(id, name string) releaseEnvTemplateDataModel {
	cfg := releaseEnvTemplateDataModel{
		ProjectID:   types.StringValue("proj-1"),
		ID:          types.StringNull(),
		Name:        types.StringNull(),
		Description: types.StringNull(),
		Category:    types.StringNull(),
		IconTaskID:  types.StringNull(),
		IconURI:     types.StringNull(),
		CanDelete:   types.BoolNull(),
		IsDeleted:   types.BoolNull(),
	}
	if id != "" {
		cfg.ID = types.StringValue(id)
	}
	if name != "" {
		cfg.Name = types.StringValue(name)
	}
	return cfg
}

func TestReleaseEnvTemplateDataSource_ByID(t *testing.T) {
	id := uuid.New()
	fake := &releaseEnvTemplateFake{get: func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		return releaseEnvTemplateServerReply(id, &releaseapi.ReleaseDefinitionEnvironmentTemplate{
			Name: converter.String("Empty job"), Description: converter.String("d"), Category: converter.String("Empty"),
		}), nil
	}}
	resp := releaseEnvTemplateDataRead(t, fake, releaseEnvTemplateDataConfig(id.String(), ""))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseEnvTemplateDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.Equal(t, "Empty job", got.Name.ValueString())
	assert.Equal(t, "Empty", got.Category.ValueString())
	assert.Equal(t, "497d490f-eea7-4f2b-ab94-48d9c1acdcb1", got.IconTaskID.ValueString())
	assert.True(t, got.CanDelete.ValueBool())
	assert.False(t, got.IsDeleted.ValueBool())
	assert.Equal(t, 1, fake.getCalls)
}

func TestReleaseEnvTemplateDataSource_ByIDNotFound(t *testing.T) {
	fake := &releaseEnvTemplateFake{get: func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		return nil, releaseEnvTemplateNotFound()
	}}
	resp := releaseEnvTemplateDataRead(t, fake, releaseEnvTemplateDataConfig(uuid.NewString(), ""))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not found")

	resp = releaseEnvTemplateDataRead(t, fake, releaseEnvTemplateDataConfig("not-a-uuid", ""))
	require.True(t, resp.Diagnostics.HasError())
}

func TestReleaseEnvTemplateDataSource_ByName(t *testing.T) {
	want := uuid.New()
	deleted := true
	fake := &releaseEnvTemplateFake{list: func() (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		return &[]releaseapi.ReleaseDefinitionEnvironmentTemplate{
			{Id: releaseEnvTemplateNewID(), Name: converter.String("other")},
			{Id: releaseEnvTemplateNewID(), Name: converter.String("wanted"), IsDeleted: &deleted},
			{Id: &want, Name: converter.String("wanted"), Category: converter.String("Deployment")},
		}, nil
	}}
	resp := releaseEnvTemplateDataRead(t, fake, releaseEnvTemplateDataConfig("", "wanted"))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got releaseEnvTemplateDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, want.String(), got.ID.ValueString())
	assert.Equal(t, "Deployment", got.Category.ValueString())
}

func TestReleaseEnvTemplateDataSource_ByNameMissingOrAmbiguous(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	fake := &releaseEnvTemplateFake{list: func() (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		return &[]releaseapi.ReleaseDefinitionEnvironmentTemplate{
			{Id: &a, Name: converter.String("twin")}, {Id: &b, Name: converter.String("twin")},
		}, nil
	}}
	resp := releaseEnvTemplateDataRead(t, fake, releaseEnvTemplateDataConfig("", "absent"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no release environment template named")

	resp = releaseEnvTemplateDataRead(t, fake, releaseEnvTemplateDataConfig("", "twin"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "look it up by id")

	fake.list = func() (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error) { return nil, errors.New("boom") }
	resp = releaseEnvTemplateDataRead(t, fake, releaseEnvTemplateDataConfig("", "twin"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func releaseEnvTemplateNewID() *uuid.UUID {
	id := uuid.New()
	return &id
}
