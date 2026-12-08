//go:build all || resource_repositorypolicy_file_path_patterns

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

type filePathPatternsModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	Blocking         types.Bool   `tfsdk:"blocking"`
	RepositoryIDs    types.List   `tfsdk:"repository_ids"`
	FilepathPatterns types.List   `tfsdk:"filepath_patterns"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

func expandFilePathPatterns(ctx context.Context, m *filePathPatternsModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, filePathPatternsSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenFilePathPatterns(ctx context.Context, m *filePathPatternsModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, filePathPatternsSpec, m, pc, *projectID)
}

const filePathPatternTestProject = "11111111-1111-1111-1111-111111111111"

func filePathPatternTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewFilePathPatternsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func filePathPatternTestModel(patterns ...string) filePathPatternsModel {
	return filePathPatternsModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(filePathPatternTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		RepositoryIDs:       types.ListValueMust(types.StringType, nil),
		FilepathPatterns:    filePathPatternTestList(patterns),
		IsEnterpriseManaged: types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
	}
}

func filePathPatternTestList(values []string) types.List {
	l, d := types.ListValueFrom(context.Background(), types.StringType, values)
	if d.HasError() {
		panic(d)
	}
	return l
}

// filePathPatternTestAPI is the configuration the service returns after a write.
func filePathPatternTestAPI(id, revision int, patterns ...string) *policy.PolicyConfiguration {
	typeID := FilePathPattern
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
			"filenamePatterns": raw,
			"scope":            []interface{}{map[string]interface{}{"repositoryId": "22222222-2222-2222-2222-222222222222"}},
		},
	}
}

type filePathPatternTestHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newFilePathPatternTestHarness(t *testing.T) filePathPatternTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return filePathPatternTestHarness{
		r:      policytest.NewResource(filePathPatternsSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}),
		mock:   mock,
		schema: filePathPatternTestSchema(t),
	}
}

func (h filePathPatternTestHarness) state(t *testing.T, m filePathPatternsModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func TestUnitFilePathPatterns_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newFilePathPatternTestHarness(t)
	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return filePathPatternTestAPI(41, 1, "*.exe"), nil
		},
	)
	// A read straight after the write can serve the previous revision, so Create must not issue one.
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	plan := h.state(t, filePathPatternTestModel("*.exe"))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, []string{"*.exe"}, sent.Settings.(map[string]interface{})["filenamePatterns"])
	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)

	var got filePathPatternsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitFilePathPatterns_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newFilePathPatternTestHarness(t)
	written := filePathPatternTestAPI(41, 2, "/secrets/*")
	// The service stamps createdDate with the time of the write, not of creation.
	written.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC)}
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)
	// A stale read-back would still show revision 1; Update must not issue one.
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	prior := filePathPatternTestModel("*.exe")
	prior.ID = types.StringValue("41")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Ada Lovelace")
	prior.CreatedDate = types.StringValue("2026-12-04T09:30:00Z")
	next := prior
	next.FilepathPatterns = filePathPatternTestList([]string{"/secrets/*"})
	next.Revision = types.Int64Unknown()
	next.CreatedDate = types.StringUnknown()

	plan := h.state(t, next)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema, Raw: plan.Raw},
		State: h.state(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got filePathPatternsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Revision.ValueInt64(), "revision comes from the write response")
	assert.Equal(t, "2026-12-04T09:45:00Z", got.CreatedDate.ValueString(), "created_date follows the write response")
	var patterns []string
	require.False(t, got.FilepathPatterns.ElementsAs(context.Background(), &patterns, false).HasError())
	assert.Equal(t, []string{"/secrets/*"}, patterns)
}

func TestUnitFilePathPatterns_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	prior := filePathPatternTestModel("*.exe")
	prior.ID = types.StringValue("41")
	t.Run("404 removes the resource", func(t *testing.T) {
		h := newFilePathPatternTestHarness(t)
		code := 404
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
		h := newFilePathPatternTestHarness(t)
		code := 500
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestUnitFilePathPatterns_Flatten_ReportsAnIncompleteConfiguration(t *testing.T) {
	project := filePathPatternTestProject
	var m filePathPatternsModel
	noID := filePathPatternTestAPI(41, 1, "*.exe")
	noID.Id = nil
	assert.True(t, flattenFilePathPatterns(context.Background(), &m, noID, &project).HasError())
	assert.True(t, flattenFilePathPatterns(context.Background(), &m, nil, &project).HasError())

	// A configuration without patterns reads as an empty list, never a null one.
	empty := filePathPatternTestAPI(41, 1)
	require.False(t, flattenFilePathPatterns(context.Background(), &m, empty, &project).HasError())
	assert.False(t, m.FilepathPatterns.IsNull())
	assert.Empty(t, m.FilepathPatterns.Elements())

	// Fields the service omits read as empty values, not as a panic.
	bare := filePathPatternTestAPI(41, 1, "*.exe")
	bare.Revision, bare.CreatedBy, bare.CreatedDate, bare.IsEnterpriseManaged = nil, nil, nil, nil
	require.False(t, flattenFilePathPatterns(context.Background(), &m, bare, &project).HasError())
	assert.True(t, m.Revision.IsNull())
	assert.Equal(t, "", m.CreatedBy.ValueString())
	assert.Equal(t, "", m.CreatedDate.ValueString())
	assert.False(t, m.IsEnterpriseManaged.ValueBool())
}

func TestUnitFilePathPatterns_Expand_SendsEnterpriseFlagOnlyWhenSet(t *testing.T) {
	m := filePathPatternTestModel("*.exe")
	m.IsEnterpriseManaged = types.BoolUnknown()
	pc, _, diags := expandFilePathPatterns(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Nil(t, pc.IsEnterpriseManaged, "an unset flag keeps the service's value")

	m.IsEnterpriseManaged = types.BoolValue(false)
	pc, _, diags = expandFilePathPatterns(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, pc.IsEnterpriseManaged)
	assert.False(t, *pc.IsEnterpriseManaged)
}

func TestUnitFilePathPatterns_Schema_NewAttributes(t *testing.T) {
	attrs := filePathPatternTestSchema(t).Attributes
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

func filePathPatternTestDataSource(t *testing.T) (datasource.DataSource, *azdosdkmocks.MockPolicyClient, datasource.SchemaResponse) {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	ds := policytest.NewDataSource(filePathPatternsSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	var sresp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	return ds, mock, sresp
}

func filePathPatternTestDataRead(t *testing.T, ds datasource.DataSource, sresp datasource.SchemaResponse, id string) *datasource.ReadResponse {
	t.Helper()
	cfg := tfsdk.Config{Schema: sresp.Schema}
	st := tfsdk.State{Schema: sresp.Schema}
	in := filePathPatternsModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(filePathPatternTestProject),
		RepositoryIDs: types.ListNull(types.StringType), FilepathPatterns: types.ListNull(types.StringType),
	}
	require.False(t, st.Set(context.Background(), &in).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func TestUnitFilePathPatternsDataSource_DecodesTheSameAttributesAsTheResource(t *testing.T) {
	ds, mock, sresp := filePathPatternTestDataSource(t)
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(filePathPatternTestAPI(41, 5, "*.exe", "/secrets/*"), nil)
	resp := filePathPatternTestDataRead(t, ds, sresp, "41")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got filePathPatternsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
	assert.EqualValues(t, 5, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	var patterns, repos []string
	require.False(t, got.FilepathPatterns.ElementsAs(context.Background(), &patterns, false).HasError())
	assert.Equal(t, []string{"*.exe", "/secrets/*"}, patterns)
	require.False(t, got.RepositoryIDs.ElementsAs(context.Background(), &repos, false).HasError())
	assert.Equal(t, []string{"22222222-2222-2222-2222-222222222222"}, repos)
}

func TestUnitFilePathPatternsDataSource_RefusesBadInput(t *testing.T) {
	other := filePathPatternTestAPI(41, 1, "*.exe")
	otherType := PathLength
	other.Type = &policy.PolicyTypeRef{Id: &otherType}
	untyped := filePathPatternTestAPI(41, 1, "*.exe")
	untyped.Type = nil
	deleted := filePathPatternTestAPI(41, 1, "*.exe")
	deleted.IsDeleted = boolPtr(true)

	for name, pc := range map[string]*policy.PolicyConfiguration{
		"another policy type": other, "no type": untyped, "deleted": deleted, "nil": nil,
	} {
		t.Run(name, func(t *testing.T) {
			ds, mock, sresp := filePathPatternTestDataSource(t)
			mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, nil)
			assert.True(t, filePathPatternTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
		})
	}
	t.Run("not found", func(t *testing.T) {
		ds, mock, sresp := filePathPatternTestDataSource(t)
		code := 404
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := filePathPatternTestDataRead(t, ds, sresp, "41")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("server error", func(t *testing.T) {
		ds, mock, sresp := filePathPatternTestDataSource(t)
		code := 500
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		assert.True(t, filePathPatternTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
	})
	t.Run("id is not an integer", func(t *testing.T) {
		ds, _, sresp := filePathPatternTestDataSource(t)
		assert.True(t, filePathPatternTestDataRead(t, ds, sresp, "abc").Diagnostics.HasError())
	})
}
