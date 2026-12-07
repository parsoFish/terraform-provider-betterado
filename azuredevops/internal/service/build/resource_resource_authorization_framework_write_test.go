//go:build all || resource_pipeline_authorization_framework

package build

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func raTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&ResourceAuthorizationResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	return resp
}

func raTestRaw(t *testing.T, m *resourceAuthorizationFrameworkModel) tftypes.Value {
	t.Helper()
	s := raTestSchema(t).Schema
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	if m == nil {
		return raw
	}
	plan := tfsdk.Plan{Schema: s, Raw: raw}
	require.False(t, plan.Set(context.Background(), m).HasError())
	return plan.Raw
}

func raTestResource(t *testing.T) (*ResourceAuthorizationResource, *azdosdkmocks.MockBuildClient) {
	t.Helper()
	m := azdosdkmocks.NewMockBuildClient(gomock.NewController(t))
	return &ResourceAuthorizationResource{
		client:       &client.AggregatedClient{BuildClient: m, Ctx: context.Background()},
		pollInterval: time.Millisecond,
	}, m
}

// raTestModel is a variable group authorization for build definition 12 (or the project when
// definitionID is null).
func raTestModel(definitionID types.Int64, authorized bool) resourceAuthorizationFrameworkModel {
	return resourceAuthorizationFrameworkModel{
		ID:           types.StringValue("42"),
		ProjectID:    types.StringValue("proj-guid"),
		ResourceID:   types.StringValue("42"),
		DefinitionID: definitionID,
		Type:         types.StringValue("variablegroup"),
		Authorized:   types.BoolValue(authorized),
	}
}

func raTestRefs(entries ...build.DefinitionResourceReference) *[]build.DefinitionResourceReference {
	return &entries
}

func raTestVariableGroup(authorized bool) build.DefinitionResourceReference {
	return build.DefinitionResourceReference{Id: converter.String("42"), Type: converter.String("variablegroup"), Authorized: converter.Bool(authorized)}
}

// A queue the definition does not use is listed as not authorized, beside the resource.
func raTestQueue() build.DefinitionResourceReference {
	return build.DefinitionResourceReference{Id: converter.String("7"), Type: converter.String("queue"), Name: converter.String("Contoso Pool"), Authorized: converter.Bool(false)}
}

func raTestUpdate(t *testing.T, r *ResourceAuthorizationResource, plan resourceAuthorizationFrameworkModel) *resource.UpdateResponse {
	t.Helper()
	s := raTestSchema(t).Schema
	prior := raTestModel(plan.DefinitionID, !plan.Authorized.ValueBool())
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: raTestRaw(t, &prior)}}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raTestRaw(t, &plan)}}, resp)
	return resp
}

func TestResourceAuthorizationAuthorizedIn(t *testing.T) {
	assert.True(t, raAuthorizedIn(raTestRefs(raTestQueue(), raTestVariableGroup(true)), "42", "variablegroup"))
	assert.False(t, raAuthorizedIn(raTestRefs(raTestQueue(), raTestVariableGroup(false)), "42", "variablegroup"))
	assert.False(t, raAuthorizedIn(raTestRefs(raTestQueue()), "42", "variablegroup"), "a resource the list does not name is revoked")
	assert.False(t, raAuthorizedIn(nil, "42", "variablegroup"))
	assert.False(t, raAuthorizedIn(raTestRefs(raTestVariableGroup(true)), "42", "endpoint"), "the type must match")
}

// The revoke of a definition-level authorization is confirmed by the write's own response, which
// leaves the revoked resource out: no read is issued, and the state is the plan.
func TestResourceAuthorizationUpdate_RevokeIsConfirmedByTheWriteResponse(t *testing.T) {
	r, m := raTestResource(t)
	m.EXPECT().AuthorizeDefinitionResources(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a build.AuthorizeDefinitionResourcesArgs) (*[]build.DefinitionResourceReference, error) {
			assert.Equal(t, 12, *a.DefinitionId)
			assert.False(t, *(*a.Resources)[0].Authorized)
			return raTestRefs(raTestQueue()), nil
		})

	resp := raTestUpdate(t, r, raTestModel(types.Int64Value(12), false))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got resourceAuthorizationFrameworkModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Authorized.ValueBool())
}

// campaign-003: a revoke the service does not take (the resource is authorized for all pipelines)
// is a clear error, not "Provider produced inconsistent result after apply".
func TestResourceAuthorizationUpdate_RevokeTheServiceRefusesIsAClearError(t *testing.T) {
	r, m := raTestResource(t)
	still := raTestRefs(raTestVariableGroup(true))
	m.EXPECT().AuthorizeDefinitionResources(gomock.Any(), gomock.Any()).Return(still, nil)
	m.EXPECT().GetDefinitionResources(gomock.Any(), gomock.Any()).Return(still, nil).MinTimes(1)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	s := raTestSchema(t).Schema
	plan := raTestModel(types.Int64Value(12), false)
	prior := raTestModel(types.Int64Value(12), true)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: raTestRaw(t, &prior)}}
	r.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raTestRaw(t, &plan)}}, resp)

	require.True(t, resp.Diagnostics.HasError())
}

