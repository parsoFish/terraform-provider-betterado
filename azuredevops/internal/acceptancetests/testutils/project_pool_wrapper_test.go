package testutils

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	internalprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	coreservice "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/core"
	"go.uber.org/mock/gomock"
)

// --- the wrapper -------------------------------------------------------------

func poolTestSchemaType(t *testing.T) (resource.SchemaResponse, tftypes.Object) {
	t.Helper()
	projectResource := coreservice.NewProjectResource()
	resp := resource.SchemaResponse{}
	projectResource.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	objectType, ok := resp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	if !ok {
		t.Fatal("the project schema is not an object type")
	}
	return resp, objectType
}

// poolTestPlan builds a create plan: the given attributes known, the rest unknown
// (the attribute types decide what "unknown" means), timeouts null.
func poolTestPlan(t *testing.T, known map[string]string) tfsdk.Plan {
	t.Helper()
	schemaResp, objectType := poolTestSchemaType(t)
	values := map[string]tftypes.Value{}
	for attr, typ := range objectType.AttributeTypes {
		switch {
		case attr == "timeouts":
			values[attr] = tftypes.NewValue(typ, nil)
		case known[attr] != "":
			values[attr] = tftypes.NewValue(tftypes.String, known[attr])
		default:
			values[attr] = tftypes.NewValue(typ, tftypes.UnknownValue)
		}
	}
	return tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objectType, values)}
}

func poolTestWrapper(t *testing.T, api poolAPI) *poolProjectResource {
	t.Helper()
	poolRejected.Lock()
	poolRejected.ids = map[uuid.UUID]struct{}{}
	poolRejected.Unlock()
	wrapper := poolWrapProjectResource(coreservice.NewProjectResource()).(*poolProjectResource)
	wrapper.client = &client.AggregatedClient{}
	wrapper.newAPI = func(*client.AggregatedClient) poolAPI { return api }
	wrapper.opts = poolTestOptions()
	wrapper.state = nil // never the state directory of the environment the tests run in
	lock, err := newPoolFileLock(t.TempDir(), "https://example.invalid/fabrikam")
	if err != nil {
		t.Fatal(err)
	}
	wrapper.lock = lock // never the lock file of the environment the tests run in
	return wrapper
}

func poolTestCreateResponse(plan tfsdk.Plan) *resource.CreateResponse {
	return &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Raw.Type(), nil)}}
}

func TestPoolWrapper_fallsThroughToTheRealCreateWithAWarning(t *testing.T) {
	for _, known := range []map[string]string{
		{"name": "test-acc-new0123456", "version_control": "Tfvc"},
		{"name": "test-acc-new0123456", "work_item_template": "Scrum"},
	} {
		api := newPoolFakeAPI(poolTestProject("test-acc-aaaaaaaaaa"))
		wrapper := poolTestWrapper(t, api)
		realCalls := 0
		wrapper.createReal = func(context.Context, resource.CreateRequest, *resource.CreateResponse) { realCalls++ }

		plan := poolTestPlan(t, known)
		resp := poolTestCreateResponse(plan)
		wrapper.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

		if realCalls != 1 {
			t.Errorf("%v: real Create ran %d times, want 1", known, realCalls)
		}
		if len(api.restoreLog) != 0 {
			t.Errorf("%v: the pool restored %v for a configuration it cannot serve", known, api.restoreLog)
		}
		warnings := resp.Diagnostics.WarningsCount()
		if warnings != 1 || resp.Diagnostics.HasError() {
			t.Errorf("%v: diagnostics = %v, want exactly one warning and no error", known, resp.Diagnostics)
		}
		if got := resp.Diagnostics[0].Summary(); !strings.Contains(got, "could not serve") {
			t.Errorf("%v: warning summary %q does not say the pool could not serve the configuration", known, got)
		}
	}
}

