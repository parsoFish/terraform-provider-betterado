//go:build all || advancedsecurity

package advancedsecurity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// advsecAdoptionDelete runs Delete of a resource for a state; a non-nil record is stored as the
// value recorded at adoption, nil is an imported resource.
func advsecAdoptionDelete(t *testing.T, r resource.Resource, state any, record any) *resource.DeleteResponse {
	t.Helper()
	req := resource.DeleteRequest{State: advsecStateOf(t, r, state)}
	store := advsecInitPrivate(t, &req)
	if record != nil {
		require.False(t, adoption.Record(context.Background(), store, advsecAdoptionPriorKey, record).HasError())
	}
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), req, resp)
	return resp
}

// advsecAdoptionCreate runs Create of a resource and returns the response with its private store.
func advsecAdoptionCreate(t *testing.T, r resource.Resource, plan any) (*resource.CreateResponse, adoption.Store) {
	t.Helper()
	resp := &resource.CreateResponse{State: advsecStateOf(t, r, repositoryEnablementModelZero(r))}
	resp.State.Raw = advsecNullRaw(t, r)
	store := advsecInitPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: advsecPlanOf(t, r, plan)}, resp)
	return resp, store
}

// repositoryEnablementModelZero is the empty model of the resource's schema, used to build a null state.
func repositoryEnablementModelZero(r resource.Resource) any {
	switch r.(type) {
	case *OrganizationEnablementResource:
		return organizationEnablementModel{}
	case *ProjectEnablementResource:
		return projectEnablementModel{}
	default:
		return repositoryEnablementModel{}
	}
}

func advsecAdoptionOnCreate(secret, code bool) *advancedsecurity.EnablementOnCreateSettings {
	return &advancedsecurity.EnablementOnCreateSettings{EnableSecretProtectionOnCreate: &secret, EnableCodeSecurityOnCreate: &code}
}

// ── organisation ──────────────────────────────────────────────────────────────

func TestOrganizationEnablement_Create_RecordsThePriorDefaults(t *testing.T) {
	advsecFastSettle(t, time.Second)
	f := advsecNewFakeClient()
	f.scope.EnablementOnCreateSettings = advsecAdoptionOnCreate(true, false)
	f.visibleScope = f.scope
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp, store := advsecAdoptionCreate(t, r, organizationEnablementUnknownPlan(types.BoolUnknown(), types.BoolValue(true)))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found, diags := adoption.Recorded[advsecScopeRecord](context.Background(), store, advsecAdoptionPriorKey)
	require.False(t, diags.HasError())
	assert.True(t, found)
	assert.Equal(t, advsecScopeRecord{SecretProtection: true, CodeSecurity: false}, prior)
}

// An unset default is off: it is recorded as off, which is what the service applies.
func TestOrganizationEnablement_Create_RecordsAnUnsetDefaultAsOff(t *testing.T) {
	advsecFastSettle(t, time.Second)
	f := advsecNewFakeClient()
	f.scope.EnablementOnCreateSettings = &advancedsecurity.EnablementOnCreateSettings{}
	f.visibleScope = f.scope
	r := &OrganizationEnablementResource{client: f.aggregated()}

	_, store := advsecAdoptionCreate(t, r, organizationEnablementUnknownPlan(types.BoolUnknown(), types.BoolValue(true)))

	prior, found, _ := adoption.Recorded[advsecScopeRecord](context.Background(), store, advsecAdoptionPriorKey)
	assert.True(t, found)
	assert.Equal(t, advsecScopeRecord{}, prior)
}

func TestOrganizationEnablement_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	advsecFastSettle(t, 30*time.Millisecond)
	f := advsecNewFakeClient()
	f.scope.EnablementOnCreateSettings = advsecAdoptionOnCreate(true, false)
	f.visibleScope = f.scope
	f.staleReads = 100000
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp, store := advsecAdoptionCreate(t, r, organizationEnablementUnknownPlan(types.BoolUnknown(), types.BoolValue(true)))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the write")
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	prior, found, _ := adoption.Recorded[advsecScopeRecord](context.Background(), store, advsecAdoptionPriorKey)
	assert.True(t, found)
	assert.Equal(t, advsecScopeRecord{SecretProtection: true}, prior)
}

