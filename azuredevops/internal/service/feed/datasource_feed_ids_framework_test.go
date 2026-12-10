//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func feedIdsTestDataSource(fake *feedPackageFakeClient) *feedIdsDataSource {
	return &feedIdsDataSource{client: &client.AggregatedClient{FeedPackagesClient: fake, Ctx: context.Background()}}
}

func TestUnitFeedIds_Read_ListsFeedsOrderedByName(t *testing.T) {
	idA, idB, idC := uuid.MustParse(feedPackageTestFeedID), uuid.MustParse(feedPackageTestPackageID), uuid.MustParse(feedPackageTestProjectID)
	fake := &feedPackageFakeClient{feedIDs: []feedapi.FeedIdsResult{
		{Id: &idB, Name: converter.String("zeta"), ProjectId: &idC, ProjectName: converter.String("proj")},
		{Id: &idA, Name: converter.String("alpha")},
	}}
	resp := feedPackageReadDataSource(t, feedIdsTestDataSource(fake), nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model feedIdsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "organization", model.ID.ValueString())
	assert.Equal(t, []string{"", ""}, fake.feedIDsArgs, "no project: the organisation route, read until two reads agree")

	var entries []feedIdsEntryModel
	require.False(t, model.Feeds.ElementsAs(context.Background(), &entries, false).HasError())
	require.Len(t, entries, 2)
	assert.Equal(t, "alpha", entries[0].Name.ValueString())
	assert.Equal(t, feedPackageTestFeedID, entries[0].ID.ValueString())
	assert.True(t, entries[0].ProjectID.IsNull(), "an organisation feed has no project")
	assert.True(t, entries[0].ProjectName.IsNull())
	assert.Equal(t, "zeta", entries[1].Name.ValueString())
	assert.Equal(t, feedPackageTestProjectID, entries[1].ProjectID.ValueString())
	assert.Equal(t, "proj", entries[1].ProjectName.ValueString())
}

func TestUnitFeedIds_Read_ProjectScopeIsPassedAndBecomesTheID(t *testing.T) {
	fake := &feedPackageFakeClient{}
	resp := feedPackageReadDataSource(t, feedIdsTestDataSource(fake), map[string]any{"project_id": feedPackageTestProjectID})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model feedIdsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, feedPackageTestProjectID, model.ID.ValueString())
	assert.Equal(t, []string{feedPackageTestProjectID, feedPackageTestProjectID}, fake.feedIDsArgs)
	assert.Equal(t, 0, len(model.Feeds.Elements()), "no feeds is an empty list, not null")
	assert.False(t, model.Feeds.IsNull())
}

func TestUnitFeedIds_Read_ReportsServiceErrors(t *testing.T) {
	fake := &feedPackageFakeClient{feedIDsErr: errors.New("boom")}
	resp := feedPackageReadDataSource(t, feedIdsTestDataSource(fake), nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitFeedIds_Read_WithoutAClientIsAnError(t *testing.T) {
	resp := feedPackageReadDataSource(t, &feedIdsDataSource{}, nil)
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitFeedIds_Schema_ProjectIDMustBeAUUID(t *testing.T) {
	var resp datasource.SchemaResponse
	NewFeedIdsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	attr := resp.Schema.Attributes["project_id"]
	require.True(t, attr.IsOptional())
	str, ok := attr.(dsschema.StringAttribute)
	require.True(t, ok)
	validators := str.Validators
	assert.False(t, feedPackageRejects(validators, feedPackageTestProjectID))
	assert.True(t, feedPackageRejects(validators, "not-a-uuid"))
	assert.True(t, resp.Schema.Attributes["feeds"].IsComputed())
}

func feedPackageRejects(validators []validator.String, value string) bool {
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return true
		}
	}
	return false
}
