//go:build all || location

package location

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// connectionDataFakeClient answers GetConnectionData only; every other method
// of location.Client panics through the embedded nil interface.
type connectionDataFakeClient struct {
	location.Client
	got  location.GetConnectionDataArgs
	data *location.ConnectionData
	err  error
}

func (f *connectionDataFakeClient) GetConnectionData(_ context.Context, args location.GetConnectionDataArgs) (*location.ConnectionData, error) {
	f.got = args
	return f.data, f.err
}

func connectionDataSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	NewConnectionDataDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

// connectionDataRead runs Read against the fake with the given config values
// (everything not named is null) and returns the response.
func connectionDataRead(t *testing.T, fake *connectionDataFakeClient, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	sch := connectionDataSchema(t).Schema
	objType, ok := sch.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for k, v := range cfg {
		vals[k] = v
	}
	ds := NewConnectionDataDataSource().(*ConnectionDataDataSource)
	ds.client = &client.AggregatedClient{LocationClient: fake}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, vals)}}, resp)
	return resp
}

func connectionDataFixture() *location.ConnectionData {
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	inst := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	dep := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	owner := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	master := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	dt := webapi.DeploymentFlagsValues.Hosted
	access := time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)
	return &location.ConnectionData{
		AuthenticatedUser: &identity.Identity{
			Id:                &id,
			Descriptor:        connectionDataStr("aad.example"),
			CustomDisplayName: connectionDataStr("Contoso Reader"),
			IsActive:          connectionDataBool(true),
			IsContainer:       connectionDataBool(false),
			MasterId:          &master,
			MemberIds:         &[]uuid.UUID{owner},
			MemberOf:          &[]string{"vssgp.one", "vssgp.two"},
			Members:           &[]string{},
			MetaTypeId:        connectionDataInt(7),
			Properties: map[string]interface{}{
				"Account": map[string]interface{}{"$type": "System.String", "$value": "reader@example.invalid"},
			},
			ProviderDisplayName: connectionDataStr("Contoso Reader"),
			ResourceVersion:     connectionDataInt(2),
			SocialDescriptor:    connectionDataStr("svc.example"),
			SubjectDescriptor:   connectionDataStr("aad.subject"),
			UniqueUserId:        connectionDataInt(9),
		},
		AuthorizedUser: &identity.Identity{Id: &id, IsActive: connectionDataBool(true), ProviderDisplayName: connectionDataStr("Contoso Reader")},
		InstanceId:     &inst,
		DeploymentId:   &dep,
		DeploymentType: &dt,
		LastUserAccess: &azuredevops.Time{Time: access},
		LocationServiceData: &location.LocationServiceData{
			DefaultAccessMappingMoniker: connectionDataStr("PublicAccessMapping"),
			LastChangeId64:              &connectionDataChangeID,
			ServiceOwner:                &owner,
			ServiceDefinitions: &[]location.ServiceDefinition{
				{
					ServiceType: connectionDataStr("Contoso"),
					Identifier:  &id,
					DisplayName: connectionDataStr("Contoso Service"),
				},
			},
			AccessMappings: &[]location.AccessMapping{
				{
					AccessPoint:      connectionDataStr("https://example.invalid/Fabrikam/"),
					DisplayName:      connectionDataStr("Public Access Mapping"),
					Moniker:          connectionDataStr("PublicAccessMapping"),
					ServiceOwner:     &owner,
					VirtualDirectory: connectionDataStr(""),
				},
			},
		},
	}
}

var connectionDataChangeID = uint64(9007199254740993)

func connectionDataStr(s string) *string { return &s }
func connectionDataBool(b bool) *bool    { return &b }
func connectionDataInt(i int) *int       { return &i }

func connectionDataValidateString(t *testing.T, a dsschema.Attribute, v string) diag.Diagnostics {
	t.Helper()
	sa, ok := a.(dsschema.StringAttribute)
	require.True(t, ok)
	var diags diag.Diagnostics
	for _, val := range sa.Validators {
		resp := &validator.StringResponse{}
		val.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("connect_options"), ConfigValue: types.StringValue(v)}, resp)
		diags.Append(resp.Diagnostics...)
	}
	return diags
}