func TestPoolWrapper_servesAPlanFromARestoredProject(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(fixture)
	wrapper := poolTestWrapper(t, api)
	wrapper.createReal = func(context.Context, resource.CreateRequest, *resource.CreateResponse) {
		t.Error("the real Create must not run for a servable plan")
	}
	var broughtID uuid.UUID
	wrapper.bring = func(_ context.Context, req resource.CreateRequest, id uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		broughtID = id
		return tfsdk.State{Schema: req.Plan.Schema, Raw: poolFreshState(t, "Git", "Agile")}, nil
	}

	plan := poolTestPlan(t, map[string]string{"name": "test-acc-new0123456", "version_control": "Git"})
	resp := poolTestCreateResponse(plan)
	wrapper.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if broughtID != fixture.ID {
		t.Fatalf("brought %v to the plan, want %v", broughtID, fixture.ID)
	}
	if len(api.renames) != 1 || api.renames[0] != "test-acc-new0123456 Team" {
		t.Fatalf("team renames = %v, want the fresh-project name", api.renames)
	}
	if resp.State.Raw.IsNull() {
		t.Fatal("Create returned no state")
	}
	if len(api.softDeleted) != 0 {
		t.Fatalf("a served project was soft-deleted: %v", api.softDeleted)
	}
}

func TestPoolWrapper_softDeletesTheRestoredProjectWhenReadOrUpdateFail(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(fixture)
	wrapper := poolTestWrapper(t, api)
	wrapper.bring = func(context.Context, resource.CreateRequest, uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		var diags diag.Diagnostics
		diags.AddError("updating project", "boom")
		return tfsdk.State{}, diags
	}

	plan := poolTestPlan(t, map[string]string{"name": "test-acc-new0123456"})
	resp := poolTestCreateResponse(plan)
	wrapper.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	if !resp.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(resp.Diagnostics), "boom") {
		t.Fatalf("diagnostics %v must carry the update error", resp.Diagnostics)
	}
	if len(api.softDeleted) != 1 || api.softDeleted[0] != fixture.ID {
		t.Fatalf("soft deletes = %v, want the restored project %v", api.softDeleted, fixture.ID)
	}
	if len(api.live) != 0 {
		t.Fatalf("a restored project is still live: %v", api.live)
	}
}

func TestPoolWrapper_putsBackAProjectWhoseDefaultTeamCannotBeRenamed(t *testing.T) {
	broken, good := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(broken, good)
	api.brokenTeam = map[uuid.UUID]bool{broken.ID: true}
	wrapper := poolTestWrapper(t, api)
	wrapper.bring = func(_ context.Context, req resource.CreateRequest, _ uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		return tfsdk.State{Schema: req.Plan.Schema, Raw: poolFreshState(t, "Git", "Agile")}, nil
	}

	plan := poolTestPlan(t, map[string]string{"name": "test-acc-new0123456"})
	resp := poolTestCreateResponse(plan)
	wrapper.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if len(api.softDeleted) != 1 || api.softDeleted[0] != broken.ID {
		t.Fatalf("soft deletes = %v, want the project with the broken team put back", api.softDeleted)
	}
	if _, live := api.live[good.ID]; !live {
		t.Fatal("the project with a working team must be the one served")
	}
	if _, remembered := poolRejectedSnapshot()[broken.ID]; !remembered {
		t.Fatal("the unusable project must be remembered for the rest of the process")
	}
}

func TestPoolWrapper_putsBackAProjectThatIsNotAgileGit(t *testing.T) {
	scrum, agile := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(scrum, agile)
	wrapper := poolTestWrapper(t, api)
	wrapper.bring = func(_ context.Context, req resource.CreateRequest, id uuid.UUID) (tfsdk.State, diag.Diagnostics) {
		template := "Agile"
		if id == scrum.ID {
			template = "Scrum"
		}
		return tfsdk.State{Schema: req.Plan.Schema, Raw: poolFreshState(t, "Git", template)}, nil
	}

	plan := poolTestPlan(t, map[string]string{"name": "test-acc-new0123456"})
	resp := poolTestCreateResponse(plan)
	wrapper.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	if len(api.softDeleted) != 1 || api.softDeleted[0] != scrum.ID {
		t.Fatalf("soft deletes = %v, want the Scrum project put back", api.softDeleted)
	}
	if _, live := api.live[agile.ID]; !live {
		t.Fatal("the Agile project must be the one served")
	}
}

