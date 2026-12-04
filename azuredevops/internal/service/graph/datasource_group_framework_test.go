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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func groupDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGroupDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func nullGroupDSModel() groupDataSourceModel {
	return groupDataSourceModel{
		ID: types.StringNull(), Name: types.StringNull(), ProjectID: types.StringNull(),
		Descriptor: types.StringNull(), Origin: types.StringNull(), OriginID: types.StringNull(),
		GroupID: types.StringNull(), Description: types.StringNull(), Mail: types.StringNull(),
		Domain: types.StringNull(), PrincipalName: types.StringNull(), SubjectKind: types.StringNull(),
		IsDeleted: types.BoolNull(),
	}
}

func groupDSConfig(t *testing.T, m groupDataSourceModel) tfsdk.Config {
	t.Helper()
	s := groupDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runGroupDS(t *testing.T, mock *azdosdkmocks.MockGraphClient, cfg groupDataSourceModel) (*datasource.ReadResponse, groupDataSourceModel) {
	t.Helper()
	d := &groupDataSource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}
	s := groupDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: groupDSConfig(t, cfg)}, resp)
	var got groupDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func fullAPIGroup() *graph.GraphGroup {
	g := apiGroup("Readers", "Members can read")
	g.MailAddress = converter.String("readers@example.invalid")
	g.Domain = converter.String(domainOrgGroup)
	g.OriginId = converter.String("Origin-ID")
	return g
}

func expectStorageKey(mock *azdosdkmocks.MockGraphClient) {
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil).AnyTimes()
}

func newGroupDSMock(t *testing.T) *azdosdkmocks.MockGraphClient {
	t.Helper()
	return azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
}

func TestGroupDataSource_Schema(t *testing.T) {
	s := groupDSSchema(t)
	for _, n := range []string{"name", "descriptor", "origin_id", "group_id"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsRequired(), n)
	}
	assert.True(t, s.Attributes["project_id"].IsOptional())
	for _, n := range []string{"id", "origin", "description", "mail", "domain", "principal_name", "subject_kind", "is_deleted"} {
		a, ok := s.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
	_, hasLegacy := s.Attributes["legacy_descriptor"]
	assert.False(t, hasLegacy, "the service never serves legacyDescriptor on groups")
}

func TestGroupDataSource_ConfigValidators(t *testing.T) {
	d := NewGroupDataSource().(*groupDataSource)
	invalid := func(m groupDataSourceModel) bool {
		failed := false
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: groupDSConfig(t, m)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}

	byName := nullGroupDSModel()
	byName.Name = types.StringValue("Readers")
	assert.False(t, invalid(byName))

	byNameInProject := byName
	byNameInProject.ProjectID = types.StringValue(testProjectUUID)
	assert.False(t, invalid(byNameInProject))

	byDescriptor := nullGroupDSModel()
	byDescriptor.Descriptor = types.StringValue(testGroupDescriptor)
	assert.False(t, invalid(byDescriptor))

	byGroupID := nullGroupDSModel()
	byGroupID.GroupID = types.StringValue(testStorageKey.String())
	assert.False(t, invalid(byGroupID))

	byOriginID := nullGroupDSModel()
	byOriginID.OriginID = types.StringValue("o")
	byOriginID.ProjectID = types.StringValue(testProjectUUID)
	assert.False(t, invalid(byOriginID))

	assert.True(t, invalid(nullGroupDSModel()), "one lookup key is required")

	two := byName
	two.Descriptor = types.StringValue(testGroupDescriptor)
	assert.True(t, invalid(two), "exactly one lookup key")

	descriptorInProject := byDescriptor
	descriptorInProject.ProjectID = types.StringValue(testProjectUUID)
	assert.True(t, invalid(descriptorInProject), "project_id does not scope a descriptor lookup")

	groupIDInProject := byGroupID
	groupIDInProject.ProjectID = types.StringValue(testProjectUUID)
	assert.True(t, invalid(groupIDInProject), "project_id does not scope a group_id lookup")
}

func TestGroupDataSource_Read_ByNameFillsEveryAttribute(t *testing.T) {
	mock := newGroupDSMock(t)
	expectStorageKey(mock)
	listed := fullAPIGroup()
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{*listed}}, nil)

	cfg := nullGroupDSModel()
	cfg.Name = types.StringValue("readers")
	resp, got := runGroupDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "readers", got.Name.ValueString(), "a configured name is kept as written")
	assert.Equal(t, testGroupDescriptor, got.ID.ValueString())
	assert.Equal(t, testGroupDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, "vsts", got.Origin.ValueString())
	assert.Equal(t, "Origin-ID", got.OriginID.ValueString())
	assert.Equal(t, testStorageKey.String(), got.GroupID.ValueString())
	assert.Equal(t, "Members can read", got.Description.ValueString())
	assert.Equal(t, "readers@example.invalid", got.Mail.ValueString())
	assert.Equal(t, domainOrgGroup, got.Domain.ValueString())
	assert.Equal(t, "[p]\\Readers", got.PrincipalName.ValueString())
	assert.Equal(t, "group", got.SubjectKind.ValueString())
	assert.False(t, got.IsDeleted.IsNull())
	assert.False(t, got.IsDeleted.ValueBool())
}

