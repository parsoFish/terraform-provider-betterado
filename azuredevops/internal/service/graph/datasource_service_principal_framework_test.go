//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const servicePrincipalTestDescriptor = "aadsp.OTk5OTk5OTktMDAwMC0wMDAwLTAwMDAtMDAwMDAwMDAwMDAx"

func servicePrincipalDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewServicePrincipalDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func nullServicePrincipalDSModel() servicePrincipalDataSourceModel {
	return servicePrincipalDataSourceModel{
		ID: types.StringNull(), DisplayName: types.StringNull(), OriginID: types.StringNull(),
		Origin: types.StringNull(), Descriptor: types.StringNull(), ServicePrincipal: types.StringNull(),
		ApplicationID: types.StringNull(), SubjectKind: types.StringNull(), Domain: types.StringNull(),
		PrincipalName: types.StringNull(), MailAddress: types.StringNull(), DirectoryAlias: types.StringNull(),
		IsDeletedInOrigin: types.BoolNull(), MetaType: types.StringNull(), LegacyDescriptor: types.StringNull(),
	}
}

func servicePrincipalDSConfig(t *testing.T, m servicePrincipalDataSourceModel) tfsdk.Config {
	t.Helper()
	s := servicePrincipalDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

type servicePrincipalDSMocks struct {
	graph    *azdosdkmocks.MockGraphClient
	identity *azdosdkmocks.MockIdentityClient
}

func runServicePrincipalDS(t *testing.T, mocks servicePrincipalDSMocks, cfg servicePrincipalDataSourceModel) (*datasource.ReadResponse, servicePrincipalDataSourceModel) {
	t.Helper()
	d := &servicePrincipalDataSource{client: &client.AggregatedClient{GraphClient: mocks.graph, IdentityClient: mocks.identity, Ctx: context.Background()}}
	s := servicePrincipalDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: servicePrincipalDSConfig(t, cfg)}, resp)
	var got servicePrincipalDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func newServicePrincipalDSMocks(t *testing.T) servicePrincipalDSMocks {
	t.Helper()
	ctrl := gomock.NewController(t)
	return servicePrincipalDSMocks{graph: azdosdkmocks.NewMockGraphClient(ctrl), identity: azdosdkmocks.NewMockIdentityClient(ctrl)}
}

func fullAPIServicePrincipal() *graph.GraphServicePrincipal {
	return &graph.GraphServicePrincipal{
		Descriptor:        converter.String(servicePrincipalTestDescriptor),
		DisplayName:       converter.String("my-app"),
		LegacyDescriptor:  converter.String("s2s.legacy"),
		Origin:            converter.String("aad"),
		OriginId:          converter.String("99999999-0000-0000-0000-000000000001"),
		SubjectKind:       converter.String("servicePrincipal"),
		Domain:            converter.String("11111111-aaaa-bbbb-cccc-222222222222"),
		MailAddress:       converter.String("my-app@example.invalid"),
		PrincipalName:     converter.String("my-app@tenant"),
		DirectoryAlias:    converter.String("myapp"),
		IsDeletedInOrigin: converter.Bool(false),
		MetaType:          converter.String("member"),
		ApplicationId:     converter.String("99999999-0000-0000-0000-000000000002"),
	}
}

func expectServicePrincipalStorageKey(mock *azdosdkmocks.MockGraphClient) {
	mock.EXPECT().GetStorageKey(gomock.Any(), graph.GetStorageKeyArgs{SubjectDescriptor: converter.String(servicePrincipalTestDescriptor)}).
		Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil)
}

