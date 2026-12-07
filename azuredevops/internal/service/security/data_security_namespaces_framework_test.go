//go:build all || security

package security

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// securityNamespacesRead runs Read on a mocked security client. localOnly nil leaves the attribute unset.
func securityNamespacesRead(t *testing.T, localOnly *bool, setup func(m *azdosdkmocks.MockSecurityClient)) (*datasource.ReadResponse, securityNamespacesModel) {
	t.Helper()
	m := azdosdkmocks.NewMockSecurityClient(gomock.NewController(t))
	setup(m)
	d := &securityNamespacesDataSource{client: &client.AggregatedClient{SecurityClient: m, Ctx: context.Background()}}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	if localOnly != nil {
		values["local_only"] = tftypes.NewValue(tftypes.Bool, *localOnly)
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), req, resp)

	var model securityNamespacesModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return resp, model
}

func securityNamespacesTestDescription(id uuid.UUID) security.SecurityNamespaceDescription {
	actionNamespace := uuid.New()
	return security.SecurityNamespaceDescription{
		NamespaceId:        &id,
		Name:               securityNamespacesStr("Git Repositories"),
		DisplayName:        securityNamespacesStr("Git Repositories display"),
		DataspaceCategory:  securityNamespacesStr("Git"),
		ElementLength:      securityNamespacesInt(-1),
		ExtensionType:      securityNamespacesStr("Some.Extension"),
		IsRemotable:        securityNamespacesBool(true),
		ReadPermission:     securityNamespacesInt(2),
		SeparatorValue:     securityNamespacesStr("/"),
		StructureValue:     securityNamespacesInt(1),
		SystemBitMask:      securityNamespacesInt(0),
		UseTokenTranslator: securityNamespacesBool(true),
		WritePermission:    securityNamespacesInt(8192),
		Actions: &[]security.ActionDefinition{
			{Name: securityNamespacesStr("Administer"), DisplayName: securityNamespacesStr("Administer"), Bit: securityNamespacesInt(1), NamespaceId: &actionNamespace},
			{Name: securityNamespacesStr("GenericRead"), DisplayName: securityNamespacesStr("Read"), Bit: securityNamespacesInt(2)},
		},
	}
}

func securityNamespacesStr(v string) *string { return &v }
func securityNamespacesInt(v int) *int       { return &v }
func securityNamespacesBool(v bool) *bool    { return &v }

func securityNamespacesObjects(t *testing.T, model securityNamespacesModel) []map[string]attr.Value {
	t.Helper()
	out := make([]map[string]attr.Value, 0, len(model.Namespaces.Elements()))
	for _, e := range model.Namespaces.Elements() {
		obj, ok := e.(interface{ Attributes() map[string]attr.Value })
		require.True(t, ok)
		out = append(out, obj.Attributes())
	}
	return out
}

func TestSecurityNamespacesDataSource_ExposesEveryDescriptionField(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	resp, model := securityNamespacesRead(t, nil, func(m *azdosdkmocks.MockSecurityClient) {
		m.EXPECT().QuerySecurityNamespaces(gomock.Any(), security.QuerySecurityNamespacesArgs{}).
			Return(&[]security.SecurityNamespaceDescription{securityNamespacesTestDescription(id)}, nil)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, model.LocalOnly.IsNull())
	objs := securityNamespacesObjects(t, model)
	require.Len(t, objs, 1)
	ns := objs[0]
	assert.Equal(t, id.String(), ns["id"].String()[1:len(ns["id"].String())-1])
	for name, want := range map[string]string{
		"dataspace_category": `"Git"`, "element_length": "-1", "extension_type": `"Some.Extension"`,
		"is_remotable": "true", "read_permission": "2", "separator_value": `"/"`,
		"structure_value": "1", "system_bit_mask": "0", "use_token_translator": "true", "write_permission": "8192",
	} {
		assert.Equal(t, want, ns[name].String(), name)
	}

	actions := ns["actions"].(interface{ Elements() []attr.Value }).Elements()
	require.Len(t, actions, 2)
	first := actions[0].(interface{ Attributes() map[string]attr.Value }).Attributes()
	assert.Equal(t, `"Administer"`, first["name"].String())
	assert.Equal(t, "1", first["bit"].String())
	assert.False(t, first["namespace_id"].IsNull())
	second := actions[1].(interface{ Attributes() map[string]attr.Value }).Attributes()
	assert.True(t, second["namespace_id"].IsNull(), "an action without a namespace id is null, not a made-up id")
}

func TestSecurityNamespacesDataSource_AbsentMetadataIsNull(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	resp, model := securityNamespacesRead(t, nil, func(m *azdosdkmocks.MockSecurityClient) {
		m.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
			Return(&[]security.SecurityNamespaceDescription{{NamespaceId: &id, Name: securityNamespacesStr("Bare")}}, nil)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	ns := securityNamespacesObjects(t, model)[0]
	for _, name := range []string{"dataspace_category", "element_length", "extension_type", "is_remotable", "read_permission", "separator_value", "structure_value", "system_bit_mask", "use_token_translator", "write_permission"} {
		assert.True(t, ns[name].IsNull(), name)
	}
	assert.False(t, ns["actions"].IsNull(), "no actions is an empty list, never null")
	assert.Empty(t, ns["actions"].(interface{ Elements() []attr.Value }).Elements())
}

func TestSecurityNamespacesDataSource_LocalOnlyIsSentToTheService(t *testing.T) {
	t.Parallel()
	for _, want := range []bool{true, false} {
		localOnly := want
		resp, model := securityNamespacesRead(t, &localOnly, func(m *azdosdkmocks.MockSecurityClient) {
			m.EXPECT().QuerySecurityNamespaces(gomock.Any(), security.QuerySecurityNamespacesArgs{LocalOnly: &localOnly}).
				Return(&[]security.SecurityNamespaceDescription{securityNamespacesTestDescription(uuid.New())}, nil)
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, want, model.LocalOnly.ValueBool())
	}
}

func TestSecurityNamespacesDataSource_ServiceErrorIsReturned(t *testing.T) {
	t.Parallel()
	resp, _ := securityNamespacesRead(t, nil, func(m *azdosdkmocks.MockSecurityClient) {
		m.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestSecurityNamespacesDataSource_EmptyResultIsAnError(t *testing.T) {
	t.Parallel()
	resp, _ := securityNamespacesRead(t, nil, func(m *azdosdkmocks.MockSecurityClient) {
		m.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).Return(&[]security.SecurityNamespaceDescription{}, nil)
	})
	require.True(t, resp.Diagnostics.HasError())
}