func TestGroupDataSource_Read_ByDescriptor(t *testing.T) {
	mock := newGroupDSMock(t)
	expectStorageKey(mock)
	mock.EXPECT().GetGroup(gomock.Any(), graph.GetGroupArgs{GroupDescriptor: converter.String(testGroupDescriptor)}).Return(fullAPIGroup(), nil)

	cfg := nullGroupDSModel()
	cfg.Descriptor = types.StringValue(testGroupDescriptor)
	resp, got := runGroupDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "Readers", got.Name.ValueString(), "an unset name is read from the group")
	assert.Equal(t, testStorageKey.String(), got.GroupID.ValueString())
	assert.Equal(t, "Origin-ID", got.OriginID.ValueString())
}

func TestGroupDataSource_Read_ByGroupID(t *testing.T) {
	mock := newGroupDSMock(t)
	expectStorageKey(mock)
	mock.EXPECT().GetDescriptor(gomock.Any(), graph.GetDescriptorArgs{StorageKey: &testStorageKey}).Return(&graph.GraphDescriptorResult{Value: converter.String(testGroupDescriptor)}, nil)
	mock.EXPECT().GetGroup(gomock.Any(), graph.GetGroupArgs{GroupDescriptor: converter.String(testGroupDescriptor)}).Return(fullAPIGroup(), nil)

	cfg := nullGroupDSModel()
	cfg.GroupID = types.StringValue(testStorageKey.String())
	resp, got := runGroupDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, testGroupDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, testStorageKey.String(), got.GroupID.ValueString())
	assert.Equal(t, "Readers", got.Name.ValueString())
}

func TestGroupDataSource_Read_ByOriginID(t *testing.T) {
	mock := newGroupDSMock(t)
	expectStorageKey(mock)
	other := apiGroup("Other", "")
	other.Descriptor = converter.String("vssgp.other")
	other.OriginId = converter.String("different")
	wanted := fullAPIGroup()
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{*other, *wanted}}, nil)

	cfg := nullGroupDSModel()
	cfg.OriginID = types.StringValue("origin-id")
	resp, got := runGroupDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, testGroupDescriptor, got.Descriptor.ValueString())
	assert.Equal(t, "origin-id", got.OriginID.ValueString(), "a configured origin_id is kept as written")
}

func TestGroupDataSource_Read_ByOriginIDFindsExternalGroupAtOrgScope(t *testing.T) {
	mock := newGroupDSMock(t)
	expectStorageKey(mock)
	entra := apiGroup("Entra team", "")
	entra.Origin = converter.String("aad")
	entra.OriginId = converter.String("entra-object-id")
	entra.Domain = converter.String(domainEntraGroup)
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{*entra}}, nil)

	cfg := nullGroupDSModel()
	cfg.OriginID = types.StringValue("entra-object-id")
	resp, got := runGroupDS(t, mock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "aad", got.Origin.ValueString())
	assert.Equal(t, domainEntraGroup, got.Domain.ValueString())
}

func TestGroupDataSource_Read_NotFound(t *testing.T) {
	t.Run("name", func(t *testing.T) {
		mock := newGroupDSMock(t)
		mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{}}, nil)
		cfg := nullGroupDSModel()
		cfg.Name = types.StringValue("missing")
		resp, _ := runGroupDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "missing")
	})

	t.Run("descriptor", func(t *testing.T) {
		mock := newGroupDSMock(t)
		mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		cfg := nullGroupDSModel()
		cfg.Descriptor = types.StringValue(testGroupDescriptor)
		resp, _ := runGroupDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not find group")
	})

	t.Run("deleted group", func(t *testing.T) {
		mock := newGroupDSMock(t)
		deleted := fullAPIGroup()
		deleted.IsDeleted = converter.Bool(true)
		mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(deleted, nil)
		cfg := nullGroupDSModel()
		cfg.Descriptor = types.StringValue(testGroupDescriptor)
		resp, _ := runGroupDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("group_id", func(t *testing.T) {
		mock := newGroupDSMock(t)
		mock.EXPECT().GetDescriptor(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		cfg := nullGroupDSModel()
		cfg.GroupID = types.StringValue(testStorageKey.String())
		resp, _ := runGroupDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not find group")
	})
}

func TestGroupDataSource_Read_ErrorsAreReported(t *testing.T) {
	t.Run("get group", func(t *testing.T) {
		mock := newGroupDSMock(t)
		mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		cfg := nullGroupDSModel()
		cfg.Descriptor = types.StringValue(testGroupDescriptor)
		resp, _ := runGroupDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	})

	t.Run("storage key", func(t *testing.T) {
		mock := newGroupDSMock(t)
		mock.EXPECT().GetGroup(gomock.Any(), gomock.Any()).Return(fullAPIGroup(), nil)
		mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(nil, errors.New("no key"))
		cfg := nullGroupDSModel()
		cfg.Descriptor = types.StringValue(testGroupDescriptor)
		resp, _ := runGroupDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no key")
	})

	t.Run("listing", func(t *testing.T) {
		mock := newGroupDSMock(t)
		mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(nil, errors.New("list down"))
		cfg := nullGroupDSModel()
		cfg.Name = types.StringValue("Readers")
		resp, _ := runGroupDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "list down")
	})
}

// graph-024: a listed group without a display name does not panic the lookup.
func TestGroupDataSource_Read_NamelessGroupInListingDoesNotPanic(t *testing.T) {
	mock := newGroupDSMock(t)
	expectStorageKey(mock)
	nameless := graph.GraphGroup{Descriptor: converter.String("vssgp.nameless"), Domain: converter.String(domainOrgGroup)}
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).Return(&graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{nameless}}, nil)

	cfg := nullGroupDSModel()
	cfg.Name = types.StringValue("Readers")
	require.NotPanics(t, func() {
		resp, _ := runGroupDS(t, mock, cfg)
		require.True(t, resp.Diagnostics.HasError(), "the group is not found")
	})
}