func TestServicePrincipalDataSource_Schema(t *testing.T) {
	s := servicePrincipalDSSchema(t)
	for _, n := range []string{"display_name", "descriptor"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{
		"id", "origin_id", "origin", "service_principal_id", "application_id", "subject_kind", "domain",
		"principal_name", "mail_address", "directory_alias", "is_deleted_in_origin", "meta_type", "legacy_descriptor",
	} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
}

func TestServicePrincipalDataSource_ConfigValidators(t *testing.T) {
	d := NewServicePrincipalDataSource().(*servicePrincipalDataSource)
	invalid := func(m servicePrincipalDataSourceModel) bool {
		failed := false
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: servicePrincipalDSConfig(t, m)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	byName := nullServicePrincipalDSModel()
	byName.DisplayName = types.StringValue("my-app")
	assert.False(t, invalid(byName))

	byDescriptor := nullServicePrincipalDSModel()
	byDescriptor.Descriptor = types.StringValue(servicePrincipalTestDescriptor)
	assert.False(t, invalid(byDescriptor))

	both := byName
	both.Descriptor = types.StringValue(servicePrincipalTestDescriptor)
	assert.True(t, invalid(both), "display_name and descriptor are alternatives")
	assert.True(t, invalid(nullServicePrincipalDSModel()), "one lookup key is required")
}

func TestServicePrincipalDataSource_Read_ByDescriptorSetsEveryAttribute(t *testing.T) {
	mocks := newServicePrincipalDSMocks(t)
	mocks.graph.EXPECT().GetServicePrincipal(gomock.Any(), graph.GetServicePrincipalArgs{ServicePrincipalDescriptor: converter.String(servicePrincipalTestDescriptor)}).
		Return(fullAPIServicePrincipal(), nil)
	expectServicePrincipalStorageKey(mocks.graph)

	cfg := nullServicePrincipalDSModel()
	cfg.Descriptor = types.StringValue(servicePrincipalTestDescriptor)
	resp, got := runServicePrincipalDS(t, mocks, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, servicePrincipalTestDescriptor, got.ID.ValueString())
	assert.Equal(t, servicePrincipalTestDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, "my-app", got.DisplayName.ValueString())
	assert.Equal(t, "99999999-0000-0000-0000-000000000001", got.OriginID.ValueString())
	assert.Equal(t, "aad", got.Origin.ValueString())
	assert.Equal(t, testStorageKey.String(), got.ServicePrincipal.ValueString())
	assert.Equal(t, "99999999-0000-0000-0000-000000000002", got.ApplicationID.ValueString())
	assert.Equal(t, "servicePrincipal", got.SubjectKind.ValueString())
	assert.Equal(t, "11111111-aaaa-bbbb-cccc-222222222222", got.Domain.ValueString())
	assert.Equal(t, "my-app@tenant", got.PrincipalName.ValueString())
	assert.Equal(t, "my-app@example.invalid", got.MailAddress.ValueString())
	assert.Equal(t, "myapp", got.DirectoryAlias.ValueString())
	assert.False(t, got.IsDeletedInOrigin.IsNull())
	assert.False(t, got.IsDeletedInOrigin.ValueBool())
	assert.Equal(t, "member", got.MetaType.ValueString())
	assert.Equal(t, "s2s.legacy", got.LegacyDescriptor.ValueString())
}

func TestServicePrincipalDataSource_Read_ByDisplayNamePrefersExactMatch(t *testing.T) {
	mocks := newServicePrincipalDSMocks(t)
	other := "aadsp.other"
	mocks.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{
		{Descriptor: converter.String("d1"), ProviderDisplayName: converter.String("my-app-2"), SubjectDescriptor: converter.String(other)},
		{Descriptor: converter.String("d2"), ProviderDisplayName: converter.String("my-app"), SubjectDescriptor: converter.String(servicePrincipalTestDescriptor)},
	}, nil)
	mocks.graph.EXPECT().GetServicePrincipal(gomock.Any(), graph.GetServicePrincipalArgs{ServicePrincipalDescriptor: converter.String(servicePrincipalTestDescriptor)}).
		Return(fullAPIServicePrincipal(), nil)
	expectServicePrincipalStorageKey(mocks.graph)

	cfg := nullServicePrincipalDSModel()
	cfg.DisplayName = types.StringValue("my-app")
	resp, got := runServicePrincipalDS(t, mocks, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, servicePrincipalTestDescriptor, got.Descriptor.ValueString())
}

func TestServicePrincipalDataSource_Read_GetErrorCarriesTheCause(t *testing.T) {
	cause := azuredevops.WrappedError{StatusCode: converter.Int(403), Message: converter.String("VS403 forbidden for this caller")}
	mocks := newServicePrincipalDSMocks(t)
	mocks.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{
		{Descriptor: converter.String("d"), ProviderDisplayName: converter.String("my-app"), SubjectDescriptor: converter.String(servicePrincipalTestDescriptor)},
	}, nil)
	mocks.graph.EXPECT().GetServicePrincipal(gomock.Any(), gomock.Any()).Return(nil, cause)

	cfg := nullServicePrincipalDSModel()
	cfg.DisplayName = types.StringValue("my-app")
	resp, _ := runServicePrincipalDS(t, mocks, cfg)
	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, servicePrincipalTestDescriptor, "the descriptor is named")
	assert.Contains(t, detail, "VS403 forbidden for this caller", "the service's reason is kept")
}