func TestResourceAuthorizationUnconfirmedError_NamesTheAllPipelinesCause(t *testing.T) {
	err := raUnconfirmedError(raTestModel(types.Int64Value(12), false), false)
	assert.Contains(t, err.Error(), "build definition 12")
	assert.Contains(t, err.Error(), "authorized for all pipelines")
	err = raUnconfirmedError(raTestModel(types.Int64Null(), true), true)
	assert.Contains(t, err.Error(), "the project")
	assert.NotContains(t, err.Error(), "all pipelines")
}

// A write whose response does not show the authorization yet is followed by reads until one does.
func TestResourceAuthorizationCreate_StaleWriteResponseIsPolledUntilTheReadShowsIt(t *testing.T) {
	r, m := raTestResource(t)
	m.EXPECT().AuthorizeDefinitionResources(gomock.Any(), gomock.Any()).Return(raTestRefs(raTestQueue()), nil)
	gomock.InOrder(
		m.EXPECT().GetDefinitionResources(gomock.Any(), gomock.Any()).Return(raTestRefs(raTestQueue()), nil),
		m.EXPECT().GetDefinitionResources(gomock.Any(), gomock.Any()).Return(raTestRefs(raTestQueue(), raTestVariableGroup(true)), nil),
	)

	s := raTestSchema(t).Schema
	plan := raTestModel(types.Int64Value(12), true)
	plan.ID = types.StringUnknown()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: raTestRaw(t, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raTestRaw(t, &plan)}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsFullyKnown())
	var got resourceAuthorizationFrameworkModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "42", got.ID.ValueString())
	assert.True(t, got.Authorized.ValueBool())
}

func TestResourceAuthorizationCreate_ProjectLevelUsesTheProjectRoute(t *testing.T) {
	r, m := raTestResource(t)
	m.EXPECT().AuthorizeProjectResources(gomock.Any(), gomock.Any()).Return(raTestRefs(raTestVariableGroup(true)), nil)

	s := raTestSchema(t).Schema
	plan := raTestModel(types.Int64Null(), true)
	plan.ID = types.StringUnknown()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: raTestRaw(t, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raTestRaw(t, &plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
}

func TestResourceAuthorizationCreate_WriteErrorIsReturned(t *testing.T) {
	r, m := raTestResource(t)
	m.EXPECT().AuthorizeProjectResources(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	s := raTestSchema(t).Schema
	plan := raTestModel(types.Int64Null(), true)
	plan.ID = types.StringUnknown()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: raTestRaw(t, nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: raTestRaw(t, &plan)}}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func raTestRead(t *testing.T, r *ResourceAuthorizationResource, state resourceAuthorizationFrameworkModel) *resource.ReadResponse {
	t.Helper()
	s := raTestSchema(t).Schema
	raw := raTestRaw(t, &state)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
	return resp
}

// Read takes the authorization from the service: a revoked resource is absent from the list, and
// an authorization revoked outside Terraform shows as authorized=false, not as the old state.
func TestResourceAuthorizationRead_ReflectsTheService(t *testing.T) {
	r, m := raTestResource(t)
	m.EXPECT().GetDefinitionResources(gomock.Any(), gomock.Any()).Return(raTestRefs(raTestQueue()), nil)
	resp := raTestRead(t, r, raTestModel(types.Int64Value(12), true))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	var got resourceAuthorizationFrameworkModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.False(t, got.Authorized.ValueBool(), "drift is reported")
	assert.Equal(t, "42", got.ID.ValueString(), "the id is never emptied")

	r, m = raTestResource(t)
	m.EXPECT().GetProjectResources(gomock.Any(), gomock.Any()).Return(raTestRefs(raTestVariableGroup(true)), nil)
	resp = raTestRead(t, r, raTestModel(types.Int64Null(), false))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.Authorized.ValueBool())
}

func TestResourceAuthorizationRead_ErrorsAreNeverSwallowed(t *testing.T) {
	r, m := raTestResource(t)
	m.EXPECT().GetDefinitionResources(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusInternalServerError)})
	resp := raTestRead(t, r, raTestModel(types.Int64Value(12), true))
	require.True(t, resp.Diagnostics.HasError(), "a failed read is an error, not an emptied id")
	assert.False(t, resp.State.Raw.IsNull())

	r, m = raTestResource(t)
	m.EXPECT().GetDefinitionResources(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)})
	resp = raTestRead(t, r, raTestModel(types.Int64Value(12), true))
	require.False(t, resp.Diagnostics.HasError(), "%s", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 is a deletion outside Terraform")
}
