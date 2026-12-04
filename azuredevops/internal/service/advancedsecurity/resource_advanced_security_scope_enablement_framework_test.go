//go:build all || advancedsecurity

package advancedsecurity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func advsecScopeFakeWithRepositories() *advsecFakeClient {
	f := advsecNewFakeClient()
	f.scope.ReposEnablementStatus = &[]advancedsecurity.RepoEnablement{
		{ProjectID: advsecPtr("p-b"), RepositoryID: advsecPtr("r-2"), SecretProtectionFeatures: &advancedsecurity.SecretProtectionFeatures{SecretProtectionEnabled: advsecPtr(true)}},
		{ProjectID: advsecPtr("p-a"), RepositoryID: advsecPtr("r-9"), CodeSecurityFeatures: &advancedsecurity.CodeSecurityFeatures{CodeSecurityEnabled: advsecPtr(false)}},
	}
	f.visibleScope = f.scope
	return f
}

func organizationEnablementUnknownPlan(secret, code types.Bool) organizationEnablementModel {
	return organizationEnablementModel{
		ID:                             types.StringUnknown(),
		EnableSecretProtectionOnCreate: secret,
		EnableCodeSecurityOnCreate:     code,
		IsBundledSKU:                   types.BoolUnknown(),
		Repositories:                   types.ListUnknown(advsecRepositoryObjectType),
	}
}

func TestOrganizationEnablement_Schema(t *testing.T) {
	attrs := advsecResourceSchema(t, NewOrganizationEnablementResource()).Schema.Attributes
	for _, name := range []string{"enable_secret_protection_on_create", "enable_code_security_on_create"} {
		assert.True(t, attrs[name].IsOptional() && attrs[name].IsComputed(), name)
	}
	for _, name := range []string{"id", "is_bundled_sku", "repositories"} {
		assert.True(t, attrs[name].IsComputed() && !attrs[name].IsOptional(), name)
	}
}

func TestOrganizationEnablement_Create_SendsTheSetDefaultAndListsTheRepositories(t *testing.T) {
	advsecFastSettle(t, time.Second)
	f := advsecScopeFakeWithRepositories()
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp := &resource.CreateResponse{State: advsecStateOf(t, r, organizationEnablementModel{})}
	resp.State.Raw = advsecNullRaw(t, r)
	r.Create(context.Background(), resource.CreateRequest{Plan: advsecPlanOf(t, r, organizationEnablementUnknownPlan(types.BoolValue(true), types.BoolUnknown()))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.scopeUpdates, 1)
	assert.Equal(t, advancedsecurity.ScopeEnablementUpdate{
		EnablementOnCreateSettings: &advancedsecurity.EnablementOnCreateSettings{EnableSecretProtectionOnCreate: advsecPtr(true)},
	}, f.scopeUpdates[0], "only the default that is set is sent")

	var state organizationEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, advsecTestOrganizationURL, state.ID.ValueString())
	assert.True(t, state.EnableSecretProtectionOnCreate.ValueBool())
	assert.False(t, state.EnableCodeSecurityOnCreate.IsUnknown())
	assert.False(t, state.EnableCodeSecurityOnCreate.ValueBool())
	require.Len(t, advsecRepositoriesOf(t, state.Repositories), 2)
	assert.Equal(t, "p-a", advsecRepositoriesOf(t, state.Repositories)[0].ProjectID.ValueString(), "repositories are ordered by project and repository")
	assert.True(t, advsecRepositoriesOf(t, state.Repositories)[1].SecretProtectionEnabled.ValueBool())
}

func TestOrganizationEnablement_Update_WaitsForAStaleRead(t *testing.T) {
	advsecFastSettle(t, 5*time.Second)
	f := advsecNewFakeClient()
	f.staleReads = 3
	r := &OrganizationEnablementResource{client: f.aggregated()}

	current := organizationEnablementModel{ID: types.StringValue(advsecTestOrganizationURL), EnableSecretProtectionOnCreate: types.BoolValue(false), EnableCodeSecurityOnCreate: types.BoolValue(false), IsBundledSKU: types.BoolValue(false), Repositories: types.ListNull(advsecRepositoryObjectType)}
	plan := current
	plan.EnableCodeSecurityOnCreate = types.BoolValue(true)
	plan.Repositories = types.ListUnknown(advsecRepositoryObjectType)
	resp := &resource.UpdateResponse{State: advsecStateOf(t, r, current)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: advsecPlanOf(t, r, plan), State: advsecStateOf(t, r, current)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state organizationEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.True(t, state.EnableCodeSecurityOnCreate.ValueBool(), "the state holds the written value, not the stale read")
}

func TestOrganizationEnablement_Update_FailsWhenTheWriteNeverShows(t *testing.T) {
	advsecFastSettle(t, 30*time.Millisecond)
	f := advsecNewFakeClient()
	f.staleReads = 100000
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp := &resource.CreateResponse{State: advsecStateOf(t, r, organizationEnablementModel{})}
	resp.State.Raw = advsecNullRaw(t, r)
	r.Create(context.Background(), resource.CreateRequest{Plan: advsecPlanOf(t, r, organizationEnablementUnknownPlan(types.BoolUnknown(), types.BoolValue(true)))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "enableCodeSecurityOnCreate is false, want true")
}

func TestOrganizationEnablement_Read_ReturnsErrors(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = errors.New("kaboom")
	r := &OrganizationEnablementResource{client: f.aggregated()}
	resp := &resource.ReadResponse{State: advsecStateOf(t, r, organizationEnablementModel{ID: types.StringValue(advsecTestOrganizationURL)})}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}

func TestOrganizationEnablement_Delete_SwitchesBothDefaultsOff(t *testing.T) {
	f := advsecNewFakeClient()
	r := &OrganizationEnablementResource{client: f.aggregated()}
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: advsecStateOf(t, r, organizationEnablementModel{ID: types.StringValue(advsecTestOrganizationURL)})}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.scopeUpdates, 1)
	assert.Equal(t, advancedsecurity.EnablementOnCreateSettings{EnableSecretProtectionOnCreate: advsecPtr(false), EnableCodeSecurityOnCreate: advsecPtr(false)}, *f.scopeUpdates[0].EnablementOnCreateSettings)
}

