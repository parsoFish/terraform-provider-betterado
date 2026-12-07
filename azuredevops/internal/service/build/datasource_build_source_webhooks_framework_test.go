//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestBuildSourceWebhooksDataSource_Metadata(t *testing.T) {
	resp := &datasource.MetadataResponse{}
	NewBuildSourceWebhooksDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	assert.Equal(t, "betterado_build_source_webhooks", resp.TypeName)
}

func TestBuildSourceWebhooksDataSource_Schema(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewBuildSourceWebhooksDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	attrs := resp.Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	assert.True(t, attrs["provider_name"].IsRequired())
	assert.True(t, attrs["service_endpoint_id"].IsOptional())
	assert.True(t, attrs["repository"].IsOptional())
	assert.True(t, attrs["webhooks"].IsComputed())
}

func TestBuildSourceWebhooksDataSource_ServiceEndpointIDMustBeUUID(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewBuildSourceWebhooksDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	validators := resp.Schema.Attributes["service_endpoint_id"].(interface {
		StringValidators() []validator.String
	}).StringValidators()
	require.NotEmpty(t, validators)

	check := func(v string) bool {
		for _, val := range validators {
			r := &validator.StringResponse{}
			val.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, r)
			if r.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, check(uuid.NewString()))
	assert.False(t, check("not-a-uuid"))
	assert.False(t, check(""))
}

func TestBuildSourceWebhooksDataSource_ReadListsWebhooks(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)

	endpoint := uuid.New()
	ci, pr := build.DefinitionTriggerTypeValues.ContinuousIntegration, build.DefinitionTriggerTypeValues.PullRequest
	bc.EXPECT().ListWebhooks(gomock.Any(), build.ListWebhooksArgs{
		Project:           converter.String("proj-1"),
		ProviderName:      converter.String("github"),
		ServiceEndpointId: &endpoint,
		Repository:        converter.String("contoso/web"),
	}).Return(&[]build.RepositoryWebhook{
		{Name: converter.String("contoso/web"), Types: &[]build.DefinitionTriggerType{ci, pr}, Url: converter.String("https://github.com/contoso/web")},
		{Name: converter.String("bare")},
	}, nil)

	ds := NewBuildSourceWebhooksDataSource().(*BuildSourceWebhooksDataSource)
	ds.client = &client.AggregatedClient{BuildClient: bc, Ctx: context.Background()}
	resp := buildListDSTestRead(t, ds, map[string]tftypes.Value{
		"project_id":          buildListDSTestString("proj-1"),
		"provider_name":       buildListDSTestString("github"),
		"service_endpoint_id": buildListDSTestString(endpoint.String()),
		"repository":          buildListDSTestString("contoso/web"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model buildSourceWebhooksDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotEmpty(t, model.ID.ValueString())
	require.Len(t, model.Webhooks, 2)
	assert.Equal(t, "contoso/web", model.Webhooks[0].Name.ValueString())
	assert.Equal(t, "https://github.com/contoso/web", model.Webhooks[0].URL.ValueString())
	require.Len(t, model.Webhooks[0].Types, 2)
	assert.Equal(t, "continuousIntegration", model.Webhooks[0].Types[0].ValueString())
	assert.Equal(t, "pullRequest", model.Webhooks[0].Types[1].ValueString())
	assert.Equal(t, "bare", model.Webhooks[1].Name.ValueString())
	assert.True(t, model.Webhooks[1].URL.IsNull())
	assert.Empty(t, model.Webhooks[1].Types)
}

func TestBuildSourceWebhooksDataSource_ReadWithoutOptionalArguments(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	bc.EXPECT().ListWebhooks(gomock.Any(), build.ListWebhooksArgs{
		Project:      converter.String("p"),
		ProviderName: converter.String("TfsGit"),
	}).Return(&[]build.RepositoryWebhook{}, nil)

	ds := NewBuildSourceWebhooksDataSource().(*BuildSourceWebhooksDataSource)
	ds.client = &client.AggregatedClient{BuildClient: bc, Ctx: context.Background()}
	resp := buildListDSTestRead(t, ds, map[string]tftypes.Value{
		"project_id":    buildListDSTestString("p"),
		"provider_name": buildListDSTestString("TfsGit"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model buildSourceWebhooksDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.Webhooks, "no webhooks is an empty list, not null")
	assert.Empty(t, model.Webhooks)
}

func TestBuildSourceWebhooksDataSource_ReadError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	bc.EXPECT().ListWebhooks(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	ds := NewBuildSourceWebhooksDataSource().(*BuildSourceWebhooksDataSource)
	ds.client = &client.AggregatedClient{BuildClient: bc, Ctx: context.Background()}
	resp := buildListDSTestRead(t, ds, map[string]tftypes.Value{
		"project_id":    buildListDSTestString("p"),
		"provider_name": buildListDSTestString("github"),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
