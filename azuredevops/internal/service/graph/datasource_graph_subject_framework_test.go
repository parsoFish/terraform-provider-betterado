//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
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

func graphSubjectDSSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGraphSubjectDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func graphSubjectDSConfig(t *testing.T, descriptors ...string) tfsdk.Config {
	t.Helper()
	s := graphSubjectDSSchema(t)
	elems := make([]attr.Value, 0, len(descriptors))
	for _, d := range descriptors {
		elems = append(elems, types.StringValue(d))
	}
	m := graphSubjectDataSourceModel{
		ID:          types.StringNull(),
		Descriptors: types.SetValueMust(types.StringType, elems),
		Subjects:    types.MapNull(graphSubjectItemObjectType()),
	}
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func runGraphSubjectDS(t *testing.T, mock *azdosdkmocks.MockGraphClient, descriptors ...string) (*datasource.ReadResponse, graphSubjectDataSourceModel) {
	t.Helper()
	d := &graphSubjectDataSource{client: &client.AggregatedClient{GraphClient: mock, Ctx: context.Background()}}
	s := graphSubjectDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: graphSubjectDSConfig(t, descriptors...)}, resp)
	var got graphSubjectDataSourceModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func graphSubjectFixture(descriptor, name, kind string) graph.GraphSubject {
	return graph.GraphSubject{
		Descriptor:       converter.String(descriptor),
		DisplayName:      converter.String(name),
		Origin:           converter.String("vsts"),
		OriginId:         converter.String("origin-" + name),
		SubjectKind:      converter.String(kind),
		LegacyDescriptor: converter.String("legacy-" + name),
		Url:              converter.String("https://example.invalid/" + name),
	}
}

func TestGraphSubjectDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewGraphSubjectDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_graph_subject", resp.TypeName)
}

func TestGraphSubjectDataSource_Schema(t *testing.T) {
	s := graphSubjectDSSchema(t)
	desc, ok := s.Attributes["descriptors"].(dsschema.SetAttribute)
	require.True(t, ok)
	assert.True(t, desc.Required)
	subjects, ok := s.Attributes["subjects"].(dsschema.MapNestedAttribute)
	require.True(t, ok)
	assert.True(t, subjects.Computed)
	for _, name := range []string{"descriptor", "display_name", "origin", "origin_id", "subject_kind", "legacy_descriptor"} {
		a, present := subjects.NestedObject.Attributes[name]
		require.True(t, present, name)
		assert.True(t, a.IsComputed(), name)
	}
	_, hasURL := subjects.NestedObject.Attributes["url"]
	assert.False(t, hasURL, "the self url is an O2 surface and is not exposed")
}

func TestGraphSubjectDataSource_Read_BatchRoundTrip(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().LookupSubjects(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graph.LookupSubjectsArgs) (*map[string]graph.GraphSubject, error) {
			require.NotNil(t, args.SubjectLookup)
			require.NotNil(t, args.SubjectLookup.LookupKeys)
			var asked []string
			for _, k := range *args.SubjectLookup.LookupKeys {
				asked = append(asked, *k.Descriptor)
			}
			assert.ElementsMatch(t, []string{"vssgp.a", "vssgp.b"}, asked)
			res := map[string]graph.GraphSubject{
				"vssgp.a": graphSubjectFixture("vssgp.a", "alpha", "group"),
				"vssgp.b": graphSubjectFixture("vssgp.b", "beta", "user"),
			}
			return &res, nil
		},
	)

	resp, got := runGraphSubjectDS(t, mock, "vssgp.a", "vssgp.b")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotEmpty(t, got.ID.ValueString())

	subjects := map[string]graphSubjectItemModel{}
	require.False(t, got.Subjects.ElementsAs(context.Background(), &subjects, false).HasError())
	require.Len(t, subjects, 2)
	a := subjects["vssgp.a"]
	assert.Equal(t, "vssgp.a", a.Descriptor.ValueString())
	assert.Equal(t, "alpha", a.DisplayName.ValueString())
	assert.Equal(t, "vsts", a.Origin.ValueString())
	assert.Equal(t, "origin-alpha", a.OriginID.ValueString())
	assert.Equal(t, "group", a.SubjectKind.ValueString())
	assert.Equal(t, "legacy-alpha", a.LegacyDescriptor.ValueString())
	assert.Equal(t, "user", subjects["vssgp.b"].SubjectKind.ValueString())
}

func TestGraphSubjectDataSource_Read_IDIsStableAcrossOrder(t *testing.T) {
	build := func(ds ...string) string {
		mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
		mock.EXPECT().LookupSubjects(gomock.Any(), gomock.Any()).Return(&map[string]graph.GraphSubject{
			"vssgp.a": graphSubjectFixture("vssgp.a", "alpha", "group"),
			"vssgp.b": graphSubjectFixture("vssgp.b", "beta", "group"),
		}, nil)
		_, got := runGraphSubjectDS(t, mock, ds...)
		return got.ID.ValueString()
	}
	assert.Equal(t, build("vssgp.a", "vssgp.b"), build("vssgp.b", "vssgp.a"))
}

func TestGraphSubjectDataSource_Read_UnresolvedDescriptorIsAnError(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().LookupSubjects(gomock.Any(), gomock.Any()).Return(&map[string]graph.GraphSubject{
		"vssgp.a": graphSubjectFixture("vssgp.a", "alpha", "group"),
	}, nil)
	resp, _ := runGraphSubjectDS(t, mock, "vssgp.a", "vssgp.missing")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "vssgp.missing")
}

func TestGraphSubjectDataSource_Read_APIErrorIsReturned(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().LookupSubjects(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ := runGraphSubjectDS(t, mock, "vssgp.a")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestGraphSubjectDataSource_Read_NilResponseIsAnError(t *testing.T) {
	mock := azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
	mock.EXPECT().LookupSubjects(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp, _ := runGraphSubjectDS(t, mock, "vssgp.a")
	require.True(t, resp.Diagnostics.HasError())
}

func TestGraphSubjectDataSource_Read_NoClient(t *testing.T) {
	d := &graphSubjectDataSource{}
	s := graphSubjectDSSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: graphSubjectDSConfig(t, "vssgp.a")}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
