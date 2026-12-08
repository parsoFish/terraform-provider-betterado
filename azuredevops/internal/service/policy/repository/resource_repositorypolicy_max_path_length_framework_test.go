//go:build all || resource_repositorypolicy_max_path_length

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

type maxPathLengthModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	Enabled       types.Bool   `tfsdk:"enabled"`
	Blocking      types.Bool   `tfsdk:"blocking"`
	RepositoryIDs types.List   `tfsdk:"repository_ids"`
	MaxPathLength types.Int64  `tfsdk:"max_path_length"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

func expandMaxPathLength(ctx context.Context, m *maxPathLengthModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, maxPathLengthSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenMaxPathLength(ctx context.Context, m *maxPathLengthModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, maxPathLengthSpec, m, pc, *projectID)
}

const maxPathLengthTestProject = "11111111-1111-1111-1111-111111111111"

func maxPathLengthTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewMaxPathLengthResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func maxPathLengthTestModel(length int64) maxPathLengthModel {
	return maxPathLengthModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(maxPathLengthTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		RepositoryIDs:       types.ListValueMust(types.StringType, nil),
		MaxPathLength:       types.Int64Value(length),
		IsEnterpriseManaged: types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
	}
}

// maxPathLengthTestAPI is the configuration the service returns after a write.
func maxPathLengthTestAPI(id, revision int, length float64) *policy.PolicyConfiguration {
	typeID := PathLength
	name := "Ada Lovelace"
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
			"maxPathLength": length,
			"scope":         []interface{}{map[string]interface{}{"repositoryId": "22222222-2222-2222-2222-222222222222"}},
		},
	}
}

type maxPathLengthTestHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newMaxPathLengthTestHarness(t *testing.T) maxPathLengthTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return maxPathLengthTestHarness{
		r:      policytest.NewResource(maxPathLengthSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}),
		mock:   mock,
		schema: maxPathLengthTestSchema(t),
	}
}

func (h maxPathLengthTestHarness) state(t *testing.T, m maxPathLengthModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func TestUnitMaxPathLength_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newMaxPathLengthTestHarness(t)
	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return maxPathLengthTestAPI(41, 1, 300), nil
		},
	)
	// A read straight after the write can serve the previous revision, so Create must not issue one.
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	plan := h.state(t, maxPathLengthTestModel(300))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.EqualValues(t, int64(300), sent.Settings.(map[string]interface{})["maxPathLength"])
	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)

	var got maxPathLengthModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
	assert.EqualValues(t, 300, got.MaxPathLength.ValueInt64())
}

func TestUnitMaxPathLength_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newMaxPathLengthTestHarness(t)
	written := maxPathLengthTestAPI(41, 2, 1000)
	// The service stamps createdDate with the time of the write, not of creation.
	written.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC)}
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	prior := maxPathLengthTestModel(300)
	prior.ID = types.StringValue("41")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Ada Lovelace")
	prior.CreatedDate = types.StringValue("2026-12-04T09:30:00Z")
	next := prior
	next.MaxPathLength = types.Int64Value(1000)
	next.Revision = types.Int64Unknown()
	next.CreatedDate = types.StringUnknown()

	plan := h.state(t, next)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema, Raw: plan.Raw},
		State: h.state(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got maxPathLengthModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Revision.ValueInt64(), "revision comes from the write response")
	assert.Equal(t, "2026-12-04T09:45:00Z", got.CreatedDate.ValueString(), "created_date follows the write response")
	assert.EqualValues(t, 1000, got.MaxPathLength.ValueInt64())
}

func TestUnitMaxPathLength_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	prior := maxPathLengthTestModel(300)
	prior.ID = types.StringValue("41")
	t.Run("404 removes the resource", func(t *testing.T) {
		h := newMaxPathLengthTestHarness(t)
		code := 404
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
		h := newMaxPathLengthTestHarness(t)
		code := 500
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestUnitMaxPathLength_Flatten_ReportsMalformedConfigurations(t *testing.T) {
	project := maxPathLengthTestProject
	var m maxPathLengthModel
	require.False(t, flattenMaxPathLength(context.Background(), &m, maxPathLengthTestAPI(41, 1, 260), &project).HasError())
	assert.EqualValues(t, 260, m.MaxPathLength.ValueInt64())

	noLength := maxPathLengthTestAPI(41, 1, 260)
	delete(noLength.Settings.(map[string]interface{}), "maxPathLength")
	assert.True(t, flattenMaxPathLength(context.Background(), &m, noLength, &project).HasError(), "a configuration without a length is reported")

	noID := maxPathLengthTestAPI(41, 1, 260)
	noID.Id = nil
	assert.True(t, flattenMaxPathLength(context.Background(), &m, noID, &project).HasError())
	assert.True(t, flattenMaxPathLength(context.Background(), &m, nil, &project).HasError())

	bare := maxPathLengthTestAPI(41, 1, 260)
	bare.IsEnterpriseManaged, bare.CreatedBy, bare.CreatedDate, bare.Revision = nil, nil, nil, nil
	require.False(t, flattenMaxPathLength(context.Background(), &m, bare, &project).HasError())
	assert.False(t, m.IsEnterpriseManaged.ValueBool())
	assert.True(t, m.Revision.IsNull())
	assert.Equal(t, "", m.CreatedBy.ValueString())
}

func TestUnitMaxPathLength_Expand_SendsEnterpriseFlagOnlyWhenSet(t *testing.T) {
	m := maxPathLengthTestModel(10)
	m.IsEnterpriseManaged = types.BoolUnknown()
	pc, _, diags := expandMaxPathLength(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Nil(t, pc.IsEnterpriseManaged, "an unset flag keeps the service's value")

	m.IsEnterpriseManaged = types.BoolValue(false)
	pc, _, diags = expandMaxPathLength(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, pc.IsEnterpriseManaged)
	assert.False(t, *pc.IsEnterpriseManaged)
}

func TestUnitMaxPathLength_Schema_NewAttributes(t *testing.T) {
	attrs := maxPathLengthTestSchema(t).Attributes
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

func maxPathLengthTestDataSource(t *testing.T) (datasource.DataSource, *azdosdkmocks.MockPolicyClient, datasource.SchemaResponse) {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	ds := policytest.NewDataSource(maxPathLengthSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	var sresp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	return ds, mock, sresp
}

func maxPathLengthTestDataRead(t *testing.T, ds datasource.DataSource, sresp datasource.SchemaResponse, id string) *datasource.ReadResponse {
	t.Helper()
	cfg := tfsdk.Config{Schema: sresp.Schema}
	st := tfsdk.State{Schema: sresp.Schema}
	in := maxPathLengthModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(maxPathLengthTestProject),
		RepositoryIDs: types.ListNull(types.StringType),
	}
	require.False(t, st.Set(context.Background(), &in).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func TestUnitMaxPathLengthDataSource_DecodesTheSameAttributesAsTheResource(t *testing.T) {
	ds, mock, sresp := maxPathLengthTestDataSource(t)
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(maxPathLengthTestAPI(41, 5, 400), nil)
	resp := maxPathLengthTestDataRead(t, ds, sresp, "41")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got maxPathLengthModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 400, got.MaxPathLength.ValueInt64())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
	assert.EqualValues(t, 5, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	var repos []string
	require.False(t, got.RepositoryIDs.ElementsAs(context.Background(), &repos, false).HasError())
	assert.Equal(t, []string{"22222222-2222-2222-2222-222222222222"}, repos)
}

func TestUnitMaxPathLengthDataSource_RefusesBadInput(t *testing.T) {
	other := maxPathLengthTestAPI(41, 1, 260)
	otherType := FileSize
	other.Type = &policy.PolicyTypeRef{Id: &otherType}
	untyped := maxPathLengthTestAPI(41, 1, 260)
	untyped.Type = nil
	deleted := maxPathLengthTestAPI(41, 1, 260)
	deleted.IsDeleted = boolPtr(true)

	for name, pc := range map[string]*policy.PolicyConfiguration{
		"another policy type": other, "no type": untyped, "deleted": deleted, "nil": nil,
	} {
		t.Run(name, func(t *testing.T) {
			ds, mock, sresp := maxPathLengthTestDataSource(t)
			mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, nil)
			assert.True(t, maxPathLengthTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
		})
	}
	t.Run("not found", func(t *testing.T) {
		ds, mock, sresp := maxPathLengthTestDataSource(t)
		code := 404
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := maxPathLengthTestDataRead(t, ds, sresp, "41")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("server error", func(t *testing.T) {
		ds, mock, sresp := maxPathLengthTestDataSource(t)
		code := 500
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		assert.True(t, maxPathLengthTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
	})
	t.Run("id is not an integer", func(t *testing.T) {
		ds, _, sresp := maxPathLengthTestDataSource(t)
		assert.True(t, maxPathLengthTestDataRead(t, ds, sresp, "abc").Diagnostics.HasError())
	})
}