func TestOrganizationEnablement_Create_ReadErrorBeforeTheWriteWritesNothing(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = errors.New("kaboom")
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp, _ := advsecAdoptionCreate(t, r, organizationEnablementUnknownPlan(types.BoolUnknown(), types.BoolValue(true)))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
	assert.Empty(t, f.scopeUpdates)
}

func TestOrganizationEnablement_Delete_RestoresTheRecordedDefaultsAndReadsThemBack(t *testing.T) {
	advsecFastSettle(t, 5*time.Second)
	f := advsecNewFakeClient()
	f.scope.EnablementOnCreateSettings = advsecAdoptionOnCreate(false, true)
	f.visibleScope = f.scope
	f.staleReads = 2
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp := advsecAdoptionDelete(t, r, organizationEnablementModel{ID: types.StringValue(advsecTestOrganizationURL)}, advsecScopeRecord{SecretProtection: true})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.scopeUpdates, 1)
	assert.Equal(t, *advsecAdoptionOnCreate(true, false), *f.scopeUpdates[0].EnablementOnCreateSettings, "a default that was on is put back on, not switched off")
	assert.True(t, *f.scope.EnablementOnCreateSettings.EnableSecretProtectionOnCreate)
	assert.False(t, *f.scope.EnablementOnCreateSettings.EnableCodeSecurityOnCreate)
}

func TestOrganizationEnablement_Delete_ReportsARefusedRestore(t *testing.T) {
	f := advsecNewFakeClient()
	f.updateErr = errors.New("billing is not set up")
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp := advsecAdoptionDelete(t, r, organizationEnablementModel{ID: types.StringValue(advsecTestOrganizationURL)}, advsecScopeRecord{SecretProtection: true})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "billing is not set up")
}

func TestOrganizationEnablement_Delete_ReportsValuesTheServiceDoesNotTakeBack(t *testing.T) {
	advsecFastSettle(t, 30*time.Millisecond)
	f := advsecNewFakeClient()
	f.staleReads = 100000
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp := advsecAdoptionDelete(t, r, organizationEnablementModel{ID: types.StringValue(advsecTestOrganizationURL)}, advsecScopeRecord{SecretProtection: true})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestOrganizationEnablement_Delete_ImportedLeavesTheDefaults(t *testing.T) {
	f := advsecNewFakeClient()
	r := &OrganizationEnablementResource{client: f.aggregated()}

	resp := advsecAdoptionDelete(t, r, organizationEnablementModel{ID: types.StringValue(advsecTestOrganizationURL)}, nil)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, f.scopeUpdates)
}

// ── project ───────────────────────────────────────────────────────────────────

func TestProjectEnablement_Create_RecordsThePriorDefaults(t *testing.T) {
	advsecFastSettle(t, time.Second)
	f := advsecNewFakeClient()
	f.scope.EnablementOnCreateSettings = advsecAdoptionOnCreate(false, true)
	f.visibleScope = f.scope
	r := &ProjectEnablementResource{client: f.aggregated()}

	resp, store := advsecAdoptionCreate(t, r, projectEnablementUnknownPlan(types.BoolValue(true), types.BoolUnknown()))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found, _ := adoption.Recorded[advsecScopeRecord](context.Background(), store, advsecAdoptionPriorKey)
	assert.True(t, found)
	assert.Equal(t, advsecScopeRecord{CodeSecurity: true}, prior)
}

func TestProjectEnablement_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	advsecFastSettle(t, 30*time.Millisecond)
	f := advsecNewFakeClient()
	f.staleReads = 100000
	r := &ProjectEnablementResource{client: f.aggregated()}

	resp, store := advsecAdoptionCreate(t, r, projectEnablementUnknownPlan(types.BoolValue(true), types.BoolUnknown()))

	require.True(t, resp.Diagnostics.HasError())
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	_, found, _ := adoption.Recorded[advsecScopeRecord](context.Background(), store, advsecAdoptionPriorKey)
	assert.True(t, found)
}

