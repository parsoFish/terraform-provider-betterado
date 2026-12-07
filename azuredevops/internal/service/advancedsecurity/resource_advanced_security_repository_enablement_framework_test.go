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

func repositoryEnablementTestResource(f *advsecFakeClient) *RepositoryEnablementResource {
	return &RepositoryEnablementResource{client: f.aggregated()}
}

// repositoryEnablementUnknownPlan is the plan of a create whose config sets only
// the identifiers and the given settings: every other attribute is unknown.
func repositoryEnablementUnknownPlan(set func(*repositoryEnablementModel)) repositoryEnablementModel {
	m := repositoryEnablementModel{
		ID:                                 types.StringUnknown(),
		ProjectID:                          types.StringValue(advsecTestProject),
		RepositoryID:                       types.StringValue(advsecTestRepository),
		SecretProtectionEnabled:            types.BoolUnknown(),
		CodeSecurityEnabled:                types.BoolUnknown(),
		DependabotEnabled:                  types.BoolUnknown(),
		DependencyScanningInjectionEnabled: types.BoolUnknown(),
		CodeQLEnabled:                      types.BoolUnknown(),
		AutofixEnabled:                     types.BoolUnknown(),
		MalwareAlertsEnabled:               types.BoolUnknown(),
		IsBundledSKU:                       types.BoolUnknown(),
		SecretProtectionLastChangedDate:    types.StringUnknown(),
		SecretProtectionChangedBy:          types.StringUnknown(),
		CodeSecurityLastChangedDate:        types.StringUnknown(),
		CodeSecurityChangedBy:              types.StringUnknown(),
	}
	set(&m)
	return m
}

func repositoryEnablementCreate(t *testing.T, r *RepositoryEnablementResource, plan repositoryEnablementModel) (*resource.CreateResponse, repositoryEnablementModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: advsecStateOf(t, r, repositoryEnablementModel{})}
	resp.State.Raw = advsecNullRaw(t, r)
	r.Create(context.Background(), resource.CreateRequest{Plan: advsecPlanOf(t, r, plan)}, resp)
	var state repositoryEnablementModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &state).HasError())
	}
	return resp, state
}

func TestRepositoryEnablement_Schema(t *testing.T) {
	attrs := advsecResourceSchema(t, NewRepositoryEnablementResource()).Schema.Attributes
	for _, name := range []string{"project_id", "repository_id"} {
		assert.True(t, attrs[name].IsRequired(), name)
	}
	for _, name := range []string{"secret_protection_enabled", "code_security_enabled", "dependabot_enabled", "dependency_scanning_injection_enabled", "codeql_enabled", "autofix_enabled", "malware_alerts_enabled"} {
		assert.True(t, attrs[name].IsOptional() && attrs[name].IsComputed(), "%s is optional and computed", name)
	}
	for _, name := range []string{"id", "is_bundled_sku", "secret_protection_last_changed_date", "secret_protection_changed_by", "code_security_last_changed_date", "code_security_changed_by"} {
		assert.True(t, attrs[name].IsComputed() && !attrs[name].IsOptional(), "%s is computed only", name)
	}
}

func TestRepositoryEnablement_Create_SendsOnlyTheSetFieldsAndResolvesTheRest(t *testing.T) {
	advsecFastSettle(t, time.Second)
	f := advsecNewFakeClient()
	r := repositoryEnablementTestResource(f)

	resp, state := repositoryEnablementCreate(t, r, repositoryEnablementUnknownPlan(func(m *repositoryEnablementModel) {
		m.SecretProtectionEnabled = types.BoolValue(true)
		m.CodeQLEnabled = types.BoolValue(true)
	}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.repoUpdates, 1)
	assert.Equal(t, advancedsecurity.RepoEnablement{
		SecretProtectionFeatures: &advancedsecurity.SecretProtectionFeatures{SecretProtectionEnabled: advsecPtr(true)},
		CodeSecurityFeatures:     &advancedsecurity.CodeSecurityFeatures{CodeQLEnabled: advsecPtr(true)},
	}, f.repoUpdates[0], "settings left out of the config are not sent")
	assert.Equal(t, advsecTestProject+"/"+advsecTestRepository, state.ID.ValueString())
	assert.True(t, state.SecretProtectionEnabled.ValueBool())
	assert.True(t, state.CodeQLEnabled.ValueBool())
	assert.False(t, state.CodeSecurityEnabled.IsUnknown(), "a setting left out of the config is resolved from the service")
	assert.False(t, state.CodeSecurityEnabled.ValueBool())
	assert.True(t, state.DependabotEnabled.IsNull(), "a setting the service has not set stays null, not unknown")
	assert.False(t, state.IsBundledSKU.IsUnknown())
	assert.Equal(t, "00000000-0000-0000-0000-000000000000", state.SecretProtectionChangedBy.ValueString())
}

func TestRepositoryEnablement_Create_WithNothingSetOnlyAdoptsTheSettings(t *testing.T) {
	advsecFastSettle(t, time.Second)
	f := advsecNewFakeClient()
	resp, state := repositoryEnablementCreate(t, repositoryEnablementTestResource(f), repositoryEnablementUnknownPlan(func(*repositoryEnablementModel) {}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, f.repoUpdates, "nothing is written when the config sets nothing")
	assert.False(t, state.SecretProtectionEnabled.ValueBool())
}

// A read right after the write can still answer with the old settings: Create
// must wait for the write to show instead of storing the old value.
func TestRepositoryEnablement_Create_WaitsForAStaleRead(t *testing.T) {
	advsecFastSettle(t, 5*time.Second)
	f := advsecNewFakeClient()
	f.staleReads = 4

	resp, state := repositoryEnablementCreate(t, repositoryEnablementTestResource(f), repositoryEnablementUnknownPlan(func(m *repositoryEnablementModel) {
		m.CodeSecurityEnabled = types.BoolValue(true)
	}))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, state.CodeSecurityEnabled.ValueBool(), "the state holds the written value, not the stale read")
}

func TestRepositoryEnablement_Create_FailsClearlyWhenTheWriteNeverShows(t *testing.T) {
	advsecFastSettle(t, 30*time.Millisecond)
	f := advsecNewFakeClient()
	f.staleReads = 100000

	resp, _ := repositoryEnablementCreate(t, repositoryEnablementTestResource(f), repositoryEnablementUnknownPlan(func(m *repositoryEnablementModel) {
		m.SecretProtectionEnabled = types.BoolValue(true)
	}))
	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, "did not show the write")
	assert.Contains(t, detail, "secretProtectionEnabled is false, want true")
}

