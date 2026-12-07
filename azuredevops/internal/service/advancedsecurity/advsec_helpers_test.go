//go:build all || advancedsecurity

package advancedsecurity

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
	"github.com/stretchr/testify/require"
)

const (
	advsecTestOrganizationURL = "https://dev.azure.com/contoso"
	advsecTestProject         = "11111111-1111-1111-1111-111111111111"
	advsecTestRepository      = "22222222-2222-2222-2222-222222222222"
)

func advsecPtr[T any](v T) *T { return &v }

// advsecFakeClient is an in-memory Advanced Security service. A write changes
// the stored settings at once but the next staleReads reads still answer with
// what was visible before it, as the service's replicas do.
type advsecFakeClient struct {
	mu sync.Mutex

	repo  advancedsecurity.RepoEnablement
	scope advancedsecurity.ScopeEnablement

	visibleRepo  advancedsecurity.RepoEnablement
	visibleScope advancedsecurity.ScopeEnablement

	staleReads int
	pending    int

	getErr    error
	updateErr error

	repoUpdates  []advancedsecurity.RepoEnablement
	scopeUpdates []advancedsecurity.ScopeEnablementUpdate
	projects     []string
}

func advsecNewFakeClient() *advsecFakeClient {
	f := &advsecFakeClient{
		repo: advancedsecurity.RepoEnablement{
			IsBundledSKU:             advsecPtr(false),
			ProjectID:                advsecPtr(advsecTestProject),
			RepositoryID:             advsecPtr(advsecTestRepository),
			SecretProtectionFeatures: &advancedsecurity.SecretProtectionFeatures{SecretProtectionEnabled: advsecPtr(false), SecretProtectionChangedBy: advsecPtr("00000000-0000-0000-0000-000000000000")},
			CodeSecurityFeatures:     &advancedsecurity.CodeSecurityFeatures{CodeSecurityEnabled: advsecPtr(false)},
		},
		scope: advancedsecurity.ScopeEnablement{
			IsBundledSKU:               advsecPtr(false),
			EnablementOnCreateSettings: &advancedsecurity.EnablementOnCreateSettings{EnableSecretProtectionOnCreate: advsecPtr(false), EnableCodeSecurityOnCreate: advsecPtr(false)},
		},
	}
	f.visibleRepo, f.visibleScope = f.repo, f.scope
	return f
}

func advsecStatusError(status int) error {
	return azuredevops.WrappedError{StatusCode: &status}
}

func (f *advsecFakeClient) read() (advancedsecurity.RepoEnablement, advancedsecurity.ScopeEnablement) {
	if f.pending > 0 {
		f.pending--
		return f.visibleRepo, f.visibleScope
	}
	f.visibleRepo, f.visibleScope = f.repo, f.scope
	return f.repo, f.scope
}

func (f *advsecFakeClient) GetOrganizationEnablement(context.Context) (*advancedsecurity.ScopeEnablement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	_, scope := f.read()
	return &scope, nil
}

func (f *advsecFakeClient) UpdateOrganizationEnablement(_ context.Context, update advancedsecurity.ScopeEnablementUpdate) error {
	return f.updateScope("", update)
}

func (f *advsecFakeClient) GetProjectEnablement(_ context.Context, _ string) (*advancedsecurity.ScopeEnablement, error) {
	return f.GetOrganizationEnablement(context.Background())
}

func (f *advsecFakeClient) UpdateProjectEnablement(_ context.Context, project string, update advancedsecurity.ScopeEnablementUpdate) error {
	return f.updateScope(project, update)
}

func (f *advsecFakeClient) updateScope(project string, update advancedsecurity.ScopeEnablementUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return f.updateErr
	}
	f.scopeUpdates = append(f.scopeUpdates, update)
	f.projects = append(f.projects, project)
	if u := update.EnablementOnCreateSettings; u != nil {
		settings := *f.scope.EnablementOnCreateSettings
		if u.EnableSecretProtectionOnCreate != nil {
			settings.EnableSecretProtectionOnCreate = u.EnableSecretProtectionOnCreate
		}
		if u.EnableCodeSecurityOnCreate != nil {
			settings.EnableCodeSecurityOnCreate = u.EnableCodeSecurityOnCreate
		}
		f.scope.EnablementOnCreateSettings = &settings
	}
	f.pending = f.staleReads
	return nil
}

func (f *advsecFakeClient) GetRepositoryEnablement(_ context.Context, _, _ string) (*advancedsecurity.RepoEnablement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	repo, _ := f.read()
	return &repo, nil
}