func TestProjectEnablement_Delete_RestoresTheRecordedDefaults(t *testing.T) {
	advsecFastSettle(t, time.Second)
	f := advsecNewFakeClient()
	f.scope.EnablementOnCreateSettings = advsecAdoptionOnCreate(true, true)
	f.visibleScope = f.scope
	r := &ProjectEnablementResource{client: f.aggregated()}
	state := projectEnablementModel{ID: types.StringValue(advsecTestProject), ProjectID: types.StringValue(advsecTestProject)}

	resp := advsecAdoptionDelete(t, r, state, advsecScopeRecord{CodeSecurity: true})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, []string{advsecTestProject}, f.projects)
	assert.Equal(t, *advsecAdoptionOnCreate(false, true), *f.scopeUpdates[0].EnablementOnCreateSettings)
}

func TestProjectEnablement_Delete_GoneProjectIsNotAnErrorButOtherErrorsAre(t *testing.T) {
	state := projectEnablementModel{ID: types.StringValue(advsecTestProject), ProjectID: types.StringValue(advsecTestProject)}

	gone := advsecNewFakeClient()
	gone.updateErr = advsecNotFound
	r := &ProjectEnablementResource{client: gone.aggregated()}
	assert.False(t, advsecAdoptionDelete(t, r, state, advsecScopeRecord{}).Diagnostics.HasError(), "a project that is already gone has nothing to restore")

	broken := advsecNewFakeClient()
	broken.updateErr = errors.New("forbidden")
	r = &ProjectEnablementResource{client: broken.aggregated()}
	resp := advsecAdoptionDelete(t, r, state, advsecScopeRecord{})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "forbidden")
}

func TestProjectEnablement_Delete_ImportedLeavesTheDefaults(t *testing.T) {
	f := advsecNewFakeClient()
	r := &ProjectEnablementResource{client: f.aggregated()}
	state := projectEnablementModel{ID: types.StringValue(advsecTestProject), ProjectID: types.StringValue(advsecTestProject)}

	resp := advsecAdoptionDelete(t, r, state, nil)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, f.scopeUpdates)
}

// ── repository ────────────────────────────────────────────────────────────────

func advsecAdoptionRepositoryState() repositoryEnablementModel {
	return repositoryEnablementModel{ProjectID: types.StringValue(advsecTestProject), RepositoryID: types.StringValue(advsecTestRepository)}
}

func TestRepositoryEnablement_Create_RecordsThePriorSettings(t *testing.T) {
	advsecFastSettle(t, time.Second)
	f := advsecNewFakeClient()
	f.repo.SecretProtectionFeatures.SecretProtectionEnabled = advsecPtr(true)
	f.repo.CodeSecurityFeatures.DependabotEnabled = advsecPtr(true)
	f.visibleRepo = f.repo
	r := repositoryEnablementTestResource(f)

	resp, store := advsecAdoptionCreate(t, r, repositoryEnablementUnknownPlan(func(m *repositoryEnablementModel) {
		m.CodeSecurityEnabled = types.BoolValue(true)
	}))

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	prior, found, diags := adoption.Recorded[repositoryEnablementRecord](context.Background(), store, advsecAdoptionPriorKey)
	require.False(t, diags.HasError())
	assert.True(t, found)
	assert.Equal(t, repositoryEnablementRecord{
		SecretProtection: advsecPtr(true), CodeSecurity: advsecPtr(false), Dependabot: advsecPtr(true),
	}, prior, "a flag the service never set stays unset in the record")
}

func TestRepositoryEnablement_Create_KeepsStateAndRecordWhenTheSettleFails(t *testing.T) {
	advsecFastSettle(t, 30*time.Millisecond)
	f := advsecNewFakeClient()
	f.staleReads = 100000
	r := repositoryEnablementTestResource(f)

	resp, store := advsecAdoptionCreate(t, r, repositoryEnablementUnknownPlan(func(m *repositoryEnablementModel) {
		m.SecretProtectionEnabled = types.BoolValue(true)
	}))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the write")
	require.False(t, resp.State.Raw.IsNull(), "the state must be saved before the error")
	assert.True(t, resp.State.Raw.IsFullyKnown())
	prior, found, _ := adoption.Recorded[repositoryEnablementRecord](context.Background(), store, advsecAdoptionPriorKey)
	assert.True(t, found)
	assert.False(t, *prior.SecretProtection)
}

