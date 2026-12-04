//go:build all || graph

package graph

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/graphmembers"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// graphMembersFake is a scripted graphmembers.Client.
type graphMembersFake struct {
	get       func(*graphmembers.GetMemberArgs) (*graphmembers.Member, error)
	pages     []graphmembers.PagedMembers
	listErr   error
	listCalls []graphmembers.ListMembersArgs
	lookup    func(*graphmembers.LookupMembersArgs) (*map[string]graphmembers.Member, error)
}

func (f *graphMembersFake) GetMember(_ context.Context, a *graphmembers.GetMemberArgs) (*graphmembers.Member, error) {
	return f.get(a)
}

func (f *graphMembersFake) ListMembers(_ context.Context, a *graphmembers.ListMembersArgs) (*graphmembers.PagedMembers, error) {
	f.listCalls = append(f.listCalls, *a)
	if f.listErr != nil {
		return nil, f.listErr
	}
	i := len(f.listCalls) - 1
	if i >= len(f.pages) {
		i = len(f.pages) - 1
	}
	return &f.pages[i], nil
}

func (f *graphMembersFake) LookupMembers(_ context.Context, a *graphmembers.LookupMembersArgs) (*map[string]graphmembers.Member, error) {
	return f.lookup(a)
}

func graphMembersPtr(s string) *string { return &s }

func graphMembersMember(descriptor string) graphmembers.Member {
	return graphmembers.Member{
		Descriptor:       graphMembersPtr(descriptor),
		DisplayName:      graphMembersPtr("Name " + descriptor),
		Origin:           graphMembersPtr("vsts"),
		OriginId:         graphMembersPtr("oid-" + descriptor),
		SubjectKind:      graphMembersPtr("user"),
		Domain:           graphMembersPtr("Build"),
		MailAddress:      graphMembersPtr("m@example.invalid"),
		PrincipalName:    graphMembersPtr("pn-" + descriptor),
		LegacyDescriptor: graphMembersPtr("legacy-" + descriptor),
	}
}

func graphMembersPage(token string, descriptors ...string) graphmembers.PagedMembers {
	ms := []graphmembers.Member{}
	for _, d := range descriptors {
		ms = append(ms, graphMembersMember(d))
	}
	return graphmembers.PagedMembers{Members: &ms, ContinuationToken: token}
}

func graphMembersSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewGraphMembersDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func graphMembersNullModel() graphMembersDataSourceModel {
	itemType := types.ObjectType{AttrTypes: graphMembersItemAttrTypes}
	return graphMembersDataSourceModel{
		ID: types.StringNull(), Descriptor: types.StringNull(), Descriptors: types.SetNull(types.StringType),
		SubjectTypes: types.SetNull(types.StringType), ScopeDescriptor: types.StringNull(), Members: types.SetNull(itemType),
	}
}

func graphMembersConfig(t *testing.T, m graphMembersDataSourceModel) tfsdk.Config {
	t.Helper()
	s := graphMembersSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

func graphMembersStringSet(t *testing.T, vals ...string) types.Set {
	t.Helper()
	s, diags := types.SetValueFrom(context.Background(), types.StringType, vals)
	require.False(t, diags.HasError())
	return s
}

func runGraphMembers(t *testing.T, fake graphmembers.Client, cfg graphMembersDataSourceModel) (*datasource.ReadResponse, graphMembersDataSourceModel, []graphMembersItemModel) {
	t.Helper()
	d := &graphMembersDataSource{client: &client.AggregatedClient{GraphMembersClient: fake, Ctx: context.Background()}}
	s := graphMembersSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: graphMembersConfig(t, cfg)}, resp)
	var got graphMembersDataSourceModel
	var items []graphMembersItemModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		require.False(t, got.Members.ElementsAs(context.Background(), &items, false).HasError())
	}
	return resp, got, items
}

func TestGraphMembersDataSource_Schema(t *testing.T) {
	s := graphMembersSchema(t)
	for _, n := range []string{"descriptor", "descriptors", "subject_types", "scope_descriptor"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.False(t, s.Attributes[n].IsComputed(), n)
	}
	assert.True(t, s.Attributes["id"].IsComputed())
	members, ok := s.Attributes["members"].(dsschema.SetNestedAttribute)
	require.True(t, ok)
	assert.True(t, members.IsComputed())
	for _, n := range []string{
		"descriptor", "display_name", "origin", "origin_id", "subject_kind", "domain", "mail_address",
		"principal_name", "legacy_descriptor", "directory_alias", "is_deleted_in_origin", "meta_type",
	} {
		a, ok := members.NestedObject.Attributes[n]
		require.True(t, ok, n)
		assert.True(t, a.IsComputed(), n)
		assert.False(t, a.IsOptional(), n)
	}
	assert.Len(t, members.NestedObject.Attributes, len(graphMembersItemAttrTypes))
}

