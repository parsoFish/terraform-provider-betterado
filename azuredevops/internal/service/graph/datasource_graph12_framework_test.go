//go:build all || graph

package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	graphapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// graph12Run reads data source ds with the given config values (every other
// attribute null) and returns the response.
func graph12Run(t *testing.T, ds datasource.DataSource, mock *azdosdkmocks.MockGraphClient, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var sresp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError())
	objType, ok := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		vals[name] = v
	}
	raw := tftypes.NewValue(objType, vals)

	if c, ok := ds.(datasource.DataSourceWithConfigure); ok {
		var cresp datasource.ConfigureResponse
		c.Configure(ctx, datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{GraphClient: mock, Ctx: ctx}}, &cresp)
		require.False(t, cresp.Diagnostics.HasError())
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: raw}}, resp)
	return resp
}

func graph12Str(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

func graph12StringSet(vals ...string) tftypes.Value {
	elems := make([]tftypes.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, graph12Str(v))
	}
	return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, elems)
}

func graph12Mock(t *testing.T) *azdosdkmocks.MockGraphClient {
	t.Helper()
	return azdosdkmocks.NewMockGraphClient(gomock.NewController(t))
}

// graph12Validate runs the attribute's validators of a data source schema on one config value.
func graph12Validate(t *testing.T, ds datasource.DataSource, attrName string, value types.String) bool {
	t.Helper()
	var sresp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	strAttr, ok := sresp.Schema.Attributes[attrName].(interface{ StringValidators() []validator.String })
	require.True(t, ok, attrName)
	failed := false
	for _, v := range strAttr.StringValidators() {
		r := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, r)
		failed = failed || r.Diagnostics.HasError()
	}
	return failed
}

// ── betterado_graph_subjects (graph-109, graph-139, graph-140, graph-141) ──────

func TestGraphSubjectsDataSource_Schema(t *testing.T) {
	var resp datasource.SchemaResponse
	NewGraphSubjectsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	a := resp.Schema.Attributes
	assert.True(t, a["query"].IsRequired())
	assert.True(t, a["scope_descriptor"].IsOptional())
	assert.True(t, a["subject_kind"].IsOptional())
	assert.True(t, a["subjects"].IsComputed())
	assert.True(t, a["id"].IsComputed())
}

func TestGraphSubjectsDataSource_QueryRejectsEmpty(t *testing.T) {
	ds := NewGraphSubjectsDataSource()
	assert.True(t, graph12Validate(t, ds, "query", types.StringValue("")))
	assert.False(t, graph12Validate(t, ds, "query", types.StringValue("proj")))
}

func TestGraphSubjectsDataSource_SubjectKindRejectsUnknownKind(t *testing.T) {
	var sresp datasource.SchemaResponse
	NewGraphSubjectsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	setAttr, ok := sresp.Schema.Attributes["subject_kind"].(interface{ SetValidators() []validator.Set })
	require.True(t, ok)
	check := func(kinds ...string) bool {
		elems := make([]types.String, 0, len(kinds))
		for _, k := range kinds {
			elems = append(elems, types.StringValue(k))
		}
		set, diags := types.SetValueFrom(context.Background(), types.StringType, elems)
		require.False(t, diags.HasError())
		failed := false
		for _, v := range setAttr.SetValidators() {
			r := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{ConfigValue: set}, r)
			failed = failed || r.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, check("User"))
	assert.False(t, check("User", "Group"))
	assert.True(t, check("Team"))
	assert.True(t, check())
}

