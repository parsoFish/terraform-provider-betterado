//go:build all || resource_pipeline_authorization_framework

package build

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelineschecks"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	paTestAuthorizerID = "11111111-2222-3333-4444-555555555555"
	paTestQueueID      = "7"
)

var paTestAuthorizedOn = time.Date(2026, 12, 4, 10, 30, 0, 0, time.UTC)

func paTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&PipelineAuthorizationResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp
}

func paTestRaw(t *testing.T, m *pipelineAuthorizationFrameworkModel) tftypes.Value {
	t.Helper()
	s := paTestSchema(t).Schema
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	if m == nil {
		return raw
	}
	plan := tfsdk.Plan{Schema: s, Raw: raw}
	require.False(t, plan.Set(context.Background(), m).HasError())
	return plan.Raw
}

func paTestResource(t *testing.T) (*PipelineAuthorizationResource, *azdosdkmocks.MockPipelinepermissionsClient) {
	t.Helper()
	m := azdosdkmocks.NewMockPipelinepermissionsClient(gomock.NewController(t))
	return &PipelineAuthorizationResource{
		client:       &client.AggregatedClient{PipelinePermissionsClient: m, Ctx: context.Background()},
		pollInterval: time.Millisecond,
	}, m
}

// paTestPlan is the plan of a queue authorization as Terraform makes it: computed attributes unknown.
func paTestPlan(pipelineID types.Int64) pipelineAuthorizationFrameworkModel {
	return pipelineAuthorizationFrameworkModel{
		ID:                types.StringUnknown(),
		ProjectID:         types.StringValue("proj-guid"),
		PipelineProjectID: types.StringNull(),
		ResourceID:        types.StringValue(paTestQueueID),
		Type:              types.StringValue("queue"),
		PipelineID:        pipelineID,
		AuthorizedBy:      types.StringUnknown(),
		AuthorizedOn:      types.StringUnknown(),
	}
}

func paTestStateModel(pipelineID types.Int64) pipelineAuthorizationFrameworkModel {
	m := paTestPlan(pipelineID)
	m.ID = types.StringValue("proj-guid/queue/" + paTestQueueID)
	m.AuthorizedBy = types.StringNull()
	m.AuthorizedOn = types.StringNull()
	return m
}

func paTestIdentity() *webapi.IdentityRef {
	return &webapi.IdentityRef{Id: converter.String(paTestAuthorizerID), DisplayName: converter.String("Fabrikam Admin")}
}

func paTestResourceRef() *pipelineschecks.Resource {
	return &pipelineschecks.Resource{Type: converter.String("queue"), Id: converter.String(paTestQueueID)}
}

func paTestAllAuthorized(authorized bool) *pipelinepermissions.ResourcePipelinePermissions {
	return &pipelinepermissions.ResourcePipelinePermissions{
		Resource: paTestResourceRef(),
		AllPipelines: &pipelinepermissions.Permission{
			Authorized:   converter.Bool(authorized),
			AuthorizedBy: paTestIdentity(),
			AuthorizedOn: &azuredevops.Time{Time: paTestAuthorizedOn},
		},
		Pipelines: &[]pipelinepermissions.PipelinePermission{},
	}
}

func paTestPipelineAuthorized(ids ...int) *pipelinepermissions.ResourcePipelinePermissions {
	entries := []pipelinepermissions.PipelinePermission{}
	for _, id := range ids {
		entries = append(entries, pipelinepermissions.PipelinePermission{
			Id:           converter.Int(id),
			Authorized:   converter.Bool(true),
			AuthorizedBy: paTestIdentity(),
			AuthorizedOn: &azuredevops.Time{Time: paTestAuthorizedOn},
		})
	}
	return &pipelinepermissions.ResourcePipelinePermissions{Resource: paTestResourceRef(), Pipelines: &entries}
}

// ── type validator (build-202, checks-082, checks-083, taskagent-library-040) ─────────────────

func TestPipelineAuthorizationTypeValidator_AcceptsEveryTypeTheServiceServes(t *testing.T) {
	for _, typ := range []string{"endpoint", "queue", "variablegroup", "environment", "repository", "securefile", "agentpool"} {
		resp := &validator.StringResponse{}
		paTypeValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(typ)}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "type %q must be accepted", typ)
	}
}

func TestPipelineAuthorizationTypeValidator_RejectsWhatTheServiceRejects(t *testing.T) {
	// The service answers "Resource type is invalid." for each of these.
	for _, typ := range []string{"pool", "project", "securefiles", "taskgroup", "feed", ""} {
		resp := &validator.StringResponse{}
		paTypeValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(typ)}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "type %q must be rejected", typ)
	}
}