func TestServicePrincipalDataSource_Read_ByDescriptorNotFoundCarriesTheCause(t *testing.T) {
	mocks := newServicePrincipalDSMocks(t)
	mocks.graph.EXPECT().GetServicePrincipal(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())

	cfg := nullServicePrincipalDSModel()
	cfg.Descriptor = types.StringValue(servicePrincipalTestDescriptor)
	resp, _ := runServicePrincipalDS(t, mocks, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not found")
}

func TestServicePrincipalDataSource_Read_IdentityWithoutSubjectDescriptorFailsClearly(t *testing.T) {
	mocks := newServicePrincipalDSMocks(t)
	mocks.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{
		{Descriptor: converter.String("d"), ProviderDisplayName: converter.String("my-app")},
	}, nil)
	// GetServicePrincipal must not be called with a nil descriptor.

	cfg := nullServicePrincipalDSModel()
	cfg.DisplayName = types.StringValue("my-app")
	resp, _ := runServicePrincipalDS(t, mocks, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no subject descriptor")
}

func TestServicePrincipalDataSource_Read_IdentityLookupFailures(t *testing.T) {
	t.Run("identity api error is kept", func(t *testing.T) {
		mocks := newServicePrincipalDSMocks(t)
		mocks.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(nil, errors.New("identity boom"))
		cfg := nullServicePrincipalDSModel()
		cfg.DisplayName = types.StringValue("my-app")
		resp, _ := runServicePrincipalDS(t, mocks, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "identity boom")
	})
	t.Run("no identity of that name", func(t *testing.T) {
		mocks := newServicePrincipalDSMocks(t)
		mocks.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil)
		cfg := nullServicePrincipalDSModel()
		cfg.DisplayName = types.StringValue("my-app")
		resp, _ := runServicePrincipalDS(t, mocks, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.NotContains(t, resp.Diagnostics.Errors()[0].Detail(), "<nil>")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "my-app")
	})
	t.Run("identities that do not match the name", func(t *testing.T) {
		mocks := newServicePrincipalDSMocks(t)
		mocks.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{
			{Descriptor: converter.String("d"), ProviderDisplayName: converter.String("something-else"), SubjectDescriptor: converter.String("x")},
		}, nil)
		cfg := nullServicePrincipalDSModel()
		cfg.DisplayName = types.StringValue("my-app")
		resp, _ := runServicePrincipalDS(t, mocks, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Could not find service principal")
	})
}

func TestServicePrincipalDataSource_Read_StorageKeyErrorIsReported(t *testing.T) {
	mocks := newServicePrincipalDSMocks(t)
	mocks.graph.EXPECT().GetServicePrincipal(gomock.Any(), gomock.Any()).Return(fullAPIServicePrincipal(), nil)
	mocks.graph.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, errors.New("no key for you"))

	cfg := nullServicePrincipalDSModel()
	cfg.Descriptor = types.StringValue(servicePrincipalTestDescriptor)
	resp, _ := runServicePrincipalDS(t, mocks, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no key for you")
}

func TestServicePrincipalDataSource_Read_UnsetOptionalFieldsAreNull(t *testing.T) {
	mocks := newServicePrincipalDSMocks(t)
	sparse := &graph.GraphServicePrincipal{Descriptor: converter.String(servicePrincipalTestDescriptor), DisplayName: converter.String("my-app")}
	mocks.graph.EXPECT().GetServicePrincipal(gomock.Any(), gomock.Any()).Return(sparse, nil)
	expectServicePrincipalStorageKey(mocks.graph)

	cfg := nullServicePrincipalDSModel()
	cfg.Descriptor = types.StringValue(servicePrincipalTestDescriptor)
	resp, got := runServicePrincipalDS(t, mocks, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, got.ApplicationID.IsNull())
	assert.True(t, got.MailAddress.IsNull())
	assert.True(t, got.IsDeletedInOrigin.IsNull())
	assert.True(t, got.LegacyDescriptor.IsNull())
}

func TestServicePrincipalDataSource_Read_ClientNotConfigured(t *testing.T) {
	d := &servicePrincipalDataSource{}
	s := servicePrincipalDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: servicePrincipalDSConfig(t, nullServicePrincipalDSModel())}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestValidateIdentityServicePrincipal_ExactNameWins(t *testing.T) {
	id := func(name string) identity.Identity {
		return identity.Identity{ProviderDisplayName: converter.String(name), SubjectDescriptor: converter.String("sd." + name)}
	}
	ids := []identity.Identity{id("my-app-2"), id("My-App"), id("my-app")}

	got := validateIdentityServicePrincipal(&ids, "my-app")
	require.NotNil(t, got)
	assert.Equal(t, "My-App", *got.ProviderDisplayName, "the first exact (case-insensitive) match wins over an earlier partial one")

	partial := []identity.Identity{id("other"), id("my-app-2")}
	got = validateIdentityServicePrincipal(&partial, "app")
	require.NotNil(t, got)
	assert.Equal(t, "my-app-2", *got.ProviderDisplayName, "without an exact match the first partial match is kept")

	none := []identity.Identity{id("other")}
	assert.Nil(t, validateIdentityServicePrincipal(&none, "my-app"))
	assert.Nil(t, validateIdentityServicePrincipal(nil, "my-app"))

	unnamed := []identity.Identity{{SubjectDescriptor: converter.String("x")}, id("my-app")}
	got = validateIdentityServicePrincipal(&unnamed, "my-app")
	require.NotNil(t, got, "an identity without a name is skipped, not dereferenced")
	assert.Equal(t, "my-app", *got.ProviderDisplayName)
}
