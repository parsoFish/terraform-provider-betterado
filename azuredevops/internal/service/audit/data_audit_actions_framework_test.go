//go:build all || audit

package audit

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/audit"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type auditActionsFakeClient struct {
	actions []audit.AuditActionInfo
	err     error
	gotArgs []audit.GetActionsArgs
}

func (f *auditActionsFakeClient) GetActions(_ context.Context, args audit.GetActionsArgs) (*[]audit.AuditActionInfo, error) {
	f.gotArgs = append(f.gotArgs, args)
	if f.err != nil {
		return nil, f.err
	}
	out := f.actions
	return &out, nil
}

func auditActionsStrPtr(s string) *string { return &s }

func auditActionsCategoryPtr(c audit.AuditActionCategory) *audit.AuditActionCategory { return &c }

// auditActionsRead runs the data source's Read with the given area_name
// (nil leaves it null) against the client.
func auditActionsRead(t *testing.T, c *client.AggregatedClient, areaName *string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewAuditActionsDataSource()
	if c != nil {
		ds.(*AuditActionsDataSource).client = c
	}
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.(tftypes.Object).AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	if areaName != nil {
		vals["area_name"] = tftypes.NewValue(tftypes.String, *areaName)
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func auditActionsFixture() []audit.AuditActionInfo {
	return []audit.AuditActionInfo{
		{ActionId: auditActionsStrPtr("Git.RepositoryRenamed"), Area: auditActionsStrPtr("Git"), Category: auditActionsCategoryPtr(audit.AuditActionCategoryValues.Modify)},
		{ActionId: auditActionsStrPtr("Git.RepositoryCreated"), Area: auditActionsStrPtr("Git"), Category: auditActionsCategoryPtr(audit.AuditActionCategoryValues.Create)},
	}
}

func TestAuditActionsDataSource_ListsActionsOrderedByID(t *testing.T) {
	fake := &auditActionsFakeClient{actions: auditActionsFixture()}
	resp := auditActionsRead(t, &client.AggregatedClient{AuditActionsClient: fake, OrganizationURL: "https://dev.azure.com/contoso", Ctx: context.Background()}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "https://dev.azure.com/contoso/_apis/audit/actions", id)

	var actions []auditActionEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("actions"), &actions).HasError())
	require.Len(t, actions, 2)
	assert.Equal(t, "Git.RepositoryCreated", actions[0].ActionID.ValueString())
	assert.Equal(t, "Git", actions[0].Area.ValueString())
	assert.Equal(t, "create", actions[0].Category.ValueString())
	assert.Equal(t, "Git.RepositoryRenamed", actions[1].ActionID.ValueString())
	assert.Equal(t, "modify", actions[1].Category.ValueString())

	require.Len(t, fake.gotArgs, 1)
	assert.Nil(t, fake.gotArgs[0].AreaName, "no area_name: the whole catalog is requested")
}

func TestAuditActionsDataSource_PassesTheAreaFilter(t *testing.T) {
	fake := &auditActionsFakeClient{actions: auditActionsFixture()}
	resp := auditActionsRead(t, &client.AggregatedClient{AuditActionsClient: fake, OrganizationURL: "https://dev.azure.com/contoso", Ctx: context.Background()}, auditActionsStrPtr("Git"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.gotArgs, 1)
	require.NotNil(t, fake.gotArgs[0].AreaName)
	assert.Equal(t, "Git", *fake.gotArgs[0].AreaName)

	var area string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("area_name"), &area).HasError())
	assert.Equal(t, "Git", area)

	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "https://dev.azure.com/contoso/_apis/audit/actions?areaName=Git", id)
}

func TestAuditActionsDataSource_MissingFieldsBecomeEmptyStrings(t *testing.T) {
	fake := &auditActionsFakeClient{actions: []audit.AuditActionInfo{{ActionId: auditActionsStrPtr("Library.Odd")}}}
	resp := auditActionsRead(t, &client.AggregatedClient{AuditActionsClient: fake, Ctx: context.Background()}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var actions []auditActionEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("actions"), &actions).HasError())
	require.Len(t, actions, 1)
	assert.Equal(t, "Library.Odd", actions[0].ActionID.ValueString())
	assert.Equal(t, "", actions[0].Area.ValueString())
	assert.Equal(t, "", actions[0].Category.ValueString())
}

func TestAuditActionsDataSource_NoActionsIsAnEmptyList(t *testing.T) {
	resp := auditActionsRead(t, &client.AggregatedClient{AuditActionsClient: &auditActionsFakeClient{}, Ctx: context.Background()}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var actions []auditActionEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("actions"), &actions).HasError())
	assert.NotNil(t, actions)
	assert.Empty(t, actions)
}

func TestAuditActionsDataSource_ReturnsTheClientError(t *testing.T) {
	resp := auditActionsRead(t, &client.AggregatedClient{AuditActionsClient: &auditActionsFakeClient{err: errors.New("kaboom")}, Ctx: context.Background()}, auditActionsStrPtr("Nope"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}

func TestAuditActionsDataSource_RejectsABlankAreaName(t *testing.T) {
	ctx := context.Background()
	ds := NewAuditActionsDataSource()
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	attr, ok := sResp.Schema.Attributes["area_name"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, attr.IsOptional())
	assert.False(t, attr.IsComputed())

	for value, wantErr := range map[string]bool{"": true, "Git": false, "git": false} {
		resp := &validator.StringResponse{}
		for _, v := range attr.Validators {
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root("area_name"), ConfigValue: types.StringValue(value)}, resp)
		}
		assert.Equal(t, wantErr, resp.Diagnostics.HasError(), "area_name %q", value)
	}
}

func TestAuditActionsDataSource_NeedsAConfiguredClient(t *testing.T) {
	resp := auditActionsRead(t, nil, nil)
	assert.True(t, resp.Diagnostics.HasError())
}