func connectionDataValidateInt64(t *testing.T, a dsschema.Attribute, v int64) diag.Diagnostics {
	t.Helper()
	ia, ok := a.(dsschema.Int64Attribute)
	require.True(t, ok)
	var diags diag.Diagnostics
	for _, val := range ia.Validators {
		resp := &validator.Int64Response{}
		val.ValidateInt64(context.Background(), validator.Int64Request{Path: path.Root("last_change_id64"), ConfigValue: types.Int64Value(v)}, resp)
		diags.Append(resp.Diagnostics...)
	}
	return diags
}

func TestConnectionDataSchema_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewConnectionDataDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	require.Equal(t, "betterado_connection_data", resp.TypeName)
}

func TestConnectionDataSchema_Attributes(t *testing.T) {
	attrs := connectionDataSchema(t).Schema.Attributes
	for _, name := range []string{"connect_options", "last_change_id64"} {
		require.Contains(t, attrs, name)
		require.True(t, attrs[name].IsOptional(), name)
		require.False(t, attrs[name].IsComputed(), name)
	}
	for _, name := range []string{
		"id", "instance_id", "deployment_id", "deployment_type", "last_user_access",
		"web_application_relative_directory", "authenticated_user", "authorized_user", "location_service_data",
	} {
		require.Contains(t, attrs, name)
		require.True(t, attrs[name].IsComputed(), name)
		require.False(t, attrs[name].IsOptional(), name)
	}
}

func TestConnectionDataSchema_ConnectOptionsValidator(t *testing.T) {
	attr := connectionDataSchema(t).Schema.Attributes["connect_options"]
	validate := func(v string) diag.Diagnostics {
		return connectionDataValidateString(t, attr, v)
	}
	for _, ok := range []string{"None", "IncludeServices", "IncludeLastUserAccess", "IncludeInheritedDefinitionsOnly", "IncludeNonInheritedDefinitionsOnly"} {
		require.False(t, validate(ok).HasError(), ok)
	}
	for _, bad := range []string{"", "includeservices", "All", "Services"} {
		require.True(t, validate(bad).HasError(), bad)
	}
}

func TestConnectionDataSchema_LastChangeIDValidator(t *testing.T) {
	attr := connectionDataSchema(t).Schema.Attributes["last_change_id64"]
	require.False(t, connectionDataValidateInt64(t, attr, 0).HasError())
	require.False(t, connectionDataValidateInt64(t, attr, 9007199254740991).HasError())
	require.True(t, connectionDataValidateInt64(t, attr, -1).HasError())
}

