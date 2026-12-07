//go:build all || security

package security

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func securityNamespaceTestDescription(id uuid.UUID, name string) security.SecurityNamespaceDescription {
	return security.SecurityNamespaceDescription{
		NamespaceId:        &id,
		Name:               converter.String(name),
		DisplayName:        converter.String(name + " display"),
		DataspaceCategory:  converter.String("Default"),
		ElementLength:      converter.Int(-1),
		ExtensionType:      converter.String("Contoso.Extension"),
		IsRemotable:        converter.Bool(true),
		ReadPermission:     converter.Int(1),
		SeparatorValue:     converter.String("/"),
		StructureValue:     converter.Int(1),
		SystemBitMask:      converter.Int(7),
		UseTokenTranslator: converter.Bool(true),
		WritePermission:    converter.Int(2),
		Actions: &[]security.ActionDefinition{
			{Name: converter.String("Read"), DisplayName: converter.String("Read it"), Bit: converter.Int(1), NamespaceId: &id},
			{Name: converter.String("Write"), DisplayName: converter.String("Write it"), Bit: converter.Int(2)},
		},
	}
}

// securityNamespaceRead runs the data source's Read with the given lookup keys
// ("" leaves a key unset) against a mocked security client.
func securityNamespaceRead(t *testing.T, name, id string, namespaces []security.SecurityNamespaceDescription) (*datasource.ReadResponse, securityNamespaceModel) {
	t.Helper()
	m := azdosdkmocks.NewMockSecurityClient(gomock.NewController(t))
	m.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&namespaces, nil).AnyTimes()
	d := &securityNamespaceDataSource{client: &client.AggregatedClient{SecurityClient: m, Ctx: context.Background()}}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)

	values := map[string]tftypes.Value{}
	for attrName, typ := range objType.AttributeTypes {
		values[attrName] = tftypes.NewValue(typ, nil)
	}
	if name != "" {
		values["name"] = tftypes.NewValue(tftypes.String, name)
	}
	if id != "" {
		values["id"] = tftypes.NewValue(tftypes.String, id)
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), req, resp)

	var model securityNamespaceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return resp, model
}

