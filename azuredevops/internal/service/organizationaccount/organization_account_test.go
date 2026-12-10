//go:build all || organizationaccount

package organizationaccount

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	sdk "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationaccount"
)

const (
	organizationAccountTestID   = "11111111-2222-3333-4444-555555555555"
	organizationAccountTestName = "contoso"
)

// organizationAccountFake is a hand-written fake of the Organizations/Me client.
type organizationAccountFake struct {
	org   *sdk.Organization
	err   error
	calls []string
}

func (f *organizationAccountFake) GetOrganizationMe(_ context.Context, name string) (*sdk.Organization, error) {
	f.calls = append(f.calls, name)
	return f.org, f.err
}

func organizationAccountTestOrg() *sdk.Organization {
	return &sdk.Organization{
		Id:                 converter.String(organizationAccountTestID),
		Name:               converter.String(organizationAccountTestName),
		Type:               converter.String("Organization"),
		Status:             converter.String("Enabled"),
		PreferredRegion:    converter.String("CUS"),
		PreferredGeography: converter.String("US"),
		Collections: &[]sdk.Collection{
			{
				Id:   converter.String("66666666-7777-8888-9999-000000000000"),
				Name: converter.String(organizationAccountTestName),
				Data: map[string]interface{}{"k": "v", "n": 3},
			},
		},
		DateCreated: converter.String("2020-01-02T03:04:05.678Z"),
		LastUpdated: converter.String("2021-01-02T03:04:05.678Z"),
		Properties:  map[string]interface{}{"a": "b", "flag": true},
	}
}

func organizationAccountTestClient(f *organizationAccountFake) *client.AggregatedClient {
	return &client.AggregatedClient{
		OrganizationURL:           "https://dev.azure.com/" + organizationAccountTestName,
		OrganizationAccountClient: f,
	}
}

func organizationAccountResourceUnderTest(t *testing.T, f *organizationAccountFake) (*organizationAccountResource, resource.SchemaResponse) {
	t.Helper()
	r := &organizationAccountResource{client: organizationAccountTestClient(f)}
	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	return r, schemaResp
}

func organizationAccountPlanWithName(t *testing.T, schemaResp resource.SchemaResponse, name types.String) tfsdk.Plan {
	t.Helper()
	ctx := context.Background()
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	empty, diags := organizationAccountFlatten(&sdk.Organization{})
	require.False(t, diags.HasError(), "%v", diags)
	empty.Name = name
	require.False(t, plan.Set(ctx, &empty).HasError())
	return plan
}

func organizationAccountEmptyState(schemaResp resource.SchemaResponse) tfsdk.State {
	ctx := context.Background()
	return tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
}

func TestOrganizationAccountOrgName(t *testing.T) {
	for in, want := range map[string]string{
		"https://dev.azure.com/contoso":     "contoso",
		"https://dev.azure.com/contoso/":    "contoso",
		"https://dev.azure.com/contoso/x":   "contoso",
		"https://Contoso.visualstudio.com/": "contoso",
	} {
		got, err := organizationAccountOrgName(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "https://dev.azure.com", "https://dev.azure.com/"} {
		_, err := organizationAccountOrgName(in)
		assert.Error(t, err, in)
	}
}

func TestOrganizationAccountFlatten(t *testing.T) {
	model, diags := organizationAccountFlatten(organizationAccountTestOrg())
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, organizationAccountTestID, model.ID.ValueString())
	assert.Equal(t, organizationAccountTestName, model.Name.ValueString())
	assert.Equal(t, "Organization", model.Type.ValueString())
	assert.Equal(t, "Enabled", model.Status.ValueString())
	assert.Equal(t, "CUS", model.PreferredRegion.ValueString())
	assert.Equal(t, "US", model.PreferredGeography.ValueString())
	assert.Equal(t, "2020-01-02T03:04:05.678Z", model.DateCreated.ValueString())
	assert.Equal(t, "2021-01-02T03:04:05.678Z", model.LastUpdated.ValueString())

	props := model.Properties.Elements()
	assert.Equal(t, types.StringValue("b"), props["a"])
	assert.Equal(t, types.StringValue("true"), props["flag"], "a non-string value is held as its JSON text")

	require.Len(t, model.Collections.Elements(), 1)
	col := model.Collections.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("66666666-7777-8888-9999-000000000000"), col["id"])
	assert.Equal(t, types.StringValue(organizationAccountTestName), col["name"])
	data := col["data"].(types.Map).Elements()
	assert.Equal(t, types.StringValue("v"), data["k"])
	assert.Equal(t, types.StringValue("3"), data["n"])
}

