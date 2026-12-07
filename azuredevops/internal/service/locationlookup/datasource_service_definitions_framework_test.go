//go:build all || locationlookup

package locationlookup

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	sdklocation "github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/stretchr/testify/require"
)

func serviceDefsTestDefinition(serviceType, identifier string) sdklocation.ServiceDefinition {
	id := uuid.MustParse(identifier)
	return sdklocation.ServiceDefinition{ServiceType: &serviceType, Identifier: &id}
}

func serviceDefsTestState(t *testing.T, resp *datasource.ReadResponse) serviceDefsModel {
	t.Helper()
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model serviceDefsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	return model
}

func TestServiceDefinitionsDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewServiceDefinitionsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	require.Equal(t, "betterado_service_definitions", resp.TypeName)
}

func TestServiceDefinitionsDataSource_Schema(t *testing.T) {
	var resp datasource.SchemaResponse
	NewServiceDefinitionsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.True(t, resp.Schema.Attributes["service_type"].IsOptional())
	require.True(t, resp.Schema.Attributes["definitions"].IsComputed())
}

func TestServiceDefinitionsDataSource_ReadAllIsSortedAndFlattened(t *testing.T) {
	full := serviceDefsTestDefinition("git", "bbbbbbbb-0000-0000-0000-000000000002")
	name, desc, path, tool := "Git", "the git service", "/_apis/git", "Framework"
	rel, inherit, status := sdklocation.RelativeToSettingValues.Context, sdklocation.InheritLevelValues.Collection, sdklocation.ServiceStatusValues.Active
	owner := uuid.MustParse("00000000-0000-0000-0000-0000000000aa")
	parent := uuid.MustParse("00000000-0000-0000-0000-0000000000bb")
	parentType, minV, maxV, released, resVersion := "git", "1.0", "7.1", "7.0", 5
	moniker, loc := "PublicAccessMapping", "https://dev.azure.com/contoso/"
	full.DisplayName, full.Description, full.RelativePath, full.ToolId = &name, &desc, &path, &tool
	full.RelativeToSetting, full.InheritLevel, full.Status = &rel, &inherit, &status
	full.ServiceOwner, full.ParentIdentifier, full.ParentServiceType = &owner, &parent, &parentType
	full.MinVersion, full.MaxVersion, full.ReleasedVersion, full.ResourceVersion = &minV, &maxV, &released, &resVersion
	full.LocationMappings = &[]sdklocation.LocationMapping{{AccessMappingMoniker: &moniker, Location: &loc}}
	full.Properties = map[string]interface{}{
		"Name":  map[string]interface{}{"$type": "System.String", "$value": "contoso"},
		"Count": map[string]interface{}{"$type": "System.Int32", "$value": float64(3)},
		"Bare":  "plain",
	}

	fake := &locationLookupFakeClient{definitions: &[]sdklocation.ServiceDefinition{
		serviceDefsTestDefinition("wit", "cccccccc-0000-0000-0000-000000000003"),
		full,
		serviceDefsTestDefinition("git", "aaaaaaaa-0000-0000-0000-000000000001"),
	}}
	model := serviceDefsTestState(t, locationLookupRead(t, NewServiceDefinitionsDataSource(), fake, nil))

	require.NotNil(t, fake.listArgs)
	require.Nil(t, fake.listArgs.ServiceType)
	require.Equal(t, serviceDefsAllID, model.ID.ValueString())
	require.True(t, model.ServiceType.IsNull())
	require.Len(t, model.Definitions, 3)
	require.Equal(t, "git/aaaaaaaa-0000-0000-0000-000000000001", model.Definitions[0].ID.ValueString())
	require.Equal(t, "git/bbbbbbbb-0000-0000-0000-000000000002", model.Definitions[1].ID.ValueString())
	require.Equal(t, "wit/cccccccc-0000-0000-0000-000000000003", model.Definitions[2].ID.ValueString())

	bare := model.Definitions[0]
	require.True(t, bare.DisplayName.IsNull())
	require.True(t, bare.ResourceVersion.IsNull())
	require.Empty(t, bare.LocationMappings)
	require.Empty(t, bare.Properties)

	got := model.Definitions[1]
	require.Equal(t, "git", got.ServiceType.ValueString())
	require.Equal(t, "bbbbbbbb-0000-0000-0000-000000000002", got.Identifier.ValueString())
	require.Equal(t, name, got.DisplayName.ValueString())
	require.Equal(t, desc, got.Description.ValueString())
	require.Equal(t, path, got.RelativePath.ValueString())
	require.Equal(t, tool, got.ToolID.ValueString())
	require.Equal(t, "context", got.RelativeToSetting.ValueString())
	require.Equal(t, "collection", got.InheritLevel.ValueString())
	require.Equal(t, "active", got.Status.ValueString())
	require.Equal(t, owner.String(), got.ServiceOwner.ValueString())
	require.Equal(t, parent.String(), got.ParentIdentifier.ValueString())
	require.Equal(t, "git", got.ParentServiceType.ValueString())
	require.Equal(t, "1.0", got.MinVersion.ValueString())
	require.Equal(t, "7.1", got.MaxVersion.ValueString())
	require.Equal(t, "7.0", got.ReleasedVersion.ValueString())
	require.EqualValues(t, 5, got.ResourceVersion.ValueInt64())
	require.Equal(t, []serviceDefsMappingModel{{AccessMappingMoniker: types.StringValue(moniker), Location: types.StringValue(loc)}}, got.LocationMappings)
	require.Equal(t, map[string]string{"Name": "contoso", "Count": "3", "Bare": "plain"}, got.Properties)
}