func TestSecurityNamespaceDataSource_ExposesServerMetadata(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	resp, model := securityNamespaceRead(t, "Contoso", "", []security.SecurityNamespaceDescription{
		securityNamespaceTestDescription(uuid.New(), "Other"),
		securityNamespaceTestDescription(id, "Contoso"),
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, id.String(), model.ID.ValueString())
	assert.Equal(t, "Contoso display", model.DisplayName.ValueString())
	assert.Equal(t, "Default", model.DataspaceCategory.ValueString())
	assert.Equal(t, int64(-1), model.ElementLength.ValueInt64())
	assert.Equal(t, "Contoso.Extension", model.ExtensionType.ValueString())
	assert.True(t, model.IsRemotable.ValueBool())
	assert.Equal(t, int64(1), model.ReadPermission.ValueInt64())
	assert.Equal(t, "/", model.SeparatorValue.ValueString())
	assert.Equal(t, int64(1), model.StructureValue.ValueInt64())
	assert.Equal(t, int64(7), model.SystemBitMask.ValueInt64())
	assert.True(t, model.UseTokenTranslator.ValueBool())
	assert.Equal(t, int64(2), model.WritePermission.ValueInt64())

	var actions []struct {
		Name        string  `tfsdk:"name"`
		DisplayName string  `tfsdk:"display_name"`
		Bit         int64   `tfsdk:"bit"`
		NamespaceID *string `tfsdk:"namespace_id"`
	}
	require.False(t, model.Actions.ElementsAs(context.Background(), &actions, false).HasError())
	require.Len(t, actions, 2)
	assert.Equal(t, "Read", actions[0].Name)
	assert.Equal(t, int64(1), actions[0].Bit)
	require.NotNil(t, actions[0].NamespaceID)
	assert.Equal(t, id.String(), *actions[0].NamespaceID)
	assert.Nil(t, actions[1].NamespaceID)
	assert.Equal(t, "Write", actions[1].Name)
}

func TestSecurityNamespaceDataSource_OmittedMetadataIsNull(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	resp, model := securityNamespaceRead(t, "", id.String(), []security.SecurityNamespaceDescription{
		{NamespaceId: &id, Name: converter.String("Bare")},
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, model.ElementLength.IsNull())
	assert.True(t, model.IsRemotable.IsNull())
	assert.True(t, model.DataspaceCategory.IsNull())
	assert.Empty(t, model.Actions.Elements())
}

func TestSecurityNamespaceDataSource_LooksUpById(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	resp, model := securityNamespaceRead(t, "", id.String(), []security.SecurityNamespaceDescription{
		securityNamespaceTestDescription(uuid.New(), "Other"),
		securityNamespaceTestDescription(id, "Contoso"),
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Contoso", model.Name.ValueString())
}

func TestSecurityNamespaceDataSource_AmbiguousNameIsAnError(t *testing.T) {
	t.Parallel()
	first, second := uuid.New(), uuid.New()
	resp, _ := securityNamespaceRead(t, "Fabrikam", "", []security.SecurityNamespaceDescription{
		securityNamespaceTestDescription(first, "Fabrikam"),
		securityNamespaceTestDescription(second, "Fabrikam"),
	})

	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, first.String())
	assert.Contains(t, detail, second.String())
}

func TestSecurityNamespaceDataSource_NameWithTrailingSpaceIsExact(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	namespaces := []security.SecurityNamespaceDescription{securityNamespaceTestDescription(id, "Adventure ")}

	resp, _ := securityNamespaceRead(t, "Adventure", "", namespaces)
	require.True(t, resp.Diagnostics.HasError(), "a name without the trailing space must not match")

	resp, model := securityNamespaceRead(t, "Adventure ", "", namespaces)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, id.String(), model.ID.ValueString())
}

func TestSecurityNamespaceDataSource_MismatchedNameAndIdDoNotResolve(t *testing.T) {
	t.Parallel()
	wanted, other := uuid.New(), uuid.New()
	namespaces := []security.SecurityNamespaceDescription{
		securityNamespaceTestDescription(wanted, "Contoso"),
		securityNamespaceTestDescription(other, "Fabrikam"),
	}

	resp, _ := securityNamespaceRead(t, "Contoso", other.String(), namespaces)
	require.True(t, resp.Diagnostics.HasError(), "a name and an id of two different namespaces must not resolve to either")

	resp, model := securityNamespaceRead(t, "Contoso", wanted.String(), namespaces)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wanted.String(), model.ID.ValueString())
}

func TestSecurityNamespaceDataSource_NoKeyIsAnError(t *testing.T) {
	t.Parallel()
	resp, _ := securityNamespaceRead(t, "", "", []security.SecurityNamespaceDescription{securityNamespaceTestDescription(uuid.New(), "Contoso")})
	require.True(t, resp.Diagnostics.HasError())
}

func TestSecurityNamespaceDataSource_ConfigValidatorRequiresExactlyOneKey(t *testing.T) {
	t.Parallel()
	d := &securityNamespaceDataSource{}
	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)

	validate := func(name, id string) bool {
		values := map[string]tftypes.Value{}
		for attrName, typ := range objType.AttributeTypes {
			values[attrName] = tftypes.NewValue(typ, nil)
		}
		if name != "" {
			values["name"] = tftypes.NewValue(tftypes.String, name)
		}
		if id != "" {
			values["id"] = tftypes.NewValue(tftypes.String, id)
		}
		req := datasource.ValidateConfigRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}
		resp := &datasource.ValidateConfigResponse{}
		for _, v := range d.ConfigValidators(context.Background()) {
			v.ValidateDataSource(context.Background(), req, resp)
		}
		return resp.Diagnostics.HasError()
	}

	assert.False(t, validate("Contoso", ""))
	assert.False(t, validate("", uuid.NewString()))
	assert.True(t, validate("Contoso", uuid.NewString()), "both keys must be rejected")
	assert.True(t, validate("", ""), "neither key must be rejected")
}