func TestOrganizationAccountFlatten_Sparse(t *testing.T) {
	model, diags := organizationAccountFlatten(&sdk.Organization{Id: converter.String(organizationAccountTestID)})
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, model.Name.IsNull())
	assert.False(t, model.Collections.IsNull())
	assert.Empty(t, model.Collections.Elements())
	assert.False(t, model.Properties.IsNull())
	assert.Empty(t, model.Properties.Elements())
}

func TestOrganizationAccountRead_Errors(t *testing.T) {
	ctx := context.Background()

	_, err := organizationAccountRead(ctx, nil)
	assert.Error(t, err)

	_, err = organizationAccountRead(ctx, &client.AggregatedClient{OrganizationURL: "https://dev.azure.com/contoso"})
	assert.Error(t, err, "no client")

	f := &organizationAccountFake{err: errors.New("boom")}
	_, err = organizationAccountRead(ctx, organizationAccountTestClient(f))
	assert.ErrorContains(t, err, "boom")
	assert.Equal(t, []string{organizationAccountTestName}, f.calls)

	f = &organizationAccountFake{org: &sdk.Organization{}}
	_, err = organizationAccountRead(ctx, organizationAccountTestClient(f))
	assert.ErrorContains(t, err, "no id")
}

func TestOrganizationAccountDataSource_Read(t *testing.T) {
	ctx := context.Background()
	d := &organizationAccountDataSource{}
	var meta datasource.MetadataResponse
	d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_organization", meta.TypeName)

	var schemaResp datasource.SchemaResponse
	d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	for name, a := range schemaResp.Schema.Attributes {
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsRequired(), name)
	}

	var cfgResp datasource.ConfigureResponse
	d.Configure(ctx, datasource.ConfigureRequest{ProviderData: "wrong"}, &cfgResp)
	assert.True(t, cfgResp.Diagnostics.HasError())
	d.Configure(ctx, datasource.ConfigureRequest{ProviderData: organizationAccountTestClient(&organizationAccountFake{org: organizationAccountTestOrg()})}, &cfgResp)

	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	resp := &datasource.ReadResponse{State: state}
	d.Read(ctx, datasource.ReadRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got organizationAccountModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, organizationAccountTestID, got.ID.ValueString())

	failing := &organizationAccountDataSource{client: organizationAccountTestClient(&organizationAccountFake{err: errors.New("denied")})}
	resp = &datasource.ReadResponse{State: state}
	failing.Read(ctx, datasource.ReadRequest{}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestOrganizationAccountResource_SchemaShape(t *testing.T) {
	_, schemaResp := organizationAccountResourceUnderTest(t, &organizationAccountFake{})
	attrs := schemaResp.Schema.Attributes
	assert.True(t, attrs["name"].IsOptional())
	assert.True(t, attrs["name"].IsComputed())
	for _, name := range []string{"id", "type", "status", "preferred_region", "preferred_geography", "collections", "date_created", "last_updated", "properties"} {
		assert.True(t, attrs[name].IsComputed(), name)
		assert.False(t, attrs[name].IsOptional(), name)
	}
}

func TestOrganizationAccountResource_CreateAdoptsTheOrganization(t *testing.T) {
	ctx := context.Background()
	f := &organizationAccountFake{org: organizationAccountTestOrg()}
	r, schemaResp := organizationAccountResourceUnderTest(t, f)

	for _, name := range []types.String{types.StringUnknown(), types.StringNull(), types.StringValue(organizationAccountTestName)} {
		resp := &resource.CreateResponse{State: organizationAccountEmptyState(schemaResp)}
		r.Create(ctx, resource.CreateRequest{Plan: organizationAccountPlanWithName(t, schemaResp, name)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got organizationAccountModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, organizationAccountTestID, got.ID.ValueString())
		assert.Equal(t, organizationAccountTestName, got.Name.ValueString())
	}
}

func TestOrganizationAccountResource_CreateRefusesAnotherName(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := organizationAccountResourceUnderTest(t, &organizationAccountFake{org: organizationAccountTestOrg()})
	resp := &resource.CreateResponse{State: organizationAccountEmptyState(schemaResp)}
	r.Create(ctx, resource.CreateRequest{Plan: organizationAccountPlanWithName(t, schemaResp, types.StringValue("fabrikam"))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "cannot create or rename")
	assert.True(t, resp.State.Raw.IsNull(), "no state is stored for a refused name")
}

func TestOrganizationAccountResource_CreateReportsReadFailure(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := organizationAccountResourceUnderTest(t, &organizationAccountFake{err: errors.New("denied")})
	resp := &resource.CreateResponse{State: organizationAccountEmptyState(schemaResp)}
	r.Create(ctx, resource.CreateRequest{Plan: organizationAccountPlanWithName(t, schemaResp, types.StringUnknown())}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func organizationAccountStateWithID(t *testing.T, schemaResp resource.SchemaResponse, id string) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	st := organizationAccountEmptyState(schemaResp)
	model, diags := organizationAccountFlatten(&sdk.Organization{Id: converter.String(id)})
	require.False(t, diags.HasError())
	require.False(t, st.Set(ctx, &model).HasError())
	return st
}

func TestOrganizationAccountResource_ReadRefreshes(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := organizationAccountResourceUnderTest(t, &organizationAccountFake{org: organizationAccountTestOrg()})
	resp := &resource.ReadResponse{State: organizationAccountStateWithID(t, schemaResp, organizationAccountTestID)}
	r.Read(ctx, resource.ReadRequest{State: resp.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got organizationAccountModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, organizationAccountTestName, got.Name.ValueString(), "import fills every attribute from the id alone")
	assert.Equal(t, "CUS", got.PreferredRegion.ValueString())
}

func TestOrganizationAccountResource_ReadOfAnotherOrganizationRemovesIt(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := organizationAccountResourceUnderTest(t, &organizationAccountFake{org: organizationAccountTestOrg()})
	st := organizationAccountStateWithID(t, schemaResp, "99999999-0000-0000-0000-000000000000")
	resp := &resource.ReadResponse{State: st}
	r.Read(ctx, resource.ReadRequest{State: st}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "an id that is not the credentials' organization is not importable")
}

func TestOrganizationAccountResource_ReadNotFoundRemovesIt(t *testing.T) {
	ctx := context.Background()
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	r, schemaResp := organizationAccountResourceUnderTest(t, &organizationAccountFake{err: notFound})
	st := organizationAccountStateWithID(t, schemaResp, organizationAccountTestID)
	resp := &resource.ReadResponse{State: st}
	r.Read(ctx, resource.ReadRequest{State: st}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestOrganizationAccountResource_ReadOtherErrorsAreReported(t *testing.T) {
	ctx := context.Background()
	forbidden := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusForbidden)}
	r, schemaResp := organizationAccountResourceUnderTest(t, &organizationAccountFake{err: forbidden})
	st := organizationAccountStateWithID(t, schemaResp, organizationAccountTestID)
	resp := &resource.ReadResponse{State: st}
	r.Read(ctx, resource.ReadRequest{State: st}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "the state is kept on a failed read")
}

func TestOrganizationAccountResource_DeleteTouchesNothing(t *testing.T) {
	f := &organizationAccountFake{org: organizationAccountTestOrg()}
	r, _ := organizationAccountResourceUnderTest(t, f)
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Empty(t, f.calls, "delete sends no request")
}
