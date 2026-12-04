//go:build all || securityroles

package securityroles

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	sdkroles "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securityroles"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func configureAssignmentsDS(t *testing.T, mock *azdosdkmocks.MockSecurityrolesClient) datasource.DataSource {
	t.Helper()
	ds := NewSecurityRoleAssignmentsDataSource()
	var resp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(),
		datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{SecurityRolesClient: mock}}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return ds
}

func assignmentsConfig(scope, resourceID string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"scope":       tftypes.NewValue(tftypes.String, scope),
		"resource_id": tftypes.NewValue(tftypes.String, resourceID),
	}
}

func sampleAssignments() *[]sdkroles.SecurityRoleAssignment {
	return &[]sdkroles.SecurityRoleAssignment{
		{
			Identity: &sdkroles.SecurityRoleIdentity{ID: strp("11111111-1111-1111-1111-111111111111"), DisplayName: strp("Admins"), UniqueName: strp("unique-admins")},
			Role: &sdkroles.SecurityRoleDefinition{
				Name: strp("Administrator"), DisplayName: strp("Admin"), Identifier: strp("s.Administrator"),
				Description: strp("manage"), AllowPermissions: intp(3), DenyPermissions: intp(0), Scope: strp("s"),
			},
			Access: strp("assigned"), AccessDisplayName: strp("Assigned"),
		},
		// Sparse entry: nothing but a role name; must not panic.
		{Role: &sdkroles.SecurityRoleDefinition{Name: strp("Reader")}, Access: strp("inherited")},
	}
}

func TestUnitSecurityRoleAssignments_Schema(t *testing.T) {
	ds := NewSecurityRoleAssignmentsDataSource()
	var meta datasource.MetadataResponse
	ds.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_securityrole_assignments", meta.TypeName)

	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	for _, name := range []string{"scope", "resource_id"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"id", "assignments"} {
		assert.True(t, resp.Schema.Attributes[name].IsComputed(), name)
	}
}

func TestUnitSecurityRoleAssignments_ReadPopulatesAssignments(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
	mock.EXPECT().ListSecurityRoleAssignments(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args *sdkroles.ListSecurityRoleAssignmentsArgs) (*[]sdkroles.SecurityRoleAssignment, error) {
			assert.Equal(t, "s", *args.Scope)
			assert.Equal(t, "res", *args.ResourceId)
			return sampleAssignments(), nil
		})
	ds := configureAssignmentsDS(t, mock)

	resp := runDataSourceRead(t, ds, assignmentsConfig("s", "res"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "s/res", id)

	var model securityRoleAssignmentsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.Assignments.Elements(), 2)
	got := model.Assignments.String()
	for _, want := range []string{
		`"identity_id":"11111111-1111-1111-1111-111111111111"`,
		`"identity_display_name":"Admins"`,
		`"identity_unique_name":"unique-admins"`,
		`"role_name":"Administrator"`,
		`"role_display_name":"Admin"`,
		`"role_identifier":"s.Administrator"`,
		`"role_description":"manage"`,
		`"role_allow_permissions":3`,
		`"role_deny_permissions":0`,
		`"access":"assigned"`,
		`"access_display_name":"Assigned"`,
		`"role_name":"Reader"`,
	} {
		assert.Contains(t, got, want)
	}
}

// A resource with no assignments is valid and yields an empty set, unlike an
// API failure.
func TestUnitSecurityRoleAssignments_EmptyIsNotAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
	mock.EXPECT().ListSecurityRoleAssignments(gomock.Any(), gomock.Any()).Return(&[]sdkroles.SecurityRoleAssignment{}, nil)
	ds := configureAssignmentsDS(t, mock)

	resp := runDataSourceRead(t, ds, assignmentsConfig("s", "res"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model securityRoleAssignmentsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Assignments.IsNull())
	assert.Empty(t, model.Assignments.Elements())
}

func TestUnitSecurityRoleAssignments_APIErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockSecurityrolesClient(ctrl)
	mock.EXPECT().ListSecurityRoleAssignments(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	ds := configureAssignmentsDS(t, mock)

	resp := runDataSourceRead(t, ds, assignmentsConfig("s", "res"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
