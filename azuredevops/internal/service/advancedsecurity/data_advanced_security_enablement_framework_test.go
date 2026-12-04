//go:build all || advancedsecurity

package advancedsecurity

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOrganizationEnablementDataSource_ReadsTheDefaultsAndRepositories(t *testing.T) {
	f := advsecScopeFakeWithRepositories()
	f.scope.EnablementOnCreateSettings.EnableCodeSecurityOnCreate = advsecPtr(true)
	f.scope.IsBundledSKU = advsecPtr(true)
	f.visibleScope = f.scope
	ds := &OrganizationEnablementDataSource{client: f.aggregated()}

	resp := advsecDataSourceRead(t, ds, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state organizationEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, advsecTestOrganizationURL, state.ID.ValueString())
	assert.True(t, state.EnableCodeSecurityOnCreate.ValueBool())
	assert.False(t, state.EnableSecretProtectionOnCreate.ValueBool())
	assert.True(t, state.IsBundledSKU.ValueBool())
	require.Len(t, advsecRepositoriesOf(t, state.Repositories), 2)
	assert.Equal(t, "p-a", advsecRepositoriesOf(t, state.Repositories)[0].ProjectID.ValueString())
	assert.True(t, advsecRepositoriesOf(t, state.Repositories)[1].SecretProtectionEnabled.ValueBool())
	assert.True(t, advsecRepositoriesOf(t, state.Repositories)[1].CodeSecurityEnabled.IsNull(), "a field the service omits is null")
}

func TestOrganizationEnablementDataSource_NoRepositoriesIsAnEmptyList(t *testing.T) {
	resp := advsecDataSourceRead(t, &OrganizationEnablementDataSource{client: advsecNewFakeClient().aggregated()}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var repositories []advsecRepositoryEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("repositories"), &repositories).HasError())
	assert.NotNil(t, repositories)
	assert.Empty(t, repositories)
}

func TestOrganizationEnablementDataSource_ReturnsErrors(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = errors.New("kaboom")
	resp := advsecDataSourceRead(t, &OrganizationEnablementDataSource{client: f.aggregated()}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")

	resp = advsecDataSourceRead(t, &OrganizationEnablementDataSource{client: &client.AggregatedClient{}}, nil)
	assert.True(t, resp.Diagnostics.HasError(), "a provider without the client reports it")
}

func TestProjectEnablementDataSource_ReadsTheProject(t *testing.T) {
	f := advsecScopeFakeWithRepositories()
	ds := &ProjectEnablementDataSource{client: f.aggregated()}

	resp := advsecDataSourceRead(t, ds, map[string]tftypes.Value{"project_id": tftypes.NewValue(tftypes.String, advsecTestProject)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state projectEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, advsecTestProject, state.ProjectID.ValueString())
	assert.Equal(t, advsecTestProject, state.ID.ValueString())
	assert.Len(t, advsecRepositoriesOf(t, state.Repositories), 2)
	assert.False(t, state.EnableSecretProtectionOnCreate.ValueBool())
}

func TestProjectEnablementDataSource_ReturnsErrors(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = advsecNotFound
	resp := advsecDataSourceRead(t, &ProjectEnablementDataSource{client: f.aggregated()}, map[string]tftypes.Value{"project_id": tftypes.NewValue(tftypes.String, "missing")})
	assert.True(t, resp.Diagnostics.HasError(), "a project that does not exist is an error, not an empty result")
}

func TestRepositoryEnablementDataSource_ReadsTheRepository(t *testing.T) {
	f := advsecNewFakeClient()
	f.repo.SecretProtectionFeatures = &advancedsecurity.SecretProtectionFeatures{
		SecretProtectionEnabled:                   advsecPtr(true),
		SecretProtectionEnablementLastChangedDate: advsecPtr("2026-01-31T06:37:10.5666667Z"),
		SecretProtectionChangedBy:                 advsecPtr("user-1"),
	}
	f.repo.CodeSecurityFeatures = &advancedsecurity.CodeSecurityFeatures{CodeSecurityEnabled: advsecPtr(true), DependabotEnabled: advsecPtr(true), CodeQLEnabled: advsecPtr(false)}
	f.visibleRepo = f.repo
	ds := &RepositoryEnablementDataSource{client: f.aggregated()}

	resp := advsecDataSourceRead(t, ds, map[string]tftypes.Value{
		"project_id":    tftypes.NewValue(tftypes.String, advsecTestProject),
		"repository_id": tftypes.NewValue(tftypes.String, advsecTestRepository),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state repositoryEnablementModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, advsecTestProject+"/"+advsecTestRepository, state.ID.ValueString())
	assert.True(t, state.SecretProtectionEnabled.ValueBool())
	assert.Equal(t, "2026-01-31T06:37:10.5666667Z", state.SecretProtectionLastChangedDate.ValueString())
	assert.Equal(t, "user-1", state.SecretProtectionChangedBy.ValueString())
	assert.True(t, state.CodeSecurityEnabled.ValueBool())
	assert.True(t, state.DependabotEnabled.ValueBool())
	assert.False(t, state.CodeQLEnabled.ValueBool())
	assert.True(t, state.AutofixEnabled.IsNull())
}

func TestRepositoryEnablementDataSource_ReturnsErrors(t *testing.T) {
	f := advsecNewFakeClient()
	f.getErr = errors.New("kaboom")
	resp := advsecDataSourceRead(t, &RepositoryEnablementDataSource{client: f.aggregated()}, map[string]tftypes.Value{
		"project_id":    tftypes.NewValue(tftypes.String, "p"),
		"repository_id": tftypes.NewValue(tftypes.String, "r"),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")
}
