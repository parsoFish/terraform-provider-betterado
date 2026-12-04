//go:build all || core

package core

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func tagDefinitionTestTag(id uuid.UUID, name string, active bool) *adocore.WebApiTagDefinition {
	return &adocore.WebApiTagDefinition{Id: &id, Name: converter.String(name), Active: &active}
}

func tagDefinitionNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func newTagDefinitionTestResource(t *testing.T) (*TagDefinitionResource, *azdosdkmocks.MockTaggingClient) {
	t.Helper()
	m := azdosdkmocks.NewMockTaggingClient(gomock.NewController(t))
	return &TagDefinitionResource{
		client:    &client.AggregatedClient{TaggingClient: m, Ctx: context.Background()},
		settleCfg: writeSettleConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 2},
	}, m
}

func tagDefinitionTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewTagDefinitionResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp
}

func tagDefinitionTestPlan(t *testing.T, m tagDefinitionModel) tfsdk.Plan {
	t.Helper()
	s := tagDefinitionTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func tagDefinitionTestState(t *testing.T, m *tagDefinitionModel) tfsdk.State {
	t.Helper()
	s := tagDefinitionTestSchema(t).Schema
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	if m != nil {
		require.False(t, state.Set(context.Background(), m).HasError())
	}
	return state
}

func tagDefinitionTestModel(t *testing.T, state tfsdk.State) tagDefinitionModel {
	t.Helper()
	var m tagDefinitionModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func TestTagDefinitionResource_SchemaShape(t *testing.T) {
	t.Parallel()
	attrs := tagDefinitionTestSchema(t).Schema.Attributes
	for _, name := range []string{"id", "project_id", "name", "active"} {
		require.Contains(t, attrs, name)
	}
	assert.True(t, attrs["project_id"].IsRequired())
	assert.True(t, attrs["name"].IsRequired())
	assert.True(t, attrs["active"].IsOptional() && attrs["active"].IsComputed())
	assert.True(t, attrs["id"].IsComputed())
}

func TestTagDefinitionStateFromAPI(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	planned := tagDefinitionModel{Name: types.StringValue("planned"), Active: types.BoolValue(true)}

	got, err := tagDefinitionStateFromAPI("scope", planned, tagDefinitionTestTag(id, "served", false))
	require.NoError(t, err)
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.Equal(t, "scope", got.ProjectID.ValueString())
	assert.Equal(t, "served", got.Name.ValueString())
	assert.False(t, got.Active.ValueBool())

	got, err = tagDefinitionStateFromAPI("scope", planned, &adocore.WebApiTagDefinition{Id: &id})
	require.NoError(t, err)
	assert.Equal(t, "planned", got.Name.ValueString(), "a field the answer omits keeps its planned value")
	assert.True(t, got.Active.ValueBool())

	_, err = tagDefinitionStateFromAPI("scope", planned, &adocore.WebApiTagDefinition{})
	require.Error(t, err)
	_, err = tagDefinitionStateFromAPI("scope", planned, nil)
	require.Error(t, err)
}

func TestFindTagDefinition_TheListedEntryWinsOverAStaleGet(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	// No GetTag expectation: a GET by id may answer with the definition as it was before the last write.
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return([]adocore.WebApiTagDefinition{
		*tagDefinitionTestTag(uuid.New(), "other", true),
		*tagDefinitionTestTag(id, "renamed", false),
	}, nil)

	got, err := findTagDefinition(context.Background(), r.client.TaggingClient, scope, id)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "renamed", *got.Name)
	assert.False(t, *got.Active)
}

func TestFindTagDefinition_NotListedAndNotFoundIsGone(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return(nil, nil)
	m.EXPECT().GetTag(gomock.Any(), scope, id).Return(nil, tagDefinitionNotFound())

	got, err := findTagDefinition(context.Background(), r.client.TaggingClient, scope, id)
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestFindTagDefinition_NotListedButFoundByIdIsKept(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return(nil, nil)
	m.EXPECT().GetTag(gomock.Any(), scope, id).Return(tagDefinitionTestTag(id, "late", true), nil)

	got, err := findTagDefinition(context.Background(), r.client.TaggingClient, scope, id)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "late", *got.Name)
}

func TestFindTagDefinition_OtherErrorsAreNeverTreatedAsGone(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	gomock.InOrder(
		m.EXPECT().ListTags(gomock.Any(), scope, true).Return(nil, errors.New("list boom")),
		m.EXPECT().ListTags(gomock.Any(), scope, true).Return(nil, nil),
		m.EXPECT().GetTag(gomock.Any(), scope, id).Return(nil, errors.New("get boom")),
	)

	_, err := findTagDefinition(context.Background(), r.client.TaggingClient, scope, id)
	require.ErrorContains(t, err, "list boom")
	_, err = findTagDefinition(context.Background(), r.client.TaggingClient, scope, id)
	require.ErrorContains(t, err, "get boom")
}

func TestTagDefinitionResource_CreateBuildsStateFromTheWriteResponses(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	// No GetTag expectation: state comes from the answers to the writes, and the list is
	// waited on until it shows them (the first list still shows the definition active).
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return([]adocore.WebApiTagDefinition{*tagDefinitionTestTag(id, "inactive-tag", true)}, nil)
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return([]adocore.WebApiTagDefinition{*tagDefinitionTestTag(id, "inactive-tag", false)}, nil).Times(2)
	m.EXPECT().CreateTag(gomock.Any(), scope, "inactive-tag").Return(tagDefinitionTestTag(id, "inactive-tag", true), nil)
	m.EXPECT().UpdateTag(gomock.Any(), scope, id, nil, gomock.Any()).DoAndReturn(
		func(_ context.Context, _, _ uuid.UUID, name *string, active *bool) (*adocore.WebApiTagDefinition, error) {
			assert.Nil(t, name)
			require.NotNil(t, active)
			assert.False(t, *active)
			return tagDefinitionTestTag(id, "inactive-tag", false), nil
		},
	)

	plan := tagDefinitionModel{ID: types.StringUnknown(), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("inactive-tag"), Active: types.BoolValue(false)}
	resp := &resource.CreateResponse{State: tagDefinitionTestState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tagDefinitionTestPlan(t, plan)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := tagDefinitionTestModel(t, resp.State)
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.False(t, got.Active.ValueBool())
}

func TestTagDefinitionResource_CreateActiveIsOneWrite(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	m.EXPECT().CreateTag(gomock.Any(), scope, "tag").Return(tagDefinitionTestTag(id, "tag", true), nil)
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return([]adocore.WebApiTagDefinition{*tagDefinitionTestTag(id, "tag", true)}, nil).Times(2)

	plan := tagDefinitionModel{ID: types.StringUnknown(), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("tag"), Active: types.BoolValue(true)}
	resp := &resource.CreateResponse{State: tagDefinitionTestState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tagDefinitionTestPlan(t, plan)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "tag", tagDefinitionTestModel(t, resp.State).Name.ValueString())
}

func TestTagDefinitionResource_CreateErrorIsReturned(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope := uuid.New()
	m.EXPECT().CreateTag(gomock.Any(), scope, "dup").Return(nil, errors.New("VS403180: already exists"))

	plan := tagDefinitionModel{ID: types.StringUnknown(), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("dup"), Active: types.BoolValue(true)}
	resp := &resource.CreateResponse{State: tagDefinitionTestState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tagDefinitionTestPlan(t, plan)}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "already exists")
}

func TestTagDefinitionResource_UpdateBuildsStateFromTheWriteResponse(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	m.EXPECT().UpdateTag(gomock.Any(), scope, id, gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _, _ uuid.UUID, name *string, active *bool) (*adocore.WebApiTagDefinition, error) {
			require.NotNil(t, name)
			require.NotNil(t, active)
			assert.Equal(t, "new-name", *name)
			assert.False(t, *active)
			return tagDefinitionTestTag(id, "new-name", false), nil
		},
	)

	m.EXPECT().ListTags(gomock.Any(), scope, true).Return([]adocore.WebApiTagDefinition{*tagDefinitionTestTag(id, "new-name", false)}, nil).Times(2)
	prior := tagDefinitionModel{ID: types.StringValue(id.String()), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("old"), Active: types.BoolValue(true)}
	plan := tagDefinitionModel{ID: types.StringValue(id.String()), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("new-name"), Active: types.BoolValue(false)}
	resp := &resource.UpdateResponse{State: tagDefinitionTestState(t, &prior)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tagDefinitionTestPlan(t, plan), State: tagDefinitionTestState(t, &prior)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := tagDefinitionTestModel(t, resp.State)
	assert.Equal(t, "new-name", got.Name.ValueString())
	assert.False(t, got.Active.ValueBool())
}

func TestTagDefinitionResource_ReadRemovesAGoneDefinition(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return(nil, nil)
	m.EXPECT().GetTag(gomock.Any(), scope, id).Return(nil, tagDefinitionNotFound())

	state := tagDefinitionModel{ID: types.StringValue(id.String()), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("x"), Active: types.BoolValue(true)}
	resp := &resource.ReadResponse{State: tagDefinitionTestState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: tagDefinitionTestState(t, &state)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a definition deleted outside Terraform leaves the state")
}

func TestTagDefinitionResource_ReadErrorIsReturnedNotTreatedAsGone(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return(nil, errors.New("service unavailable"))

	state := tagDefinitionModel{ID: types.StringValue(id.String()), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("x"), Active: types.BoolValue(true)}
	resp := &resource.ReadResponse{State: tagDefinitionTestState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: tagDefinitionTestState(t, &state)}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestTagDefinitionResource_DeleteToleratesAnAlreadyDeletedDefinition(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	scope, id := uuid.New(), uuid.New()
	gomock.InOrder(
		m.EXPECT().DeleteTag(gomock.Any(), scope, id).Return(tagDefinitionNotFound()),
		m.EXPECT().DeleteTag(gomock.Any(), scope, id).Return(errors.New("forbidden")),
	)

	state := tagDefinitionModel{ID: types.StringValue(id.String()), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("x"), Active: types.BoolValue(true)}
	resp := &resource.DeleteResponse{State: tagDefinitionTestState(t, &state)}
	r.Delete(context.Background(), resource.DeleteRequest{State: tagDefinitionTestState(t, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	resp = &resource.DeleteResponse{State: tagDefinitionTestState(t, &state)}
	r.Delete(context.Background(), resource.DeleteRequest{State: tagDefinitionTestState(t, &state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestTagDefinitionResource_ImportStateParsesProjectAndTagId(t *testing.T) {
	t.Parallel()
	r := &TagDefinitionResource{}
	scope, id := uuid.New(), uuid.New()

	resp := &resource.ImportStateResponse{State: tagDefinitionTestState(t, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: scope.String() + "/" + id.String()}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := tagDefinitionTestModel(t, resp.State)
	assert.Equal(t, id.String(), got.ID.ValueString())
	assert.Equal(t, scope.String(), got.ProjectID.ValueString())

	for _, bad := range []string{"", "no-slash", "/" + id.String(), scope.String() + "/", "not-a-uuid/" + id.String(), scope.String() + "/not-a-uuid"} {
		resp := &resource.ImportStateResponse{State: tagDefinitionTestState(t, nil)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.Truef(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestTagDefinitionResource_CreateThatTheListNeverShowsFailsButKeepsTheState(t *testing.T) {
	t.Parallel()
	r, m := newTagDefinitionTestResource(t)
	r.settleCfg = writeSettleConfig{timeout: 30 * time.Millisecond, interval: 5 * time.Millisecond, stableReads: 2}
	scope, id := uuid.New(), uuid.New()
	m.EXPECT().CreateTag(gomock.Any(), scope, "tag").Return(tagDefinitionTestTag(id, "tag", true), nil)
	m.EXPECT().ListTags(gomock.Any(), scope, true).Return(nil, nil).AnyTimes()

	plan := tagDefinitionModel{ID: types.StringUnknown(), ProjectID: types.StringValue(scope.String()), Name: types.StringValue("tag"), Active: types.BoolValue(true)}
	resp := &resource.CreateResponse{State: tagDefinitionTestState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tagDefinitionTestPlan(t, plan)}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not listed")
	assert.False(t, resp.State.Raw.IsNull(), "the definition exists, so the state is kept for Terraform to taint")
}

func TestTagDefinitionDifference(t *testing.T) {
	t.Parallel()
	want := tagDefinitionModel{Name: types.StringValue("n"), Active: types.BoolValue(false)}
	id := uuid.New()
	assert.Equal(t, "", tagDefinitionDifference(tagDefinitionTestTag(id, "n", false), want))
	assert.Contains(t, tagDefinitionDifference(nil, want), "not listed")
	assert.Contains(t, tagDefinitionDifference(tagDefinitionTestTag(id, "old", false), want), `name is "old"`)
	assert.Contains(t, tagDefinitionDifference(tagDefinitionTestTag(id, "n", true), want), "active is true, want false")
	assert.Contains(t, tagDefinitionDifference(&adocore.WebApiTagDefinition{Id: &id}, want), "<unset>")
}
