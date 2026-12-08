//go:build all || repositorypolicy_check_credentials

package repository

import (
	"context"
	"testing"
	"time"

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

type checkCredentialsModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	Enabled       types.Bool   `tfsdk:"enabled"`
	Blocking      types.Bool   `tfsdk:"blocking"`
	RepositoryIDs types.List   `tfsdk:"repository_ids"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

func expandCheckCredentials(ctx context.Context, m *checkCredentialsModel) (*policy.PolicyConfiguration, *string, diag.Diagnostics) {
	pc, project, diags := policytest.Expand(ctx, checkCredentialsSpec, m)
	if diags.HasError() {
		return nil, nil, diags
	}
	return pc, &project, diags
}

func flattenCheckCredentials(ctx context.Context, m *checkCredentialsModel, pc *policy.PolicyConfiguration, projectID *string) diag.Diagnostics {
	return policytest.Flatten(ctx, checkCredentialsSpec, m, pc, *projectID)
}

const checkCredentialsTestProject = "11111111-1111-1111-1111-111111111111"

func checkCredentialsTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewCheckCredentialsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func checkCredentialsTestModel() checkCredentialsModel {
	return checkCredentialsModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(checkCredentialsTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		RepositoryIDs:       types.ListValueMust(types.StringType, nil),
		IsEnterpriseManaged: types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
	}
}

func checkCredentialsTestStringPtr(s string) *string { return &s }

// checkCredentialsTestAPI is the configuration the service returns after a write.
func checkCredentialsTestAPI(id, revision int) *policy.PolicyConfiguration {
	typeID := CheckCredentials
	return &policy.PolicyConfiguration{
		Id:                  &id,
		Revision:            &revision,
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           boolPtr(true),
		IsBlocking:          boolPtr(true),
		IsEnterpriseManaged: boolPtr(true),
		CreatedBy:           &webapi.IdentityRef{DisplayName: checkCredentialsTestStringPtr("Ada Lovelace")},
		CreatedDate:         &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Settings: map[string]interface{}{
			"scope": []interface{}{map[string]interface{}{"repositoryId": "22222222-2222-2222-2222-222222222222"}},
		},
	}
}

type checkCredentialsTestHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newCheckCredentialsTestHarness(t *testing.T) checkCredentialsTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return checkCredentialsTestHarness{
		r:      policytest.NewResource(checkCredentialsSpec, &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()}),
		mock:   mock,
		schema: checkCredentialsTestSchema(t),
	}
}

func (h checkCredentialsTestHarness) state(t *testing.T, m checkCredentialsModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

// policy-096..099: the new attributes are set from the write's own response.
func TestUnitCheckCredentials_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newCheckCredentialsTestHarness(t)
	var sent *policy.PolicyConfiguration
	h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			sent = a.Configuration
			return checkCredentialsTestAPI(41, 1), nil
		},
	)
	// A read straight after the write can serve the previous revision, so Create must not issue one.
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	plan := h.state(t, checkCredentialsTestModel())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
	h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	require.NotNil(t, sent.IsEnterpriseManaged)
	assert.True(t, *sent.IsEnterpriseManaged)

	var got checkCredentialsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.EqualValues(t, 1, got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
	assert.True(t, got.IsEnterpriseManaged.ValueBool())
}

func TestUnitCheckCredentials_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	h := newCheckCredentialsTestHarness(t)
	written := checkCredentialsTestAPI(41, 2)
	written.IsBlocking = boolPtr(false)
	// The service stamps createdDate with the time of the write, not of creation.
	written.CreatedDate = &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 45, 0, 0, time.UTC)}
	h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(written, nil)
	h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	prior := checkCredentialsTestModel()
	prior.ID = types.StringValue("41")
	prior.Revision = types.Int64Value(1)
	prior.CreatedBy = types.StringValue("Ada Lovelace")
	prior.CreatedDate = types.StringValue("2026-12-04T09:30:00Z")
	next := prior
	next.Blocking = types.BoolValue(false)
	next.Revision = types.Int64Unknown()
	next.CreatedDate = types.StringUnknown()

	plan := h.state(t, next)
	resp := &resource.UpdateResponse{State: h.state(t, prior)}
	h.r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: h.schema, Raw: plan.Raw},
		State: h.state(t, prior),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got checkCredentialsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.EqualValues(t, 2, got.Revision.ValueInt64(), "revision comes from the write response")
	assert.Equal(t, "2026-12-04T09:45:00Z", got.CreatedDate.ValueString(), "created_date follows the write response")
	assert.False(t, got.Blocking.ValueBool())
}

func TestUnitCheckCredentials_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	prior := checkCredentialsTestModel()
	prior.ID = types.StringValue("41")
	t.Run("404 removes the resource", func(t *testing.T) {
		h := newCheckCredentialsTestHarness(t)
		code := 404
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
		h := newCheckCredentialsTestHarness(t)
		code := 500
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &code})
		resp := &resource.ReadResponse{State: h.state(t, prior)}
		h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, prior)}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestUnitCheckCredentials_Expand_SendsEnterpriseFlagOnlyWhenSet(t *testing.T) {
	m := checkCredentialsTestModel()
	m.IsEnterpriseManaged = types.BoolUnknown()
	pc, _, diags := expandCheckCredentials(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Nil(t, pc.IsEnterpriseManaged, "an unset flag keeps the service's value")

	m.IsEnterpriseManaged = types.BoolValue(false)
	pc, _, diags = expandCheckCredentials(context.Background(), &m)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, pc.IsEnterpriseManaged)
	assert.False(t, *pc.IsEnterpriseManaged)
}

func TestUnitCheckCredentials_Flatten_RefusesAConfigurationWithoutAnID(t *testing.T) {
	project := checkCredentialsTestProject
	var m checkCredentialsModel
	noID := checkCredentialsTestAPI(41, 1)
	noID.Id = nil
	assert.True(t, flattenCheckCredentials(context.Background(), &m, noID, &project).HasError())
	assert.True(t, flattenCheckCredentials(context.Background(), &m, nil, &project).HasError())

	bare := checkCredentialsTestAPI(41, 1)
	bare.Revision, bare.CreatedBy, bare.CreatedDate, bare.IsEnterpriseManaged = nil, nil, nil, nil
	require.False(t, flattenCheckCredentials(context.Background(), &m, bare, &project).HasError())
	assert.True(t, m.Revision.IsNull())
	assert.Equal(t, "", m.CreatedBy.ValueString())
	assert.Equal(t, "", m.CreatedDate.ValueString())
	assert.False(t, m.IsEnterpriseManaged.ValueBool())
}

func TestUnitCheckCredentials_Schema_NewAttributes(t *testing.T) {
	attrs := checkCredentialsTestSchema(t).Attributes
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