func TestServiceDefinitionsDataSource_ReadFilteredByServiceType(t *testing.T) {
	fake := &locationLookupFakeClient{definitions: &[]sdklocation.ServiceDefinition{
		serviceDefsTestDefinition("git", "aaaaaaaa-0000-0000-0000-000000000001"),
	}}
	model := serviceDefsTestState(t, locationLookupRead(t, NewServiceDefinitionsDataSource(), fake,
		map[string]tftypes.Value{"service_type": tftypes.NewValue(tftypes.String, "git")}))

	require.NotNil(t, fake.listArgs)
	require.Equal(t, "git", *fake.listArgs.ServiceType)
	require.Equal(t, "git", model.ID.ValueString())
	require.Equal(t, "git", model.ServiceType.ValueString())
	require.Len(t, model.Definitions, 1)
}

func TestServiceDefinitionsDataSource_ReadSkipsEntriesWithoutIdentifier(t *testing.T) {
	// An unknown service type answers a JSON null list element.
	fake := &locationLookupFakeClient{definitions: &[]sdklocation.ServiceDefinition{{}}}
	model := serviceDefsTestState(t, locationLookupRead(t, NewServiceDefinitionsDataSource(), fake, nil))
	require.NotNil(t, model.Definitions)
	require.Empty(t, model.Definitions)

	fake = &locationLookupFakeClient{}
	model = serviceDefsTestState(t, locationLookupRead(t, NewServiceDefinitionsDataSource(), fake, nil))
	require.NotNil(t, model.Definitions)
	require.Empty(t, model.Definitions)
}

func TestServiceDefinitionsDataSource_ReadSurfacesAPIError(t *testing.T) {
	fake := &locationLookupFakeClient{listErr: errLocationLookupBoom}
	resp := locationLookupRead(t, NewServiceDefinitionsDataSource(), fake, nil)
	require.Contains(t, locationLookupErrText(t, resp), "boom")
}

func TestServiceDefinitionsDataSource_ReadWithoutClient(t *testing.T) {
	ds := NewServiceDefinitionsDataSource()
	resp := &datasource.ReadResponse{}
	ds.Read(context.Background(), datasource.ReadRequest{}, resp)
	require.Contains(t, locationLookupErrText(t, resp), "Client not configured")
}

func TestServiceDefsProperties(t *testing.T) {
	got, err := serviceDefsProperties(map[string]interface{}{
		"Flag":   map[string]interface{}{"$type": "System.Boolean", "$value": true},
		"Nested": map[string]interface{}{"$value": map[string]interface{}{"a": "b"}},
		"Null":   nil,
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"Flag": "true", "Nested": `{"a":"b"}`, "Null": "null"}, got)

	for _, raw := range []interface{}{nil, "text", []interface{}{}} {
		got, err = serviceDefsProperties(raw)
		require.NoError(t, err)
		require.Empty(t, got)
		require.NotNil(t, got)
	}
}