func TestGraphSubjectsDataSource_Read_SendsEveryFilterAndFlattens(t *testing.T) {
	mock := graph12Mock(t)
	var sent graphapi.GraphSubjectQuery
	mock.EXPECT().QuerySubjects(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graphapi.QuerySubjectsArgs) (*[]graphapi.GraphSubject, error) {
			sent = *args.SubjectQuery
			return &[]graphapi.GraphSubject{
				{
					Descriptor: converter.String("vssgp.AAA"), DisplayName: converter.String("[proj]\\Readers"),
					Origin: converter.String("vsts"), OriginId: converter.String("o-1"), SubjectKind: converter.String("group"),
				},
				{Descriptor: converter.String("aad.BBB"), DisplayName: converter.String("Rea Der")},
			}, nil
		},
	)

	resp := graph12Run(t, NewGraphSubjectsDataSource(), mock, map[string]tftypes.Value{
		"query":            graph12Str("rea"),
		"scope_descriptor": graph12Str("scp.XYZ"),
		"subject_kind":     graph12StringSet("Group"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.Query)
	assert.Equal(t, "rea", *sent.Query)
	require.NotNil(t, sent.ScopeDescriptor)
	assert.Equal(t, "scp.XYZ", *sent.ScopeDescriptor)
	require.NotNil(t, sent.SubjectKind)
	assert.Equal(t, []string{"Group"}, *sent.SubjectKind)

	var got graphSubjectsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.NotEmpty(t, got.ID.ValueString())
	var items []graphSubjectsListItemModel
	require.False(t, got.Subjects.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 2)
	byDescriptor := map[string]graphSubjectsListItemModel{}
	for _, it := range items {
		byDescriptor[it.Descriptor.ValueString()] = it
	}
	g := byDescriptor["vssgp.AAA"]
	assert.Equal(t, "[proj]\\Readers", g.DisplayName.ValueString())
	assert.Equal(t, "vsts", g.Origin.ValueString())
	assert.Equal(t, "o-1", g.OriginID.ValueString())
	assert.Equal(t, "group", g.SubjectKind.ValueString())
}

func TestGraphSubjectsDataSource_Read_OmitsUnsetFilters(t *testing.T) {
	mock := graph12Mock(t)
	var sent graphapi.GraphSubjectQuery
	mock.EXPECT().QuerySubjects(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graphapi.QuerySubjectsArgs) (*[]graphapi.GraphSubject, error) {
			sent = *args.SubjectQuery
			return &[]graphapi.GraphSubject{}, nil
		},
	)
	resp := graph12Run(t, NewGraphSubjectsDataSource(), mock, map[string]tftypes.Value{"query": graph12Str("zz")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, sent.ScopeDescriptor)
	assert.Nil(t, sent.SubjectKind)

	var got graphSubjectsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Subjects.IsNull(), "no match is an empty set, not null")
	assert.Empty(t, got.Subjects.Elements())
}