func TestRepositoryEnablement_Create_ReadErrorBeforeTheWriteWritesNothing(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = errors.New("kaboom")
	r := repositoryEnablementTestResource(f)

	resp, _ := advsecAdoptionCreate(t, r, repositoryEnablementUnknownPlan(func(m *repositoryEnablementModel) {
		m.SecretProtectionEnabled = types.BoolValue(true)
	}))

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
	assert.Empty(t, f.repoUpdates)
}

// Delete puts back what the repository had: a feature that was on stays on, one that was off goes
// off, and a flag the service never set (it cannot be unset) goes off if the resource switched it on.
func TestRepositoryEnablement_Delete_RestoresTheRecordedSettingsAndReadsThemBack(t *testing.T) {
	advsecFastSettle(t, 5*time.Second)
	f := advsecNewFakeClient()
	f.repo.SecretProtectionFeatures.SecretProtectionEnabled = advsecPtr(false)
	f.repo.CodeSecurityFeatures = &advancedsecurity.CodeSecurityFeatures{
		CodeSecurityEnabled: advsecPtr(true), DependabotEnabled: advsecPtr(true), CodeQLEnabled: advsecPtr(true),
	}
	f.visibleRepo = f.repo
	f.staleReads = 2
	r := repositoryEnablementTestResource(f)
	record := repositoryEnablementRecord{SecretProtection: advsecPtr(true), CodeSecurity: advsecPtr(false), Dependabot: advsecPtr(false)}

	resp := advsecAdoptionDelete(t, r, advsecAdoptionRepositoryState(), record)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, f.repoUpdates, 1)
	assert.Equal(t, advancedsecurity.RepoEnablement{
		SecretProtectionFeatures: &advancedsecurity.SecretProtectionFeatures{SecretProtectionEnabled: advsecPtr(true)},
		CodeSecurityFeatures: &advancedsecurity.CodeSecurityFeatures{
			CodeSecurityEnabled: advsecPtr(false), DependabotEnabled: advsecPtr(false), CodeQLEnabled: advsecPtr(false),
		},
	}, f.repoUpdates[0])
	assert.True(t, *f.repo.SecretProtectionFeatures.SecretProtectionEnabled)
	assert.False(t, *f.repo.CodeSecurityFeatures.CodeSecurityEnabled)
}

func TestRepositoryEnablement_Delete_ReportsARefusedRestore(t *testing.T) {
	f := advsecNewFakeClient()
	f.updateErr = errors.New("forbidden")
	r := repositoryEnablementTestResource(f)

	resp := advsecAdoptionDelete(t, r, advsecAdoptionRepositoryState(), repositoryEnablementRecord{SecretProtection: advsecPtr(true)})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "forbidden")
}

func TestRepositoryEnablement_Delete_ReportsSettingsTheServiceDoesNotTakeBack(t *testing.T) {
	advsecFastSettle(t, 30*time.Millisecond)
	f := advsecNewFakeClient()
	f.staleReads = 100000
	r := repositoryEnablementTestResource(f)

	resp := advsecAdoptionDelete(t, r, advsecAdoptionRepositoryState(), repositoryEnablementRecord{SecretProtection: advsecPtr(true)})

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "could not be put back")
}

func TestRepositoryEnablement_Delete_GoneRepositoryIsNotAnError(t *testing.T) {
	f := advsecNewFakeClient()
	f.updateErr = advsecNotFound
	r := repositoryEnablementTestResource(f)

	resp := advsecAdoptionDelete(t, r, advsecAdoptionRepositoryState(), repositoryEnablementRecord{SecretProtection: advsecPtr(true)})

	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestRepositoryEnablement_Delete_ImportedLeavesTheSettings(t *testing.T) {
	f := advsecNewFakeClient()
	r := repositoryEnablementTestResource(f)

	resp := advsecAdoptionDelete(t, r, advsecAdoptionRepositoryState(), nil)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, f.repoUpdates)
}
