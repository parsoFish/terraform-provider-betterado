//go:build all || graph

package graph

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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

func groupsDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGroupsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func groupsDSModel(t *testing.T, subjectTypes []string) groupsDataSourceModel {
	t.Helper()
	m := groupsDataSourceModel{
		ID:           types.StringNull(),
		ProjectID:    types.StringNull(),
		Groups:       types.SetNull(types.ObjectType{AttrTypes: groupItemAttrTypes}),
		SubjectTypes: types.SetNull(types.StringType),
	}
	if subjectTypes != nil {
		elems := make([]attr.Value, 0, len(subjectTypes))
		for _, s := range subjectTypes {
			elems = append(elems, types.StringValue(s))
		}
		set, diags := types.SetValue(types.StringType, elems)
		require.False(t, diags.HasError(), "%v", diags)
		m.SubjectTypes = set
	}
	return m
}

func groupsDSConfig(t *testing.T, m groupsDataSourceModel) tfsdk.Config {
	t.Helper()
	s := groupsDSSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runGroupsDS(t *testing.T, mock *azdosdkmocks.MockGraphClient, cfg groupsDataSourceModel) (*datasource.ReadResponse, []groupItemModel) {
	t.Helper()
	d := &groupsDataSource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}
	s := groupsDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: groupsDSConfig(t, cfg)}, resp)
	var items []groupItemModel
	if !resp.Diagnostics.HasError() {
		var got groupsDataSourceModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		require.False(t, got.Groups.ElementsAs(context.Background(), &items, false).HasError())
	}
	return resp, items
}

func groupsDSMock(t *testing.T) *azdosdkmocks.MockGraphClient {
	t.Helper()
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().GetStorageKey(gomock.Any(), gomock.Any()).Return(&graph.GraphStorageKeyResult{Value: &testStorageKey}, nil).AnyTimes()
	return mock
}

func groupsDSAPIGroup() graph.GraphGroup {
	g := groupInDomain("Readers", converter.String(domainOrgGroup))
	g.Description = converter.String("Members can read")
	g.SubjectKind = converter.String("group")
	return g
}

// graph-027, graph-028, graph-029: the per-item description, subject_kind and
// is_deleted are Computed attributes of the nested groups set.
func TestGroupsDataSource_Schema(t *testing.T) {
	s := groupsDSSchema(t)
	nested := s.Attributes["groups"].(dsschema.SetNestedAttribute).NestedObject.Attributes
	for _, n := range []string{"description", "subject_kind", "is_deleted"} {
		a, ok := nested[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
	_, hasLegacy := nested["legacy_descriptor"]
	assert.False(t, hasLegacy, "graph-031: the service never serves legacyDescriptor on groups")

	st := s.Attributes["subject_types"]
	require.NotNil(t, st)
	assert.True(t, st.IsOptional())
	assert.False(t, st.IsComputed())
}

func TestGroupsDataSource_ReadMapsPerItemFields(t *testing.T) {
	mock := groupsDSMock(t)
	deleted := true
	gone := groupsDSAPIGroup()
	gone.DisplayName = converter.String("Gone")
	gone.Descriptor = converter.String("vssgp.gone")
	gone.IsDeleted = &deleted
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).
		Return(&graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{groupsDSAPIGroup(), gone}}, nil)

	resp, items := runGroupsDS(t, mock, groupsDSModel(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, items, 2)

	byName := map[string]groupItemModel{}
	for _, it := range items {
		byName[it.DisplayName.ValueString()] = it
	}
	readers := byName["Readers"]
	assert.Equal(t, "Members can read", readers.Description.ValueString())
	assert.Equal(t, "group", readers.SubjectKind.ValueString())
	assert.False(t, readers.IsDeleted.IsNull(), "an absent isDeleted is served as false, never null")
	assert.False(t, readers.IsDeleted.ValueBool())
	assert.True(t, byName["Gone"].IsDeleted.ValueBool())
}

func TestGroupsDataSource_ReadAbsentDescriptionAndKindAreEmpty(t *testing.T) {
	mock := groupsDSMock(t)
	bare := groupInDomain("Bare", converter.String(domainOrgGroup))
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).
		Return(&graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{bare}}, nil)

	resp, items := runGroupsDS(t, mock, groupsDSModel(t, nil))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, items, 1)
	assert.False(t, items[0].Description.IsUnknown())
	assert.False(t, items[0].SubjectKind.IsUnknown())
	assert.False(t, items[0].IsDeleted.IsUnknown())
}