func TestGraphSubjectsDataSource_Read_APIErrorIsADiagnostic(t *testing.T) {
	mock := graph12Mock(t)
	mock.EXPECT().QuerySubjects(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := graph12Run(t, NewGraphSubjectsDataSource(), mock, map[string]tftypes.Value{"query": graph12Str("zz")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── betterado_service_principals (graph-091, graph-142, graph-143) ─────────────

func TestServicePrincipalsListDataSource_Schema(t *testing.T) {
	var resp datasource.SchemaResponse
	NewServicePrincipalsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.Schema.Attributes["scope_descriptor"].IsOptional())
	assert.True(t, resp.Schema.Attributes["service_principals"].IsComputed())
	assert.True(t, resp.Schema.Attributes["id"].IsComputed())
}

func graph12SP(descriptor, name string) graphapi.GraphServicePrincipal {
	return graphapi.GraphServicePrincipal{
		Descriptor: converter.String(descriptor), DisplayName: converter.String(name),
		Origin: converter.String("aad"), OriginId: converter.String("oid-" + name), SubjectKind: converter.String("servicePrincipal"),
		Domain: converter.String("tenant"), MailAddress: converter.String(name + "@example.invalid"),
		PrincipalName: converter.String("pn-" + name), DirectoryAlias: converter.String("alias-" + name),
		MetaType: converter.String("member"), ApplicationId: converter.String("app-" + name),
		IsDeletedInOrigin: converter.Bool(true),
	}
}

func TestServicePrincipalsListDataSource_Read_PagesAndFlattensEveryField(t *testing.T) {
	mock := graph12Mock(t)
	var calls []graphapi.ListServicePrincipalsArgs
	pages := []*graphapi.PagedGraphServicePrincipals{
		{GraphServicePrincipals: &[]graphapi.GraphServicePrincipal{graph12SP("aad.1", "one")}, ContinuationToken: &[]string{"tok-1"}},
		{GraphServicePrincipals: &[]graphapi.GraphServicePrincipal{graph12SP("aad.2", "two")}, ContinuationToken: &[]string{""}},
	}
	mock.EXPECT().ListServicePrincipals(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args graphapi.ListServicePrincipalsArgs) (*graphapi.PagedGraphServicePrincipals, error) {
			calls = append(calls, args)
			return pages[len(calls)-1], nil
		},
	).Times(2)

	resp := graph12Run(t, NewServicePrincipalsDataSource(), mock, map[string]tftypes.Value{"scope_descriptor": graph12Str("scp.A")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, calls, 2)
	require.NotNil(t, calls[0].ScopeDescriptor)
	assert.Equal(t, "scp.A", *calls[0].ScopeDescriptor)
	assert.Nil(t, calls[0].ContinuationToken)
	require.NotNil(t, calls[1].ContinuationToken)
	assert.Equal(t, "tok-1", *calls[1].ContinuationToken)

	var got servicePrincipalsListModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	var items []servicePrincipalsListItemModel
	require.False(t, got.ServicePrincipals.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 2)
	first := items[0]
	if first.Descriptor.ValueString() != "aad.1" {
		first = items[1]
	}
	assert.Equal(t, "one", first.DisplayName.ValueString())
	assert.Equal(t, "aad", first.Origin.ValueString())
	assert.Equal(t, "oid-one", first.OriginID.ValueString())
	assert.Equal(t, "servicePrincipal", first.SubjectKind.ValueString())
	assert.Equal(t, "tenant", first.Domain.ValueString())
	assert.Equal(t, "one@example.invalid", first.MailAddress.ValueString())
	assert.Equal(t, "pn-one", first.PrincipalName.ValueString())
	assert.Equal(t, "alias-one", first.DirectoryAlias.ValueString())
	assert.Equal(t, "member", first.MetaType.ValueString())
	assert.Equal(t, "app-one", first.ApplicationID.ValueString())
	assert.True(t, first.IsDeletedInOrigin.ValueBool())
}

func TestServicePrincipalsListDataSource_Read_EmptyListIsAnEmptySet(t *testing.T) {
	mock := graph12Mock(t)
	mock.EXPECT().ListServicePrincipals(gomock.Any(), gomock.Any()).Return(
		&graphapi.PagedGraphServicePrincipals{GraphServicePrincipals: &[]graphapi.GraphServicePrincipal{}, ContinuationToken: &[]string{""}}, nil,
	)
	resp := graph12Run(t, NewServicePrincipalsDataSource(), mock, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got servicePrincipalsListModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.ServicePrincipals.IsNull())
	assert.Empty(t, got.ServicePrincipals.Elements())
	assert.NotEmpty(t, got.ID.ValueString())
}

func TestServicePrincipalsListDataSource_Read_RepeatedTokenFails(t *testing.T) {
	mock := graph12Mock(t)
	mock.EXPECT().ListServicePrincipals(gomock.Any(), gomock.Any()).Return(
		&graphapi.PagedGraphServicePrincipals{GraphServicePrincipals: &[]graphapi.GraphServicePrincipal{}, ContinuationToken: &[]string{"same"}}, nil,
	).Times(2)
	resp := graph12Run(t, NewServicePrincipalsDataSource(), mock, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "twice")
}

func TestServicePrincipalsListDataSource_Read_APIErrorIsADiagnostic(t *testing.T) {
	mock := graph12Mock(t)
	mock.EXPECT().ListServicePrincipals(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := graph12Run(t, NewServicePrincipalsDataSource(), mock, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ── betterado_membership_state (graph-043, graph-044) ──────────────────────────

func TestMembershipStateDataSource_Schema(t *testing.T) {
	var resp datasource.SchemaResponse
	NewMembershipStateDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.Schema.Attributes["descriptor"].IsRequired())
	assert.True(t, resp.Schema.Attributes["active"].IsComputed())
	assert.True(t, resp.Schema.Attributes["id"].IsComputed())
	assert.True(t, graph12Validate(t, NewMembershipStateDataSource(), "descriptor", types.StringValue("")))
}

func TestMembershipStateDataSource_Read_ReportsBothStates(t *testing.T) {
	for _, active := range []bool{true, false} {
		mock := graph12Mock(t)
		var sent string
		mock.EXPECT().GetMembershipState(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args graphapi.GetMembershipStateArgs) (*graphapi.GraphMembershipState, error) {
				sent = *args.SubjectDescriptor
				return &graphapi.GraphMembershipState{Active: converter.Bool(active)}, nil
			},
		)
		resp := graph12Run(t, NewMembershipStateDataSource(), mock, map[string]tftypes.Value{"descriptor": graph12Str("aad.ABC")})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "aad.ABC", sent)
		var got membershipStateDataSourceModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "aad.ABC", got.ID.ValueString())
		assert.Equal(t, active, got.Active.ValueBool())
	}
}

func TestMembershipStateDataSource_Read_ErrorsAreDiagnostics(t *testing.T) {
	mock := graph12Mock(t)
	mock.EXPECT().GetMembershipState(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := graph12Run(t, NewMembershipStateDataSource(), mock, map[string]tftypes.Value{"descriptor": graph12Str("aad.ABC")})
	require.True(t, resp.Diagnostics.HasError())

	mock = graph12Mock(t)
	mock.EXPECT().GetMembershipState(gomock.Any(), gomock.Any()).Return(&graphapi.GraphMembershipState{}, nil)
	resp = graph12Run(t, NewMembershipStateDataSource(), mock, map[string]tftypes.Value{"descriptor": graph12Str("aad.ABC")})
	require.True(t, resp.Diagnostics.HasError(), "a missing active flag is not read as false")
}