func poolFreshState(t *testing.T, versionControl, template string) tftypes.Value {
	t.Helper()
	_, objectType := poolTestSchemaType(t)
	values := map[string]tftypes.Value{}
	for attr, typ := range objectType.AttributeTypes {
		values[attr] = tftypes.NewValue(typ, nil)
	}
	values["version_control"] = tftypes.NewValue(tftypes.String, versionControl)
	values["work_item_template"] = tftypes.NewValue(tftypes.String, template)
	return tftypes.NewValue(objectType, values)
}

func TestPoolSeedStateAndResolveUnknowns(t *testing.T) {
	plan := poolTestPlan(t, map[string]string{"name": "test-acc-new0123456", "description": "d"})
	id := uuid.New()

	seed, err := poolSeedState(plan.Raw, id)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedValues := map[string]tftypes.Value{}
	if err := seed.As(&seedValues); err != nil {
		t.Fatal(err)
	}
	var seedID string
	if err := seedValues["id"].As(&seedID); err != nil || seedID != id.String() {
		t.Fatalf("seed id = %q (%v), want %s", seedID, err, id)
	}
	if !seedValues["name"].IsNull() || !seedValues["state"].IsNull() {
		t.Fatal("every attribute but the id must start null")
	}

	// a state as the real Read would leave it
	state := map[string]tftypes.Value{}
	for attr, value := range seedValues {
		state[attr] = value
	}
	state["state"] = tftypes.NewValue(tftypes.String, "wellFormed")
	state["name"] = tftypes.NewValue(tftypes.String, "test-acc-new0123456")
	stateValue := tftypes.NewValue(seed.Type(), state)

	resolved, err := poolResolveUnknowns(plan.Raw, stateValue)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	resolvedValues := map[string]tftypes.Value{}
	if err := resolved.As(&resolvedValues); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := resolvedValues["state"].As(&got); err != nil || got != "wellFormed" {
		t.Fatalf("resolved state = %q (%v), want wellFormed taken from the state", got, err)
	}
	if err := resolvedValues["description"].As(&got); err != nil || got != "d" {
		t.Fatalf("a known plan value must stay: description = %q (%v)", got, err)
	}
	if !resolvedValues["revision"].IsNull() {
		t.Fatal("an unknown with a null state value resolves to null, as the state has it")
	}
}

// --- installation ------------------------------------------------------------

func poolProjectResourceFrom(t *testing.T, p interface {
	Resources(context.Context) []func() resource.Resource
},
) (resource.Resource, int) {
	t.Helper()
	var project resource.Resource
	factories := p.Resources(context.Background())
	for _, factory := range factories {
		r := factory()
		if poolResourceTypeName(context.Background(), r) == poolProjectTypeName {
			project = r
		}
	}
	return project, len(factories)
}

func TestPoolProvider_wrapperOnlyWhenPooled(t *testing.T) {
	plain := newAcceptanceProvider(false)
	if _, wrapped := plain.(*poolProvider); wrapped {
		t.Fatal("the provider is wrapped although the pool is off")
	}
	if _, ok := plain.(*internalprovider.BetteradoFrameworkProvider); !ok {
		t.Fatalf("the unpooled provider is a %T, want the real framework provider", plain)
	}
	plainResource, plainCount := poolProjectResourceFrom(t, plain.(*internalprovider.BetteradoFrameworkProvider))
	if _, ok := plainResource.(*coreservice.ProjectResource); !ok {
		t.Fatalf("unpooled betterado_project is a %T, want *core.ProjectResource", plainResource)
	}

	pooled := newAcceptanceProvider(true)
	wrapper, ok := pooled.(*poolProvider)
	if !ok {
		t.Fatalf("the pooled provider is a %T, want *poolProvider", pooled)
	}
	pooledResource, pooledCount := poolProjectResourceFrom(t, wrapper)
	if _, ok := pooledResource.(*poolProjectResource); !ok {
		t.Fatalf("pooled betterado_project is a %T, want *poolProjectResource", pooledResource)
	}
	if plainCount != pooledCount {
		t.Fatalf("the pooled provider serves %d resources, the real one %d", pooledCount, plainCount)
	}
}