// ── permission lookup ─────────────────────────────────────────────────────────────────────────

func TestPipelineAuthorizationPermissionFrom(t *testing.T) {
	seven := 7
	tests := []struct {
		name       string
		result     *pipelinepermissions.ResourcePipelinePermissions
		pipelineID *int
		authorized bool
		by         bool
	}{
		{"nil result", nil, nil, false, false},
		{"all pipelines authorized", paTestAllAuthorized(true), nil, true, true},
		{"all pipelines revoked while others stay listed", func() *pipelinepermissions.ResourcePipelinePermissions {
			r := paTestAllAuthorized(false)
			r.Pipelines = paTestPipelineAuthorized(7).Pipelines
			return r
		}(), nil, false, true},
		{"no allPipelines entry", paTestPipelineAuthorized(7), nil, false, false},
		{"pipeline listed", paTestPipelineAuthorized(7, 8), &seven, true, true},
		{"pipeline not listed", paTestPipelineAuthorized(8), &seven, false, false},
		{"pipeline listed without a flag still grants", &pipelinepermissions.ResourcePipelinePermissions{
			Pipelines: &[]pipelinepermissions.PipelinePermission{{Id: &seven}},
		}, &seven, true, false},
		{"pipeline listed as not authorized", &pipelinepermissions.ResourcePipelinePermissions{
			Pipelines: &[]pipelinepermissions.PipelinePermission{{Id: &seven, Authorized: converter.Bool(false)}},
		}, &seven, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pipelineAuthorizationPermissionFrom(tt.result, tt.pipelineID)
			assert.Equal(t, tt.authorized, got.authorized)
			assert.Equal(t, tt.by, !got.authorizedBy.IsNull())
			if tt.by {
				assert.Equal(t, paTestAuthorizerID, got.authorizedBy.ValueString())
				assert.Equal(t, "2026-12-04T10:30:00Z", got.authorizedOn.ValueString())
			}
		})
	}
}

func TestPipelineAuthorizationTargetFor(t *testing.T) {
	got := pipelineAuthorizationTargetFor("proj", types.StringNull(), "queue", "7")
	assert.Equal(t, pipelineAuthorizationTarget{project: "proj", resourceType: "queue", resourceID: "7"}, got)

	got = pipelineAuthorizationTargetFor("proj", types.StringValue("other"), "Repository", "r1")
	assert.Equal(t, pipelineAuthorizationTarget{project: "other", resourceType: "Repository", resourceID: "proj.r1"}, got)
}

// ── Create ────────────────────────────────────────────────────────────────────────────────────

func paTestCreate(t *testing.T, r *PipelineAuthorizationResource, plan pipelineAuthorizationFrameworkModel) *resource.CreateResponse {
	t.Helper()
	s := paTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: paTestRaw(t, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: paTestRaw(t, &plan)}}, resp)
	return resp
}

// Create builds state from the write's own response when it shows the authorization: no read.
func TestPipelineAuthorizationCreate_StateComesFromTheWriteResponse(t *testing.T) {
	r, m := paTestResource(t)
	m.EXPECT().UpdatePipelinePermisionsForResource(gomock.Any(), gomock.Any()).Return(paTestAllAuthorized(true), nil)

	resp := paTestCreate(t, r, paTestPlan(types.Int64Null()))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsFullyKnown(), "no attribute may be left unknown after apply")

	var got pipelineAuthorizationFrameworkModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "proj-guid/queue/"+paTestQueueID, got.ID.ValueString())
	assert.Equal(t, paTestAuthorizerID, got.AuthorizedBy.ValueString())
	assert.Equal(t, "2026-12-04T10:30:00Z", got.AuthorizedOn.ValueString())
}

// A write whose response does not show the authorization yet (the service answers a read with the
// old state for a while) is followed by reads until one does.
func TestPipelineAuthorizationCreate_StaleReadIsPolledUntilItShowsTheWrite(t *testing.T) {
	r, m := paTestResource(t)
	stale := &pipelinepermissions.ResourcePipelinePermissions{Resource: paTestResourceRef(), Pipelines: &[]pipelinepermissions.PipelinePermission{}}
	m.EXPECT().UpdatePipelinePermisionsForResource(gomock.Any(), gomock.Any()).Return(stale, nil).Times(3) // write + two resends
	gomock.InOrder(
		m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(stale, nil).Times(2),
		m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(paTestPipelineAuthorized(5), nil),
	)

	resp := paTestCreate(t, r, paTestPlan(types.Int64Value(5)))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)

	var got pipelineAuthorizationFrameworkModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(5), got.PipelineID.ValueInt64())
	assert.Equal(t, paTestAuthorizerID, got.AuthorizedBy.ValueString())
	assert.Equal(t, "proj-guid/queue/"+paTestQueueID+";pipeline_id=5", got.ID.ValueString())
}

