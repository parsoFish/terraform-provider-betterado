//go:build all || resource_repositorypolicy_max_file_size

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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

type maxFileSizeModel struct {
	ID            types.String  `tfsdk:"id"`
	ProjectID     types.String  `tfsdk:"project_id"`
	Enabled       types.Bool    `tfsdk:"enabled"`
	Blocking      types.Bool    `tfsdk:"blocking"`
	RepositoryIDs types.List    `tfsdk:"repository_ids"`
	MaxFileSize   types.Float64 `tfsdk:"max_file_size"`

	UseUncompressedSize types.Bool   `tfsdk:"use_uncompressed_size"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

func expandMaxFileSize(ctx context.Context, m *maxFileSizeModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, maxFileSizeSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenMaxFileSize(ctx context.Context, m *maxFileSizeModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, maxFileSizeSpec, m, pc, *projectID)
}

const maxFileSizeTestProject = "11111111-1111-1111-1111-111111111111"

func maxFileSizeTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewMaxFileSizeResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func maxFileSizeTestModel(sizeMiB float64) maxFileSizeModel {
	return maxFileSizeModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(maxFileSizeTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		RepositoryIDs:       types.ListValueMust(types.StringType, nil),
		MaxFileSize:         types.Float64Value(sizeMiB),
		UseUncompressedSize: types.BoolValue(true),
		IsEnterpriseManaged: types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
	}
}

// maxFileSizeTestAPI is the configuration the service returns after a write.
func maxFileSizeTestAPI(id, revision int, sizeBytes float64) *policy.PolicyConfiguration {
	typeID := FileSize
	return &policy.PolicyConfiguration{
		Id:                  &id,
		Revision:            &revision,
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           boolPtr(true),
		IsBlocking:          boolPtr(true),
		IsEnterpriseManaged: boolPtr(true),
		CreatedBy:           &webapi.IdentityRef{DisplayName: strPtrMaxFileSizeTest("Ada Lovelace")},
		CreatedDate:         &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Settings: map[string]interface{}{
			"maximumGitBlobSizeInBytes": sizeBytes,
			"useUncompressedSize":       true,
			"scope":                     []interface{}{map[string]interface{}{"repositoryId": "22222222-2222-2222-2222-222222222222"}},
		},
	}
}

func strPtrMaxFileSizeTest(s string) *string { return &s }

type maxFileSizeTestHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newMaxFileSizeTestHarness(t *testing.T) maxFileSizeTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return maxFileSizeTestHarness{
		r:      policytest.NewResource(maxFileSizeSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}),
		mock:   mock,
		schema: maxFileSizeTestSchema(t),
	}
}

func (h maxFileSizeTestHarness) state(t *testing.T, m maxFileSizeModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func TestUnitMaxFileSize_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newMaxFileSizeTestHarness(t)
	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return maxFileSizeTestAPI(41, 1, 1572864), nil
		},
	)
	// A read straight after the write can serve the previous revision, so Create must not issue one.
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	plan := h.state(t, maxFileSizeTestModel(1.5))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.EqualValues(t, int64(1572864), sent.Settings.(map[string]interface{})["maximumGitBlobSizeInBytes"])
	assert.Equal(t, true, sent.Settings.(map[string]interface{})["useUncompressedSize"])
	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)

	var got maxFileSizeModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
	assert.True(t, got.UseUncompressedSize.ValueBool())
	assert.Equal(t, 1.5, got.MaxFileSize.ValueFloat64())
}

func TestUnitMaxFileSize_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newMaxFileSizeTestHarness(t)
	written := maxFileSizeTestAPI(41, 2, 26214400)
	// The service stamps createdDate with the time of the write, not of creation.
	written.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC)}
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	prior := maxFileSizeTestModel(1)
	prior.ID = types.StringValue("41")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Ada Lovelace")
	prior.CreatedDate = types.StringValue("2026-12-04T09:30:00Z")
	next := prior
	next.MaxFileSize = types.Float64Value(25)
	next.Revision = types.Int64Unknown()
	next.CreatedDate = types.StringUnknown()

	plan := h.state(t, next)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema, Raw: plan.Raw},
		State: h.state(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got maxFileSizeModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Revision.ValueInt64(), "revision comes from the write response")
	assert.Equal(t, "2026-12-04T09:45:00Z", got.CreatedDate.ValueString(), "created_date follows the write response")
	assert.Equal(t, 25.0, got.MaxFileSize.ValueFloat64())
}

func TestUnitMaxFileSize_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	prior := maxFileSizeTestModel(1)
	prior.ID = types.StringValue("41")
	t.Run("404 removes the resource", func(t *testing.T) {
		h := newMaxFileSizeTestHarness(t)
		code := 404
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
		h := newMaxFileSizeTestHarness(t)
		code := 500
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

// policy-105: a size that is not a whole number of MiB is read back exactly.
func TestUnitMaxFileSize_Flatten_KeepsSizesThatAreNotWholeMiB(t *testing.T) {
	for name, tc := range map[string]struct {
		bytes float64
		want  float64
	}{
		"whole MiB":     {26214400, 25},
		"one and half":  {1572864, 1.5},
		"half a MiB":    {524288, 0.5},
		"one byte":      {1, 1.0 / 1048576},
		"a million":     {1000000, 1000000.0 / 1048576},
		"very large":    {1e15, 1e15 / 1048576},
		"one MiB minus": {1048575, 1048575.0 / 1048576},
	} {
		t.Run(name, func(t *testing.T) {
			var m maxFileSizeModel
			project := maxFileSizeTestProject
			diags := flattenMaxFileSize(context.Background(), &m, maxFileSizeTestAPI(41, 1, tc.bytes), &project)
			require.False(t, diags.HasError(), "%v", diags)
			assert.Equal(t, tc.want, m.MaxFileSize.ValueFloat64())
			// And back: what was read is what a plan with that size writes.
			again, _, d := expandMaxFileSize(context.Background(), &m)
			require.False(t, d.HasError(), "%v", d)
			assert.EqualValues(t, int64(tc.bytes), again.Settings.(map[string]interface{})["maximumGitBlobSizeInBytes"])
		})
	}
}

func TestUnitMaxFileSize_Flatten_ReportsMissingSizeAndDefaultsUncompressed(t *testing.T) {
	project := maxFileSizeTestProject
	pc := maxFileSizeTestAPI(41, 1, 1048576)
	delete(pc.Settings.(map[string]interface{}), "useUncompressedSize")
	var m maxFileSizeModel
	require.False(t, flattenMaxFileSize(context.Background(), &m, pc, &project).HasError())
	assert.False(t, m.UseUncompressedSize.ValueBool(), "an absent useUncompressedSize reads as false")

	delete(pc.Settings.(map[string]interface{}), "maximumGitBlobSizeInBytes")
	assert.True(t, flattenMaxFileSize(context.Background(), &m, pc, &project).HasError(), "a configuration without a size is reported")

	noID := maxFileSizeTestAPI(41, 1, 1048576)
	noID.Id = nil
	assert.True(t, flattenMaxFileSize(context.Background(), &m, noID, &project).HasError())
	assert.True(t, flattenMaxFileSize(context.Background(), &m, nil, &project).HasError())
}

func TestUnitMaxFileSize_Expand_SendsEnterpriseFlagOnlyWhenSet(t *testing.T) {
	m := maxFileSizeTestModel(10)
	m.IsEnterpriseManaged = types.BoolUnknown()
	pc, _, diags := expandMaxFileSize(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Nil(t, pc.IsEnterpriseManaged, "an unset flag keeps the service's value")
	assert.EqualValues(t, int64(10485760), pc.Settings.(map[string]interface{})["maximumGitBlobSizeInBytes"])

	m.IsEnterpriseManaged = types.BoolValue(false)
	pc, _, diags = expandMaxFileSize(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, pc.IsEnterpriseManaged)
	assert.False(t, *pc.IsEnterpriseManaged)
}

// policy-104: the validator accepts what the service accepts (any positive
// size, not only the portal's seven) and rejects what it rejects.
func TestUnitMaxFileSize_Validator_AcceptsServiceSizes(t *testing.T) {
	attr := maxFileSizeTestSchema(t).Attributes["max_file_size"]
	f64, ok := attr.(schema.Float64Attribute)
	require.True(t, ok)
	require.True(t, f64.Required)
	run := func(v float64) bool {
		for _, val := range f64.Validators {
			var resp validator.Float64Response
			val.ValidateFloat64(context.Background(), validator.Float64Request{ConfigValue: types.Float64Value(v)}, &resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	for _, ok := range []float64{1, 2, 5, 10, 25, 50, 100, 200, 1000, 0.5, 1.5, 1.0 / 1048576, 1e12} {
		assert.True(t, run(ok), "%v MiB is accepted", ok)
	}
	for _, bad := range []float64{0, -1, -0.5, 0.3, 1e-9, 1e13} {
		assert.False(t, run(bad), "%v MiB is rejected", bad)
	}

	var resp validator.Float64Response
	f64.Validators[0].ValidateFloat64(context.Background(), validator.Float64Request{ConfigValue: types.Float64Unknown()}, &resp)
	f64.Validators[0].ValidateFloat64(context.Background(), validator.Float64Request{ConfigValue: types.Float64Null()}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "unknown and null are not judged")
}

func TestUnitMaxFileSize_Schema_NewAttributes(t *testing.T) {
	attrs := maxFileSizeTestSchema(t).Attributes
	for _, name := range []string{"revision", "created_by", "created_date"} {
		a := attrs[name]
		require.NotNil(t, a, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
	}
	for _, name := range []string{"is_enterprise_managed", "use_uncompressed_size"} {
		a := attrs[name]
		require.NotNil(t, a, name)
		assert.True(t, a.IsOptional() && a.IsComputed(), name)
	}
}

// ── the data source ──────────────────────────────────────────────────────────

func maxFileSizeTestDataSource(t *testing.T) (datasource.DataSource, *azdosdkmocks.MockPolicyClient, datasource.SchemaResponse) {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	ds := policytest.NewDataSource(maxFileSizeSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()})
	var sresp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	return ds, mock, sresp
}

func maxFileSizeTestDataRead(t *testing.T, ds datasource.DataSource, sresp datasource.SchemaResponse, id string) *datasource.ReadResponse {
	t.Helper()
	cfg := tfsdk.Config{Schema: sresp.Schema}
	st := tfsdk.State{Schema: sresp.Schema}
	in := maxFileSizeModel{
		ID: types.StringValue(id), ProjectID: types.StringValue(maxFileSizeTestProject),
		RepositoryIDs: types.ListNull(types.StringType),
	}
	require.False(t, st.Set(context.Background(), &in).HasError())
	cfg.Raw = st.Raw
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func TestUnitMaxFileSizeDataSource_DecodesTheSameAttributesAsTheResource(t *testing.T) {
	ds, mock, sresp := maxFileSizeTestDataSource(t)
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(maxFileSizeTestAPI(41, 5, 26214400), nil)
	resp := maxFileSizeTestDataRead(t, ds, sresp, "41")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got maxFileSizeModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.Equal(t, 25.0, got.MaxFileSize.ValueFloat64())
	assert.True(t, got.UseUncompressedSize.ValueBool())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
	assert.EqualValues(t, 5, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	var repos []string
	require.False(t, got.RepositoryIDs.ElementsAs(context.Background(), &repos, false).HasError())
	assert.Equal(t, []string{"22222222-2222-2222-2222-222222222222"}, repos)
}

func TestUnitMaxFileSizeDataSource_RefusesBadInput(t *testing.T) {
	other := maxFileSizeTestAPI(41, 1, 1048576)
	otherType := PathLength
	other.Type = &policy.PolicyTypeRef{Id: &otherType}
	untyped := maxFileSizeTestAPI(41, 1, 1048576)
	untyped.Type = nil
	deleted := maxFileSizeTestAPI(41, 1, 1048576)
	deleted.IsDeleted = boolPtr(true)

	for name, pc := range map[string]*policy.PolicyConfiguration{
		"another policy type": other, "no type": untyped, "deleted": deleted, "nil": nil,
	} {
		t.Run(name, func(t *testing.T) {
			ds, mock, sresp := maxFileSizeTestDataSource(t)
			mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, nil)
			assert.True(t, maxFileSizeTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
		})
	}
	t.Run("not found", func(t *testing.T) {
		ds, mock, sresp := maxFileSizeTestDataSource(t)
		code := 404
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := maxFileSizeTestDataRead(t, ds, sresp, "41")
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("server error", func(t *testing.T) {
		ds, mock, sresp := maxFileSizeTestDataSource(t)
		code := 500
		mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		assert.True(t, maxFileSizeTestDataRead(t, ds, sresp, "41").Diagnostics.HasError())
	})
	t.Run("id is not an integer", func(t *testing.T) {
		ds, _, sresp := maxFileSizeTestDataSource(t)
		assert.True(t, maxFileSizeTestDataRead(t, ds, sresp, "abc").Diagnostics.HasError())
	})
}