func TestConnectionDataRead_MapsEveryField(t *testing.T) {
	fake := &connectionDataFakeClient{data: connectionDataFixture()}
	resp := connectionDataRead(t, fake, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model connectionDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Equal(t, "22222222-2222-2222-2222-222222222222", model.ID.ValueString())
	require.Equal(t, "22222222-2222-2222-2222-222222222222", model.InstanceID.ValueString())
	require.Equal(t, "33333333-3333-3333-3333-333333333333", model.DeploymentID.ValueString())
	require.Equal(t, "hosted", model.DeploymentType.ValueString())
	require.Equal(t, "2026-12-01T10:30:00Z", model.LastUserAccess.ValueString())
	require.True(t, model.WebApplicationRelativeDirectory.IsNull(), "an omitted directory is null")

	user := model.AuthenticatedUser.Attributes()
	require.Equal(t, `"11111111-1111-1111-1111-111111111111"`, user["id"].String())
	require.Equal(t, `"aad.example"`, user["descriptor"].String())
	require.Equal(t, `"Contoso Reader"`, user["custom_display_name"].String())
	require.Equal(t, "true", user["is_active"].String())
	require.Equal(t, "false", user["is_container"].String())
	require.Equal(t, `"55555555-5555-5555-5555-555555555555"`, user["master_id"].String())
	require.Equal(t, `["44444444-4444-4444-4444-444444444444"]`, user["member_ids"].String())
	require.Equal(t, `["vssgp.one","vssgp.two"]`, user["member_of"].String())
	require.Equal(t, `[]`, user["members"].String(), "an empty list stays an empty list")
	require.Equal(t, "7", user["meta_type_id"].String())

	authorized := model.AuthorizedUser.Attributes()
	require.Equal(t, `"11111111-1111-1111-1111-111111111111"`, authorized["id"].String())
	require.Equal(t, "<null>", authorized["is_container"].String())
	require.Equal(t, "<null>", authorized["member_of"].String(), "an omitted list is null, not empty")

	mappings := model.LocationServiceData.Attributes()["access_mappings"].(types.List).Elements()
	require.Len(t, mappings, 1)
	m := mappings[0].(types.Object).Attributes()
	require.Equal(t, `"https://example.invalid/Fabrikam/"`, m["access_point"].String())
	require.Equal(t, `"Public Access Mapping"`, m["display_name"].String())
	require.Equal(t, `"PublicAccessMapping"`, m["moniker"].String())
	require.Equal(t, `"44444444-4444-4444-4444-444444444444"`, m["service_owner"].String())
	require.Equal(t, `""`, m["virtual_directory"].String())
}

func TestConnectionDataRead_OmittedOptionalsAreNull(t *testing.T) {
	inst := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	fake := &connectionDataFakeClient{data: &location.ConnectionData{InstanceId: &inst, LocationServiceData: &location.LocationServiceData{}}}
	resp := connectionDataRead(t, fake, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model connectionDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.True(t, model.LastUserAccess.IsNull())
	require.True(t, model.DeploymentType.IsNull())
	require.True(t, model.DeploymentID.IsNull())
	require.True(t, model.AuthenticatedUser.IsNull())
	require.True(t, model.AuthorizedUser.IsNull())
	require.True(t, model.LocationServiceData.Attributes()["access_mappings"].IsNull(), "no IncludeServices: access mappings are null")
}

func TestConnectionDataRead_SendsInputsToTheService(t *testing.T) {
	fake := &connectionDataFakeClient{data: connectionDataFixture()}
	resp := connectionDataRead(t, fake, map[string]tftypes.Value{
		"connect_options":  tftypes.NewValue(tftypes.String, "IncludeServices"),
		"last_change_id64": tftypes.NewValue(tftypes.Number, 42),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, fake.got.ConnectOptions)
	require.Equal(t, webapi.ConnectOptions("IncludeServices"), *fake.got.ConnectOptions)
	require.NotNil(t, fake.got.LastChangeId64)
	require.Equal(t, uint64(42), *fake.got.LastChangeId64)

	var model connectionDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Equal(t, "IncludeServices", model.ConnectOptions.ValueString(), "the inputs are echoed into state")
	require.Equal(t, int64(42), model.LastChangeID64.ValueInt64())
}

func TestConnectionDataRead_UnsetInputsAreNotSent(t *testing.T) {
	fake := &connectionDataFakeClient{data: connectionDataFixture()}
	resp := connectionDataRead(t, fake, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Nil(t, fake.got.ConnectOptions)
	require.Nil(t, fake.got.LastChangeId64)
}

func TestConnectionDataRead_ServiceErrorIsReturned(t *testing.T) {
	fake := &connectionDataFakeClient{err: errors.New("boom")}
	resp := connectionDataRead(t, fake, nil)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestConnectionDataRead_EmptyResponseIsAnError(t *testing.T) {
	resp := connectionDataRead(t, &connectionDataFakeClient{}, nil)
	require.True(t, resp.Diagnostics.HasError())
}

func TestConnectionDataRead_MapsIdentityExtras(t *testing.T) {
	resp := connectionDataRead(t, &connectionDataFakeClient{data: connectionDataFixture()}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model connectionDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())

	user := model.AuthenticatedUser.Attributes()
	require.Equal(t, `{"Account":"reader@example.invalid"}`, user["properties"].String(), "the $value wrapper is unwrapped")
	require.Equal(t, `"Contoso Reader"`, user["provider_display_name"].String())
	require.Equal(t, "2", user["resource_version"].String())
	require.Equal(t, `"svc.example"`, user["social_descriptor"].String())
	require.Equal(t, `"aad.subject"`, user["subject_descriptor"].String())
	require.Equal(t, "9", user["unique_user_id"].String())

	authorized := model.AuthorizedUser.Attributes()
	require.Equal(t, `"Contoso Reader"`, authorized["provider_display_name"].String())
	for _, name := range []string{"properties", "resource_version", "social_descriptor", "subject_descriptor", "unique_user_id"} {
		require.True(t, authorized[name].IsNull(), "%s omitted by the service is null", name)
	}
}

func TestConnectionDataRead_MapsLocationExtras(t *testing.T) {
	resp := connectionDataRead(t, &connectionDataFakeClient{data: connectionDataFixture()}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model connectionDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())

	loc := model.LocationServiceData.Attributes()
	require.Equal(t, `"PublicAccessMapping"`, loc["default_access_mapping_moniker"].String())
	require.Equal(t, "9007199254740993", loc["last_change_id64"].String(), "a 64-bit id keeps every digit")
	require.Equal(t, `"44444444-4444-4444-4444-444444444444"`, loc["service_owner"].String())
	defs := loc["service_definitions"].(types.List).Elements()
	require.Len(t, defs, 1)
	def := defs[0].(types.Object).Attributes()
	require.Equal(t, `"Contoso/11111111-1111-1111-1111-111111111111"`, def["id"].String())
	require.Equal(t, `"Contoso Service"`, def["display_name"].String())
}

func TestConnectionDataRead_OmittedLocationExtrasAreNull(t *testing.T) {
	inst := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	fake := &connectionDataFakeClient{data: &location.ConnectionData{InstanceId: &inst, LocationServiceData: &location.LocationServiceData{}}}
	resp := connectionDataRead(t, fake, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model connectionDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	loc := model.LocationServiceData.Attributes()
	for _, name := range []string{"default_access_mapping_moniker", "last_change_id64", "service_owner", "service_definitions"} {
		require.True(t, loc[name].IsNull(), name)
	}
}

func TestConnectionDataRead_IdentityPropertiesThatAreNotAStringBagStayText(t *testing.T) {
	data := connectionDataFixture()
	data.AuthenticatedUser.Properties = map[string]interface{}{"Count": float64(3)}
	resp := connectionDataRead(t, &connectionDataFakeClient{data: data}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model connectionDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Equal(t, `{"Count":"3"}`, model.AuthenticatedUser.Attributes()["properties"].String())
}

func TestConnectionDataSchema_NestedAttributesAreComputed(t *testing.T) {
	attrs := connectionDataSchema(t).Schema.Attributes
	for _, user := range []string{"authenticated_user", "authorized_user"} {
		nested, ok := attrs[user].(dsschema.SingleNestedAttribute)
		require.True(t, ok, user)
		for _, name := range []string{"properties", "provider_display_name", "resource_version", "social_descriptor", "subject_descriptor", "unique_user_id"} {
			require.Contains(t, nested.Attributes, name, user)
			require.True(t, nested.Attributes[name].IsComputed(), user+"."+name)
			require.False(t, nested.Attributes[name].IsOptional(), user+"."+name)
		}
	}
	loc, ok := attrs["location_service_data"].(dsschema.SingleNestedAttribute)
	require.True(t, ok)
	for _, name := range []string{"default_access_mapping_moniker", "last_change_id64", "service_owner", "service_definitions", "access_mappings"} {
		require.Contains(t, loc.Attributes, name)
		require.True(t, loc.Attributes[name].IsComputed(), name)
	}
}