// An empty pipelines list is no proof of a pipeline authorization.
func TestPipelineAuthorizationCreate_EmptyPipelinesListIsNotSuccess(t *testing.T) {
	r, m := paTestResource(t)
	empty := &pipelinepermissions.ResourcePipelinePermissions{Pipelines: &[]pipelinepermissions.PipelinePermission{}}
	m.EXPECT().UpdatePipelinePermisionsForResource(gomock.Any(), gomock.Any()).Return(empty, nil).AnyTimes()
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(empty, nil).AnyTimes()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	s := paTestSchema(t).Schema
	plan := paTestPlan(types.Int64Value(5))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: paTestRaw(t, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: paTestRaw(t, &plan)}}, resp)
	require.True(t, resp.Diagnostics.HasError(), "the authorization never showed: a clear error, not a state")
}

func TestPipelineAuthorizationCreate_WriteErrorIsReturned(t *testing.T) {
	r, m := paTestResource(t)
	m.EXPECT().UpdatePipelinePermisionsForResource(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := paTestCreate(t, r, paTestPlan(types.Int64Null()))
	require.True(t, resp.Diagnostics.HasError())
}

// ── Read ──────────────────────────────────────────────────────────────────────────────────────

func paTestRead(t *testing.T, r *PipelineAuthorizationResource, state pipelineAuthorizationFrameworkModel) *resource.ReadResponse {
	t.Helper()
	s := paTestSchema(t).Schema
	raw := paTestRaw(t, &state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
	return resp
}

func TestPipelineAuthorizationRead_PopulatesTheComputedAttributes(t *testing.T) {
	r, m := paTestResource(t)
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(paTestAllAuthorized(true), nil)

	resp := paTestRead(t, r, paTestStateModel(types.Int64Null()))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got pipelineAuthorizationFrameworkModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, paTestAuthorizerID, got.AuthorizedBy.ValueString())
	assert.Equal(t, "2026-12-04T10:30:00Z", got.AuthorizedOn.ValueString())
}

// checks-094: all-pipelines authorization revoked outside Terraform while other pipelines stay
// authorized is drift: the resource is gone.
func TestPipelineAuthorizationRead_AllPipelinesRevokedWhileOthersRemainIsRemoved(t *testing.T) {
	r, m := paTestResource(t)
	revoked := paTestAllAuthorized(false)
	revoked.Pipelines = paTestPipelineAuthorized(8, 9).Pipelines
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(revoked, nil)

	resp := paTestRead(t, r, paTestStateModel(types.Int64Null()))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "the resource must be removed from state")
}

func TestPipelineAuthorizationRead_AllPipelinesModeIgnoresPipelineListEmptiness(t *testing.T) {
	r, m := paTestResource(t)
	authorized := paTestAllAuthorized(true)
	authorized.Pipelines = nil // the service may omit the list
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(authorized, nil)

	resp := paTestRead(t, r, paTestStateModel(types.Int64Null()))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.False(t, resp.State.Raw.IsNull())
}

func TestPipelineAuthorizationRead_PipelineNoLongerAuthorizedIsRemoved(t *testing.T) {
	r, m := paTestResource(t)
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(paTestPipelineAuthorized(8), nil)

	resp := paTestRead(t, r, paTestStateModel(types.Int64Value(5)))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())
}

func TestPipelineAuthorizationRead_NotFoundRemovesAndOtherErrorsAreReturned(t *testing.T) {
	r, m := paTestResource(t)
	notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(nil, notFound)
	resp := paTestRead(t, r, paTestStateModel(types.Int64Null()))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())

	r, m = paTestResource(t)
	m.EXPECT().GetPipelinePermissionsForResource(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusInternalServerError)})
	resp = paTestRead(t, r, paTestStateModel(types.Int64Null()))
	require.True(t, resp.Diagnostics.HasError(), "a non-404 error is never treated as gone")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestPipelineAuthorizationSchema_DeclaresTheComputedAudit(t *testing.T) {
	attrs := paTestSchema(t).Schema.Attributes
	for _, name := range []string{"authorized_by", "authorized_on"} {
		a, ok := attrs[name]
		require.True(t, ok, "schema must declare %q", name)
		assert.True(t, a.IsComputed(), "%q is computed", name)
		assert.False(t, a.IsRequired() || a.IsOptional(), "%q is read-only", name)
	}
}