func TestProviderFactories_followTheVariable(t *testing.T) {
	t.Setenv(ProjectPoolEnvVar, "")
	if _, err := GetProviderFactories()["betterado"](); err != nil {
		t.Fatalf("factory without the variable: %v", err)
	}
	t.Setenv(ProjectPoolEnvVar, "1")
	if _, err := GetProviderFactories()["betterado"](); err != nil {
		t.Fatalf("factory with the variable: %v", err)
	}
	if _, err := GetProviderFactoriesNoPool()["betterado"](); err != nil {
		t.Fatalf("no-pool factory with the variable: %v", err)
	}
}

func TestSdkPoolAPI_listDeletedFollowsTheContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	coreClient := azdosdkmocks.NewMockCoreClient(ctrl)
	idA, idB, idC := uuid.New(), uuid.New(), uuid.New()
	nameA, nameB, nameC := "test-acc-aaaaaaaaaa", "Fabrikam", "test-acc-cccccccccc"

	first := coreClient.EXPECT().GetProjects(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args core.GetProjectsArgs) (*core.GetProjectsResponseValue, error) {
			if args.StateFilter == nil || *args.StateFilter != core.ProjectStateValues.Deleted {
				t.Errorf("state filter = %v, want deleted", args.StateFilter)
			}
			if args.ContinuationToken != nil {
				t.Errorf("the first page carries token %d", *args.ContinuationToken)
			}
			return &core.GetProjectsResponseValue{
				Value:             []core.TeamProjectReference{{Id: &idA, Name: &nameA}, {Id: &idB, Name: &nameB}},
				ContinuationToken: "2",
			}, nil
		},
	)
	coreClient.EXPECT().GetProjects(gomock.Any(), gomock.Any()).After(first).DoAndReturn(
		func(_ context.Context, args core.GetProjectsArgs) (*core.GetProjectsResponseValue, error) {
			if args.ContinuationToken == nil || *args.ContinuationToken != 2 {
				t.Errorf("second page token = %v, want 2", args.ContinuationToken)
			}
			return &core.GetProjectsResponseValue{Value: []core.TeamProjectReference{{Id: &idC, Name: &nameC}}}, nil
		},
	)

	api := &sdkPoolAPI{client: &client.AggregatedClient{CoreClient: coreClient}}
	got, err := api.ListDeleted(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 3 || got[0].ID != idA || got[2].ID != idC {
		t.Fatalf("listed %v, want the three projects of both pages", got)
	}
}

// poolFlappingAPI answers "does not exist" for the first reads of a restored project.
type poolFlappingAPI struct {
	*poolFakeAPI
	missing int
}

func (f *poolFlappingAPI) Get(ctx context.Context, id uuid.UUID) (*poolProjectInfo, error) {
	f.mu.Lock()
	if f.missing > 0 {
		f.missing--
		f.mu.Unlock()
		return nil, nil
	}
	f.mu.Unlock()
	return f.poolFakeAPI.Get(ctx, id)
}

func TestPoolGetEventually(t *testing.T) {
	fake := newPoolFakeAPI(poolTestProject("test-acc-aaaaaaaaaa"))
	id := fake.deleted[0].ID
	if err := fake.Restore(context.Background(), id, "n"); err != nil {
		t.Fatal(err)
	}
	api := &poolFlappingAPI{poolFakeAPI: fake, missing: 3}
	opts := poolTestOptions()
	opts.RestoreWait = 500 * time.Millisecond
	if info, err := poolGetEventually(context.Background(), api, id, opts); err != nil || info == nil || info.Name != "n" {
		t.Fatalf("get = %v, %v; want the project once it is readable", info, err)
	}

	api.missing = 100000
	opts.RestoreWait = 20 * time.Millisecond
	if _, err := poolGetEventually(context.Background(), api, id, opts); err == nil || !strings.Contains(err.Error(), "not readable") {
		t.Fatalf("error = %v, want the bounded not-readable error", err)
	}
}
