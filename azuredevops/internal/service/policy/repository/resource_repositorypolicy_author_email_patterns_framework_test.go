//go:build all || resource_repositorypolicy_author_email_patterns

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase/policytest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// ── typed fixtures: the state of the resource as the tests write it ──────────

type authorEmailPatternsModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	RepositoryIDs       types.List   `tfsdk:"repository_ids"`
	AuthorEmailPatterns types.List   `tfsdk:"author_email_patterns"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

func expandAuthorEmailPatterns(ctx context.Context, m *authorEmailPatternsModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, authorEmailPatternsSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenAuthorEmailPatterns(ctx context.Context, m *authorEmailPatternsModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, authorEmailPatternsSpec, m, pc, *projectID)
}

const authorEmailTestProject = "11111111-1111-1111-1111-111111111111"

func authorEmailTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewAuthorEmailPatternsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func authorEmailTestModel(patterns ...string) authorEmailPatternsModel {
	return authorEmailPatternsModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(authorEmailTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		RepositoryIDs:       types.ListValueMust(types.StringType, nil),
		AuthorEmailPatterns: authorEmailTestList(patterns),
		IsEnterpriseManaged: types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
	}
}

func authorEmailTestList(values []string) types.List {
	l, d := types.ListValueFrom(context.Background(), types.StringType, values)
	if d.HasError() {
		panic(d)
	}
	return l
}

// authorEmailTestAPI is the configuration the service returns after a write.
func authorEmailTestAPI(id, revision int, patterns ...string) *policy.PolicyConfiguration {
	typeID := AuthorEmailPattern
	name := "Ada Lovelace"
	raw := make([]interface{}, len(patterns))
	for i, p := range patterns {
		raw[i] = p
	}
	return &policy.PolicyConfiguration{
		Id:                  &id,
		Revision:            &revision,
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           boolPtr(true),
		IsBlocking:          boolPtr(true),
		IsEnterpriseManaged: boolPtr(true),
		CreatedBy:           &webapi.IdentityRef{DisplayName: &name},
		CreatedDate:         &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Settings: map[string]interface{}{
			"authorEmailPatterns": raw,
			"scope":               []interface{}{map[string]interface{}{"repositoryId": "22222222-2222-2222-2222-222222222222"}},
		},
	}
}

type authorEmailTestHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newAuthorEmailTestHarness(t *testing.T) authorEmailTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return authorEmailTestHarness{
		r:      policytest.NewResource(authorEmailPatternsSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}),
		mock:   mock,
		schema: authorEmailTestSchema(t),
	}
}

func (h authorEmailTestHarness) state(t *testing.T, m authorEmailPatternsModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func TestUnitAuthorEmailPatterns_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newAuthorEmailTestHarness(t)
	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return authorEmailTestAPI(41, 1, "*@example.com"), nil
		},
	)
	// A read straight after the write can serve the previous revision, so Create must not issue one.
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	plan := h.state(t, authorEmailTestModel("*@example.com"))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, []string{"*@example.com"}, sent.Settings.(map[string]interface{})["authorEmailPatterns"])
	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)

	var got authorEmailPatternsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitAuthorEmailPatterns_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newAuthorEmailTestHarness(t)
	written := authorEmailTestAPI(41, 2, "*@example.org")
	// The service stamps createdDate with the time of the write, not of creation.
	written.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC)}
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)
	// A stale read-back would still show revision 1; Update must not issue one.
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	prior := authorEmailTestModel("*@example.com")
	prior.ID = types.StringValue("41")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Ada Lovelace")
	prior.CreatedDate = types.StringValue("2026-12-04T09:30:00Z")
	next := prior
	next.AuthorEmailPatterns = authorEmailTestList([]string{"*@example.org"})
	next.Revision = types.Int64Unknown()
	next.CreatedDate = types.StringUnknown()

	plan := h.state(t, next)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema, Raw: plan.Raw},
		State: h.state(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got authorEmailPatternsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Revision.ValueInt64(), "revision comes from the write response")
	assert.Equal(t, "2026-12-04T09:45:00Z", got.CreatedDate.ValueString(), "created_date follows the write response")
	var patterns []string
	require.False(t, got.AuthorEmailPatterns.ElementsAs(context.Background(), &patterns, false).HasError())
	assert.Equal(t, []string{"*@example.org"}, patterns)
}

func TestUnitAuthorEmailPatterns_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	prior := authorEmailTestModel("*@example.com")
	prior.ID = types.StringValue("41")
	t.Run("404 removes the resource", func(t *testing.T) {
		h := newAuthorEmailTestHarness(t)
		code := 404
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
		h := newAuthorEmailTestHarness(t)
		code := 500
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestUnitAuthorEmailPatterns_Flatten_ReportsAnIncompleteConfiguration(t *testing.T) {
	project := authorEmailTestProject
	var m authorEmailPatternsModel
	noID := authorEmailTestAPI(41, 1, "*@example.com")
	noID.Id = nil
	assert.True(t, flattenAuthorEmailPatterns(context.Background(), &m, noID, &project).HasError())
	assert.True(t, flattenAuthorEmailPatterns(context.Background(), &m, nil, &project).HasError())

	// A configuration without patterns reads as an empty list, never a null one.
	empty := authorEmailTestAPI(41, 1)
	require.False(t, flattenAuthorEmailPatterns(context.Background(), &m, empty, &project).HasError())
	assert.False(t, m.AuthorEmailPatterns.IsNull())
	assert.Empty(t, m.AuthorEmailPatterns.Elements())

	// Fields the service omits read as empty values, not as a panic.
	bare := authorEmailTestAPI(41, 1, "*@example.com")
	bare.Revision, bare.CreatedBy, bare.CreatedDate, bare.IsEnterpriseManaged = nil, nil, nil, nil
	require.False(t, flattenAuthorEmailPatterns(context.Background(), &m, bare, &project).HasError())
	assert.True(t, m.Revision.IsNull())
	assert.Equal(t, "", m.CreatedBy.ValueString())
	assert.Equal(t, "", m.CreatedDate.ValueString())
	assert.False(t, m.IsEnterpriseManaged.ValueBool())
}

func TestUnitAuthorEmailPatterns_Expand_SendsEnterpriseFlagOnlyWhenSet(t *testing.T) {
	m := authorEmailTestModel("*@example.com")
	m.IsEnterpriseManaged = types.BoolUnknown()
	pc, _, diags := expandAuthorEmailPatterns(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Nil(t, pc.IsEnterpriseManaged, "an unset flag keeps the service's value")

	m.IsEnterpriseManaged = types.BoolValue(false)
	pc, _, diags = expandAuthorEmailPatterns(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, pc.IsEnterpriseManaged)
	assert.False(t, *pc.IsEnterpriseManaged)
}

func TestUnitAuthorEmailPatterns_Schema_NewAttributes(t *testing.T) {
	attrs := authorEmailTestSchema(t).Attributes
	for _, name := range []string{"revision", "created_by", "created_date"} {
		a := attrs[name]
		require.NotNil(t, a, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
	}
	a := attrs["is_enterprise_managed"]
	require.NotNil(t, a)
	assert.True(t, a.IsOptional() && a.IsComputed())
}

// ── the data source ──────────────────────────────────────────────────────────

func authorEmailTestDataSource(t *testing.T) (datasource.DataSource, *azdosdkmocks.MockPolicyClient, datasource.SchemaResponse) {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	ds := policytest.NewDataSource(authorEmailPatternsSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	var sresp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	return ds, mock, sresp
}

func authorEmailTestDataRead(t *testing.T, ds datasource.DataSource, sresp datasource.SchemaResponse, id string) *datasource.ReadResponse {
	t.Helper()
	cfg := tfsdk.Config{Schema: sresp.Schema}
	st := tfsdk.State{Schema: sresp.Schema}
	in := authorEmailPatternsModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(authorEmailTestProject),
		RepositoryIDs: types.ListNull(types.StringType), AuthorEmailPatterns: types.ListNull(types.StringType),
	}
	require.False(t, st.Set(context.Background(), &in).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func TestUnitAuthorEmailPatternsDataSource_DecodesTheSameAttributesAsTheResource(t *testing.T) {
	ds, mock, sresp := authorEmailTestDataSource(t)
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(authorEmailTestAPI(41, 5, "*@example.com", "*@example.org"), nil)
	resp := authorEmailTestDataRead(t, ds, sresp, "41")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got authorEmailPatternsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
	assert.EqualValues(t, 5, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	var patterns, repos []string
	require.False(t, got.AuthorEmailPatterns.ElementsAs(context.Background(), &patterns, false).HasError())
	assert.Equal(t, []string{"*@example.com", "*@example.org"}, patterns)
	require.False(t, got.RepositoryIDs.ElementsAs(context.Background(), &repos, false).HasError())
	assert.Equal(t, []string{"22222222-2222-2222-2222-222222222222"}, repos)
}

func TestUnitAuthorEmailPatternsDataSource_RefusesBadInput(t *testing.T) {
	other := authorEmailTestAPI(41, 1, "*@example.com")
	otherType := PathLength
	other.Type = &policy.PolicyTypeRef{Id: &otherType}
	untyped := authorEmailTestAPI(41, 1, "*@example.com")
	untyped.Type = nil
	deleted := authorEmailTestAPI(41, 1, "*@example.com")
	deleted.IsDeleted = boolPtr(true)

	for name, pc := range map[string]*policy.PolicyConfiguration{
		"another policy type": other, "no type": untyped, "deleted": deleted, "nil": nil,
	} {
		t.Run(name, func(t *testing.T) {
			ds, mock, sresp := authorEmailTestDataSource(t)
			mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, nil)
			assert.True(t, authorEmailTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
		})
	}
	t.Run("not found", func(t *testing.T) {
		ds, mock, sresp := authorEmailTestDataSource(t)
		code := 404
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := authorEmailTestDataRead(t, ds, sresp, "41")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("server error", func(t *testing.T) {
		ds, mock, sresp := authorEmailTestDataSource(t)
		code := 500
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		assert.True(t, authorEmailTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
	})
	t.Run("id is not an integer", func(t *testing.T) {
		ds, _, sresp := authorEmailTestDataSource(t)
		assert.True(t, authorEmailTestDataRead(t, ds, sresp, "abc").Diagnostics.HasError())
	})
}