func TestRepositoryEnablement_Create_ReturnsTheWriteError(t *testing.T) {
	f := advsecNewFakeClient()
	f.updateErr = errors.New("billing is not set up")
	resp, _ := repositoryEnablementCreate(t, repositoryEnablementTestResource(f), repositoryEnablementUnknownPlan(func(m *repositoryEnablementModel) {
		m.SecretProtectionEnabled = types.BoolValue(true)
	}))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "billing is not set up")
}

func TestRepositoryEnablement_Read_RemovesTheResourceWhenTheRepositoryIsGone(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = advsecNotFound
	r := repositoryEnablementTestResource(f)
	resp := &resource.ReadResponse{State: advsecStateOf(t, r, repositoryEnablementModel{ProjectID: types.StringValue(advsecTestProject), RepositoryID: types.StringValue(advsecTestRepository)})}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from the state")
}

func TestRepositoryEnablement_Read_ReturnsOtherErrors(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = advsecStatusError(500)
	r := repositoryEnablementTestResource(f)
	resp := &resource.ReadResponse{State: advsecStateOf(t, r, repositoryEnablementModel{ProjectID: types.StringValue(advsecTestProject), RepositoryID: types.StringValue(advsecTestRepository)})}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error other than 404 never removes the resource")
}

func TestRepositoryEnablement_Update_WritesTheChangedSettingAndWaitsForIt(t *testing.T) {
	advsecFastSettle(t, 5*time.Second)
	f := advsecNewFakeClient()
	r := repositoryEnablementTestResource(f)
	_, created := repositoryEnablementCreate(t, r, repositoryEnablementUnknownPlan(func(m *repositoryEnablementModel) {
		m.CodeSecurityEnabled = types.BoolValue(true)
	}))

	f.staleReads = 3
	plan := created
	plan.CodeSecurityEnabled = types.BoolValue(false)
	plan.AutofixEnabled = types.BoolValue(true)
	resp := &resource.UpdateResponse{State: advsecStateOf(t, r, created)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: advsecPlanOf(t, r, plan), State: advsecStateOf(t, r, created)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state repositoryEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.False(t, state.CodeSecurityEnabled.ValueBool())
	assert.True(t, state.AutofixEnabled.ValueBool())
}

func TestRepositoryEnablement_Delete_SwitchesBothOff(t *testing.T) {
	f := advsecNewFakeClient()
	r := repositoryEnablementTestResource(f)
	state := repositoryEnablementModel{ProjectID: types.StringValue(advsecTestProject), RepositoryID: types.StringValue(advsecTestRepository)}
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: advsecStateOf(t, r, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.repoUpdates, 1)
	assert.Equal(t, advancedsecurity.RepoEnablement{
		SecretProtectionFeatures: &advancedsecurity.SecretProtectionFeatures{SecretProtectionEnabled: advsecPtr(false)},
		CodeSecurityFeatures:     &advancedsecurity.CodeSecurityFeatures{CodeSecurityEnabled: advsecPtr(false)},
	}, f.repoUpdates[0])
}

func TestRepositoryEnablement_Delete_ToleratesAGoneRepositoryAndReturnsOtherErrors(t *testing.T) {
	r := repositoryEnablementTestResource(advsecNewFakeClient())
	state := advsecStateOf(t, r, repositoryEnablementModel{ProjectID: types.StringValue(advsecTestProject), RepositoryID: types.StringValue(advsecTestRepository)})

	gone := advsecNewFakeClient()
	gone.updateErr = advsecNotFound
	resp := &resource.DeleteResponse{}
	repositoryEnablementTestResource(gone).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "a repository that is already gone is deleted")

	broken := advsecNewFakeClient()
	broken.updateErr = errors.New("forbidden")
	resp = &resource.DeleteResponse{}
	repositoryEnablementTestResource(broken).Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestRepositoryEnablement_ImportState(t *testing.T) {
	r := repositoryEnablementTestResource(advsecNewFakeClient())
	resp := &resource.ImportStateResponse{State: advsecStateOf(t, r, repositoryEnablementModel{})}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: advsecTestProject + "/" + advsecTestRepository}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state repositoryEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, advsecTestProject, state.ProjectID.ValueString())
	assert.Equal(t, advsecTestRepository, state.RepositoryID.ValueString())
	assert.Equal(t, advsecTestProject+"/"+advsecTestRepository, state.ID.ValueString())

	for _, id := range []string{"", "only-project", "/repo", "project/", "a/b/c"} {
		resp := &resource.ImportStateResponse{State: advsecStateOf(t, r, repositoryEnablementModel{})}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import ID %q is rejected", id)
	}
}

func TestRepositoryEnablement_NeedsAConfiguredProvider(t *testing.T) {
	r := &RepositoryEnablementResource{}
	resp := &resource.ReadResponse{State: advsecStateOf(t, r, repositoryEnablementModel{ProjectID: types.StringValue("p"), RepositoryID: types.StringValue("r")})}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}