func (f *advsecFakeClient) UpdateRepositoryEnablement(_ context.Context, _, _ string, update advancedsecurity.RepoEnablement) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return f.updateErr
	}
	f.repoUpdates = append(f.repoUpdates, update)
	secret := *f.repo.SecretProtectionFeatures
	if u := update.SecretProtectionFeatures; u != nil && u.SecretProtectionEnabled != nil {
		secret.SecretProtectionEnabled = u.SecretProtectionEnabled
	}
	code := *f.repo.CodeSecurityFeatures
	if u := update.CodeSecurityFeatures; u != nil {
		for _, pair := range []struct{ dst, src **bool }{
			{&code.CodeSecurityEnabled, &u.CodeSecurityEnabled},
			{&code.DependabotEnabled, &u.DependabotEnabled},
			{&code.DependencyScanningInjectionEnabled, &u.DependencyScanningInjectionEnabled},
			{&code.CodeQLEnabled, &u.CodeQLEnabled},
			{&code.AutofixEnabled, &u.AutofixEnabled},
			{&code.MalwareAlertsEnabled, &u.MalwareAlertsEnabled},
		} {
			if *pair.src != nil {
				*pair.dst = *pair.src
			}
		}
	}
	f.repo.SecretProtectionFeatures, f.repo.CodeSecurityFeatures = &secret, &code
	f.pending = f.staleReads
	return nil
}

func (f *advsecFakeClient) aggregated() *client.AggregatedClient {
	return &client.AggregatedClient{AdvancedSecurityClient: f, OrganizationURL: advsecTestOrganizationURL, Ctx: context.Background()}
}

// advsecFastSettle shortens the wait for a write to show; the returned
// restore is registered with the test.
func advsecFastSettle(t *testing.T, timeout time.Duration) {
	t.Helper()
	oldTimeout, oldInterval := advsecSettleTimeout, advsecSettleInterval
	advsecSettleTimeout, advsecSettleInterval = timeout, time.Millisecond
	t.Cleanup(func() { advsecSettleTimeout, advsecSettleInterval = oldTimeout, oldInterval })
}

func advsecResourceSchema(t *testing.T, r resource.Resource) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, resp.Schema.ValidateImplementation(context.Background()))
	return resp
}

func advsecNullRaw(t *testing.T, r resource.Resource) tftypes.Value {
	t.Helper()
	return tftypes.NewValue(advsecResourceSchema(t, r).Schema.Type().TerraformType(context.Background()), nil)
}

// advsecWithRepositoriesList gives a model whose repositories list was left at
// its zero value a null list, which is what the schema needs to render it.
func advsecWithRepositoriesList(model any) any {
	switch m := model.(type) {
	case organizationEnablementModel:
		if m.Repositories.ElementType(context.Background()) == nil {
			m.Repositories = types.ListNull(advsecRepositoryObjectType)
		}
		return m
	case projectEnablementModel:
		if m.Repositories.ElementType(context.Background()) == nil {
			m.Repositories = types.ListNull(advsecRepositoryObjectType)
		}
		return m
	}
	return model
}

// advsecPlanOf renders a model as a plan; attributes the model leaves at their
// zero value are null.
func advsecPlanOf(t *testing.T, r resource.Resource, model any) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: advsecResourceSchema(t, r).Schema, Raw: advsecNullRaw(t, r)}
	model = advsecWithRepositoriesList(model)
	require.False(t, plan.Set(context.Background(), model).HasError())
	return plan
}

// advsecStateOf renders a model as a state.
func advsecStateOf(t *testing.T, r resource.Resource, model any) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: advsecResourceSchema(t, r).Schema, Raw: advsecNullRaw(t, r)}
	model = advsecWithRepositoriesList(model)
	require.False(t, state.Set(context.Background(), model).HasError())
	return state
}

func advsecDataSourceRead(t *testing.T, ds datasource.DataSource, values map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.(tftypes.Object).AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range values {
		vals[k] = v
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

var advsecNotFound = advsecStatusError(http.StatusNotFound)

// advsecRepositoriesOf converts a repositories list of a state to its entries.
func advsecRepositoriesOf(t *testing.T, list types.List) []advsecRepositoryEntry {
	t.Helper()
	require.False(t, list.IsNull() || list.IsUnknown(), "the repositories list is known after the apply")
	var entries []advsecRepositoryEntry
	require.False(t, list.ElementsAs(context.Background(), &entries, false).HasError())
	return entries
}