func TestGraphMembersDataSource_ConfigValidators(t *testing.T) {
	d := NewGraphMembersDataSource().(*graphMembersDataSource)
	invalid := func(m graphMembersDataSourceModel) bool {
		failed := false
		for _, v := range d.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: graphMembersConfig(t, m)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	none := graphMembersNullModel()
	assert.False(t, invalid(none), "no argument lists every member")

	one := graphMembersNullModel()
	one.Descriptor = types.StringValue("aad.a")
	assert.False(t, invalid(one))

	batch := graphMembersNullModel()
	batch.Descriptors = graphMembersStringSet(t, "aad.a")
	assert.False(t, invalid(batch))

	filtered := graphMembersNullModel()
	filtered.SubjectTypes = graphMembersStringSet(t, "svc")
	filtered.ScopeDescriptor = types.StringValue("scp.x")
	assert.False(t, invalid(filtered), "subject_types and scope_descriptor combine")

	for name, mutate := range map[string]func(*graphMembersDataSourceModel){
		"descriptor+descriptors": func(m *graphMembersDataSourceModel) {
			m.Descriptor = types.StringValue("a")
			m.Descriptors = graphMembersStringSet(t, "b")
		},
		"descriptor+subject_types": func(m *graphMembersDataSourceModel) {
			m.Descriptor = types.StringValue("a")
			m.SubjectTypes = graphMembersStringSet(t, "svc")
		},
		"descriptor+scope_descriptor": func(m *graphMembersDataSourceModel) {
			m.Descriptor = types.StringValue("a")
			m.ScopeDescriptor = types.StringValue("scp.x")
		},
		"descriptors+subject_types": func(m *graphMembersDataSourceModel) {
			m.Descriptors = graphMembersStringSet(t, "b")
			m.SubjectTypes = graphMembersStringSet(t, "svc")
		},
		"descriptors+scope_descriptor": func(m *graphMembersDataSourceModel) {
			m.Descriptors = graphMembersStringSet(t, "b")
			m.ScopeDescriptor = types.StringValue("scp.x")
		},
	} {
		m := graphMembersNullModel()
		mutate(&m)
		assert.True(t, invalid(m), name)
	}
}

func TestGraphMembersDataSource_ReadOne(t *testing.T) {
	var asked string
	fake := &graphMembersFake{get: func(a *graphmembers.GetMemberArgs) (*graphmembers.Member, error) {
		asked = *a.MemberDescriptor
		m := graphMembersMember("aad.one")
		m.DirectoryAlias = graphMembersPtr("alias")
		m.IsDeletedInOrigin = new(bool)
		m.MetaType = graphMembersPtr("guest")
		return &m, nil
	}}
	cfg := graphMembersNullModel()
	cfg.Descriptor = types.StringValue("aad.one")
	resp, got, items := runGraphMembers(t, fake, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "aad.one", asked)
	assert.Equal(t, "aad.one", got.ID.ValueString())
	require.Len(t, items, 1)
	it := items[0]
	assert.Equal(t, "aad.one", it.Descriptor.ValueString())
	assert.Equal(t, "Name aad.one", it.DisplayName.ValueString())
	assert.Equal(t, "vsts", it.Origin.ValueString())
	assert.Equal(t, "oid-aad.one", it.OriginID.ValueString())
	assert.Equal(t, "user", it.SubjectKind.ValueString())
	assert.Equal(t, "Build", it.Domain.ValueString())
	assert.Equal(t, "m@example.invalid", it.MailAddress.ValueString())
	assert.Equal(t, "pn-aad.one", it.PrincipalName.ValueString())
	assert.Equal(t, "legacy-aad.one", it.LegacyDescriptor.ValueString())
	assert.Equal(t, "alias", it.DirectoryAlias.ValueString())
	assert.False(t, it.IsDeletedInOrigin.IsNull())
	assert.False(t, it.IsDeletedInOrigin.ValueBool())
	assert.Equal(t, "guest", it.MetaType.ValueString())
}

func TestGraphMembersDataSource_ReadOne_AadFieldsAreNullWhenAbsent(t *testing.T) {
	fake := &graphMembersFake{get: func(*graphmembers.GetMemberArgs) (*graphmembers.Member, error) {
		m := graphMembersMember("svc.1")
		return &m, nil
	}}
	cfg := graphMembersNullModel()
	cfg.Descriptor = types.StringValue("svc.1")
	_, _, items := runGraphMembers(t, fake, cfg)
	require.Len(t, items, 1)
	assert.True(t, items[0].DirectoryAlias.IsNull())
	assert.True(t, items[0].IsDeletedInOrigin.IsNull())
	assert.True(t, items[0].MetaType.IsNull())
}

func TestGraphMembersDataSource_ReadOne_NotFoundIsAnError(t *testing.T) {
	status := http.StatusNotFound
	fake := &graphMembersFake{get: func(*graphmembers.GetMemberArgs) (*graphmembers.Member, error) {
		return nil, azuredevops.WrappedError{StatusCode: &status}
	}}
	cfg := graphMembersNullModel()
	cfg.Descriptor = types.StringValue("aad.gone")
	resp, _, _ := runGraphMembers(t, fake, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Detail(), `"aad.gone" not found`)
}

func TestGraphMembersDataSource_ReadOne_OtherErrorsAreReturned(t *testing.T) {
	fake := &graphMembersFake{get: func(*graphmembers.GetMemberArgs) (*graphmembers.Member, error) {
		return nil, errors.New("boom")
	}}
	cfg := graphMembersNullModel()
	cfg.Descriptor = types.StringValue("aad.x")
	resp, _, _ := runGraphMembers(t, fake, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Detail(), "boom")
	assert.NotContains(t, resp.Diagnostics[0].Detail(), "not found")
}

func TestGraphMembersDataSource_Lookup(t *testing.T) {
	var asked []string
	fake := &graphMembersFake{lookup: func(a *graphmembers.LookupMembersArgs) (*map[string]graphmembers.Member, error) {
		asked = *a.Descriptors
		out := map[string]graphmembers.Member{"aad.b": graphMembersMember("aad.b"), "aad.a": graphMembersMember("aad.a")}
		return &out, nil
	}}
	cfg := graphMembersNullModel()
	cfg.Descriptors = graphMembersStringSet(t, "aad.a", "aad.b", "aad.missing")
	resp, got, items := runGraphMembers(t, fake, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.ElementsMatch(t, []string{"aad.a", "aad.b", "aad.missing"}, asked)
	require.Len(t, items, 2, "an unresolved descriptor is omitted")
	assert.Contains(t, got.ID.ValueString(), "members#")
}

func TestGraphMembersDataSource_Lookup_ErrorIsReturned(t *testing.T) {
	fake := &graphMembersFake{lookup: func(*graphmembers.LookupMembersArgs) (*map[string]graphmembers.Member, error) {
		return nil, errors.New("lookup failed")
	}}
	cfg := graphMembersNullModel()
	cfg.Descriptors = graphMembersStringSet(t, "aad.a")
	resp, _, _ := runGraphMembers(t, fake, cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Detail(), "lookup failed")
}

func TestGraphMembersDataSource_ListPagesAndPassesFilters(t *testing.T) {
	fake := &graphMembersFake{pages: []graphmembers.PagedMembers{
		graphMembersPage("t1", "svc.b", "svc.a"),
		graphMembersPage("t2", "svc.c"),
		graphMembersPage("", "svc.d"),
	}}
	cfg := graphMembersNullModel()
	cfg.SubjectTypes = graphMembersStringSet(t, "svc")
	cfg.ScopeDescriptor = types.StringValue("scp.x")
	resp, got, items := runGraphMembers(t, fake, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, items, 4)
	require.Len(t, fake.listCalls, 3)
	assert.Nil(t, fake.listCalls[0].ContinuationToken)
	assert.Equal(t, "t1", *fake.listCalls[1].ContinuationToken)
	assert.Equal(t, "t2", *fake.listCalls[2].ContinuationToken)
	for _, c := range fake.listCalls {
		assert.Equal(t, []string{"svc"}, *c.SubjectTypes)
		assert.Equal(t, "scp.x", *c.ScopeDescriptor)
	}
	assert.Contains(t, got.ID.ValueString(), "members#")
}

func TestGraphMembersDataSource_ListIDIsStable(t *testing.T) {
	read := func(order ...string) string {
		fake := &graphMembersFake{pages: []graphmembers.PagedMembers{graphMembersPage("", order...)}}
		_, got, _ := runGraphMembers(t, fake, graphMembersNullModel())
		return got.ID.ValueString()
	}
	assert.Equal(t, read("a", "b", "c"), read("c", "a", "b"))
	assert.NotEqual(t, read("a", "b"), read("a", "b", "c"))
}

func TestGraphMembersDataSource_ListEmpty(t *testing.T) {
	fake := &graphMembersFake{pages: []graphmembers.PagedMembers{graphMembersPage("")}}
	resp, got, items := runGraphMembers(t, fake, graphMembersNullModel())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, items)
	assert.False(t, got.Members.IsNull())
	assert.Nil(t, fake.listCalls[0].SubjectTypes)
	assert.Nil(t, fake.listCalls[0].ScopeDescriptor)
}

func TestGraphMembersDataSource_ListErrorIsReturned(t *testing.T) {
	fake := &graphMembersFake{listErr: errors.New("list failed")}
	resp, _, _ := runGraphMembers(t, fake, graphMembersNullModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Detail(), "list failed")
}

func TestGraphMembersDataSource_ListRepeatedTokenIsAnError(t *testing.T) {
	fake := &graphMembersFake{pages: []graphmembers.PagedMembers{graphMembersPage("same", "svc.a")}}
	resp, _, _ := runGraphMembers(t, fake, graphMembersNullModel())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics[0].Detail(), "repeated continuation token")
}

func TestGraphMembersDataSource_ClientNotConfigured(t *testing.T) {
	d := &graphMembersDataSource{}
	s := graphMembersSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: graphMembersConfig(t, graphMembersNullModel())}, resp)
	require.True(t, resp.Diagnostics.HasError())
}