// graph-033: subject_types is passed through to ListGroups.
func TestGroupsDataSource_ReadPassesSubjectTypes(t *testing.T) {
	mock := groupsDSMock(t)
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListGroupsArgs) (*graph.PagedGraphGroups, error) {
			require.NotNil(t, args.SubjectTypes)
			assert.Equal(t, []string{"vssgp"}, *args.SubjectTypes)
			return &graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{groupsDSAPIGroup()}}, nil
		},
	)

	resp, items := runGroupsDS(t, mock, groupsDSModel(t, []string{"vssgp"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, items, 1)
}

func TestGroupsDataSource_ReadWithoutSubjectTypesSendsNoFilter(t *testing.T) {
	for name, cfg := range map[string]groupsDataSourceModel{
		"null":  groupsDSModel(t, nil),
		"empty": groupsDSModel(t, []string{}),
	} {
		t.Run(name, func(t *testing.T) {
			mock := groupsDSMock(t)
			mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args graph.ListGroupsArgs) (*graph.PagedGraphGroups, error) {
					assert.Nil(t, args.SubjectTypes)
					return &graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{}}, nil
				},
			)
			resp, _ := runGroupsDS(t, mock, cfg)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

// The filter is applied by the service after it pages, so a page can be empty
// and still carry a continuation token: every page is requested with the filter.
func TestGroupsDataSource_ReadKeepsFilterAcrossPages(t *testing.T) {
	mock := groupsDSMock(t)
	token := []string{"next"}
	first := mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.ListGroupsArgs) (*graph.PagedGraphGroups, error) {
			require.NotNil(t, args.SubjectTypes)
			assert.Equal(t, []string{"aadgp"}, *args.SubjectTypes)
			return &graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{}, ContinuationToken: &token}, nil
		},
	)
	mock.EXPECT().ListGroups(gomock.Any(), gomock.Any()).After(first).DoAndReturn(
		func(_ context.Context, args graph.ListGroupsArgs) (*graph.PagedGraphGroups, error) {
			require.NotNil(t, args.SubjectTypes)
			assert.Equal(t, []string{"aadgp"}, *args.SubjectTypes)
			require.NotNil(t, args.ContinuationToken)
			assert.Equal(t, "next", *args.ContinuationToken)
			return &graph.PagedGraphGroups{GraphGroups: &[]graph.GraphGroup{groupsDSAPIGroup()}}, nil
		},
	)

	resp, items := runGroupsDS(t, mock, groupsDSModel(t, []string{"aadgp"}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, items, 1)
}

func TestGroupsDataSource_SubjectTypesRejectsEmptyElement(t *testing.T) {
	s := groupsDSSchema(t)
	validators := s.Attributes["subject_types"].(dsschema.SetAttribute).Validators
	require.NotEmpty(t, validators)

	validate := func(values ...string) bool {
		elems := make([]attr.Value, 0, len(values))
		for _, v := range values {
			elems = append(elems, types.StringValue(v))
		}
		set, diags := types.SetValue(types.StringType, elems)
		require.False(t, diags.HasError())
		failed := false
		for _, v := range validators {
			resp := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("subject_types"), ConfigValue: set}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, validate("vssgp"))
	assert.False(t, validate("vssgp", "aadgp"))
	assert.True(t, validate(""))
	assert.True(t, validate("vssgp", ""))
}
