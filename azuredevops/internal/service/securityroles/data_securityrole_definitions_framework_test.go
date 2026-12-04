//go:build all || securityroles

package securityroles

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// runDataSourceRead drives ds.Read with the given config attribute values (all
// other attributes null) and returns the response, so tests exercise the real
// schema, config decoding and state encoding.
func runDataSourceRead(t *testing.T, ds datasource.DataSource, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		vals[name] = v
	}

	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func configureDefinitionsDS(t *testing.T, mock *azdosdkmocks.MockSecurityrolesClient) datasource.DataSource {
	t.Helper()
	ds := NewSecurityRoleDefinitionsDataSource()
	var resp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(),
		datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{SecurityRolesClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return ds
}

func strp(s string) *string { return &s }
func intp(i int) *int       { return &i }

func sampleDefinitions() *[]sdkroles.SecurityRoleDefinition {
	return &[]sdkroles.SecurityRoleDefinition{
		{
			Name: strp("Administrator"), DisplayName: strp("Admin"), AllowPermissions: intp(3), DenyPermissions: intp(0),
			Identifier: strp("scope.Administrator"), Description: strp("manage"), Scope: strp("scope"),
		},
		{
			Name: strp("Reader"), DisplayName: strp("Reader"), AllowPermissions: intp(1), DenyPermissions: intp(0),
			Identifier: strp("scope.Reader"), Description: strp("read"), Scope: strp("scope"),
		},
	}
}

func TestUnitSecurityRoleDefinitions_IDIsDeterministicFromScope(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
	mock.EXPECT().ListSecurityRoleDefinitions(gomock.Any(), gomock.Any()).Return(sampleDefinitions(), nil).Times(3)
	ds := configureDefinitionsDS(t, mock)

	read := func(scope string) string {
		resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"scope": tftypes.NewValue(tftypes.String, scope)})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var id string
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
		return id
	}

	first, second, other := read("scope.a"), read("scope.a"), read("scope.b")
	assert.Equal(t, first, second, "id must not change between reads of the same scope")
	assert.NotEqual(t, first, other, "id must depend on the scope")
	assert.NotEmpty(t, first)
}

func TestUnitSecurityRoleDefinitions_ReadPopulatesDefinitions(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
	mock.EXPECT().ListSecurityRoleDefinitions(gomock.Any(), gomock.Any()).Return(sampleDefinitions(), nil)
	ds := configureDefinitionsDS(t, mock)

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"scope": tftypes.NewValue(tftypes.String, "scope")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model securityRoleDefinitionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Len(t, model.Definitions.Elements(), 2)
	assert.Contains(t, model.Definitions.String(), `"identifier":"scope.Administrator"`)
	assert.Contains(t, model.Definitions.String(), `"allow_permissions":3`)
}

func TestUnitSecurityRoleDefinitions_ReadErrors(t *testing.T) {
	cases := map[string]struct {
		defs *[]sdkroles.SecurityRoleDefinition
		err  error
	}{
		"api error": {nil, errors.New("boom")},
		"no roles":  {&[]sdkroles.SecurityRoleDefinition{}, nil},
		"nil roles": {nil, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
			mock.EXPECT().ListSecurityRoleDefinitions(gomock.Any(), gomock.Any()).Return(tc.defs, tc.err)
			ds := configureDefinitionsDS(t, mock)
			resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"scope": tftypes.NewValue(tftypes.String, "scope")})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
