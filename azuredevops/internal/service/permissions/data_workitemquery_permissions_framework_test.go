//go:build all || permissions

package permissions

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type workitemqueryPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	Path                 types.String `tfsdk:"path"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

func wiqPermsReadDataSource(t *testing.T, f *wiqPermsFakes, path types.String) (datasource.ReadResponse, workitemqueryPermissionsDataModel) {
	t.Helper()
	ds := NewWorkItemQueryPermissionsDataSource()
	var schemaResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: f.client}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError())

	sch := schemaResp.Schema
	configState := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	input := workitemqueryPermissionsDataModel{
		ID:                   types.StringNull(),
		ProjectID:            types.StringValue(wiqPermsTestProject),
		Path:                 path,
		Principal:            types.StringValue(wiqPermsTestGroup),
		Permissions:          types.MapNull(types.StringType),
		InheritPermissions:   types.BoolNull(),
		EffectivePermissions: types.MapNull(types.StringType),
		InheritedPermissions: types.MapNull(types.StringType),
	}
	require.False(t, configState.Set(context.Background(), &input).HasError())
	config := tfsdk.Config{Schema: sch, Raw: configState.Raw}

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: config}, &resp)
	var model workitemqueryPermissionsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return resp, model
}

func TestWorkItemQueryPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newWiqPermsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(wiqPermsBitRead | wiqPermsBitDelete),
		EffectiveDeny:  converter.Int(wiqPermsBitContribute),
		InheritedAllow: converter.Int(wiqPermsBitDelete),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(wiqPermsACL(wiqPermsBitRead, 0, ext, true), nil).AnyTimes()

	resp, model := wiqPermsReadDataSource(t, f, types.StringValue(wiqPermsTestFolderName))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, wiqPermsTestToken()+"/"+wiqPermsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, map[string]attr.Value{
		"Read": types.StringValue("allow"), "Contribute": types.StringValue("notset"), "Delete": types.StringValue("notset"),
	}, model.Permissions.Elements())
	assert.Equal(t, types.StringValue("deny"), model.EffectivePermissions.Elements()["Contribute"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["Delete"])
}

func TestWorkItemQueryPermissionsDataSource_readsTheQueryRootWithoutAPath(t *testing.T) {
	f := newWiqPermsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()

	resp, model := wiqPermsReadDataSource(t, f, types.StringNull())

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "$/"+wiqPermsTestProject+"/"+wiqPermsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.IsNull())
	assert.True(t, model.EffectivePermissions.IsNull())
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["Read"])
}

func TestWorkItemQueryPermissionsDataSource_failsForAnUnknownPrincipalOrPath(t *testing.T) {
	f := newWiqPermsFakes(t)
	resp, _ := wiqPermsReadDataSource(t, f, types.StringValue("No such folder"))
	assert.True(t, resp.Diagnostics.HasError(), "a path that does not exist is an error")

	ctrl := gomock.NewController(t)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil).AnyTimes()
	f.client.IdentityClient = ident
	resp, _ = wiqPermsReadDataSource(t, f, types.StringNull())
	assert.True(t, resp.Diagnostics.HasError(), "a principal the service does not know is an error")
}