func TestOrganizationEnablement_ImportStateSetsTheOrganizationID(t *testing.T) {
	r := &OrganizationEnablementResource{client: advsecNewFakeClient().aggregated()}
	resp := &resource.ImportStateResponse{State: advsecStateOf(t, r, organizationEnablementModel{})}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "organization"}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state organizationEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, advsecTestOrganizationURL, state.ID.ValueString())

	unconfigured := &OrganizationEnablementResource{}
	resp = &resource.ImportStateResponse{State: advsecStateOf(t, unconfigured, organizationEnablementModel{})}
	unconfigured.ImportState(context.Background(), resource.ImportStateRequest{ID: "organization"}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func projectEnablementUnknownPlan(secret, code types.Bool) projectEnablementModel {
	return projectEnablementModel{
		ID:                             types.StringUnknown(),
		ProjectID:                      types.StringValue(advsecTestProject),
		EnableSecretProtectionOnCreate: secret,
		EnableCodeSecurityOnCreate:     code,
		IsBundledSKU:                   types.BoolUnknown(),
		Repositories:                   types.ListUnknown(advsecRepositoryObjectType),
	}
}

func TestProjectEnablement_Schema(t *testing.T) {
	attrs := advsecResourceSchema(t, NewProjectEnablementResource()).Schema.Attributes
	assert.True(t, attrs["project_id"].IsRequired())
	assert.True(t, attrs["enable_secret_protection_on_create"].IsOptional() && attrs["enable_secret_protection_on_create"].IsComputed())
	assert.True(t, attrs["repositories"].IsComputed())
}

func TestProjectEnablement_Create_WritesToTheProjectAndWaitsForAStaleRead(t *testing.T) {
	advsecFastSettle(t, 5*time.Second)
	f := advsecScopeFakeWithRepositories()
	f.staleReads = 3
	r := &ProjectEnablementResource{client: f.aggregated()}

	resp := &resource.CreateResponse{State: advsecStateOf(t, r, projectEnablementModel{})}
	resp.State.Raw = advsecNullRaw(t, r)
	r.Create(context.Background(), resource.CreateRequest{Plan: advsecPlanOf(t, r, projectEnablementUnknownPlan(types.BoolUnknown(), types.BoolValue(true)))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{advsecTestProject}, f.projects)

	var state projectEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, advsecTestProject, state.ID.ValueString())
	assert.True(t, state.EnableCodeSecurityOnCreate.ValueBool())
	assert.False(t, state.EnableSecretProtectionOnCreate.ValueBool())
	assert.Len(t, advsecRepositoriesOf(t, state.Repositories), 2)
}

func TestProjectEnablement_Read_RemovesTheResourceWhenTheProjectIsGone(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = advsecNotFound
	r := &ProjectEnablementResource{client: f.aggregated()}
	resp := &resource.ReadResponse{State: advsecStateOf(t, r, projectEnablementModel{ID: types.StringValue(advsecTestProject), ProjectID: types.StringValue(advsecTestProject)})}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())

	f.getErr = advsecStatusError(500)
	resp = &resource.ReadResponse{State: advsecStateOf(t, r, projectEnablementModel{ID: types.StringValue(advsecTestProject), ProjectID: types.StringValue(advsecTestProject)})}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestProjectEnablement_Delete_SwitchesBothDefaultsOffForTheProject(t *testing.T) {
	f := advsecNewFakeClient()
	r := &ProjectEnablementResource{client: f.aggregated()}
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: advsecStateOf(t, r, projectEnablementModel{ID: types.StringValue(advsecTestProject), ProjectID: types.StringValue(advsecTestProject)})}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{advsecTestProject}, f.projects)
	assert.False(t, *f.scopeUpdates[0].EnablementOnCreateSettings.EnableCodeSecurityOnCreate)

	f.updateErr = advsecNotFound
	resp = &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: advsecStateOf(t, r, projectEnablementModel{ID: types.StringValue(advsecTestProject), ProjectID: types.StringValue(advsecTestProject)})}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "a project that is already gone is deleted")
}

func TestProjectEnablement_ImportState(t *testing.T) {
	r := &ProjectEnablementResource{client: advsecNewFakeClient().aggregated()}
	resp := &resource.ImportStateResponse{State: advsecStateOf(t, r, projectEnablementModel{})}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: advsecTestProject}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state projectEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, advsecTestProject, state.ProjectID.ValueString())
	assert.Equal(t, advsecTestProject, state.ID.ValueString())

	for _, id := range []string{"", " ", "a/b"} {
		resp := &resource.ImportStateResponse{State: advsecStateOf(t, r, projectEnablementModel{})}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import ID %q is rejected", id)
	}
}
