package testutils

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	internalprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	coreservice "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/core"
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
	if _, err := GetMuxProviderFactories()["betterado"](); err != nil {
		t.Fatalf("mux factory with the variable: %v", err)
	}
}

// poolFlappingAPI answers "does not exist" for the first reads of a project.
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
	fake := newPoolFakeAPI()
	id := fake.addLive("n")
	api := &poolFlappingAPI{poolFakeAPI: fake, missing: 3}
	opts := poolTestOptions()
	opts.ReadBackWait = 500 * time.Millisecond
	if info, err := poolGetEventually(context.Background(), api, id, opts); err != nil || info == nil || info.Name != "n" {
		t.Fatalf("get = %v, %v; want the project once it is readable", info, err)
	}

	api.missing = 100000
	opts.ReadBackWait = 20 * time.Millisecond
	if _, err := poolGetEventually(context.Background(), api, id, opts); err == nil || !strings.Contains(err.Error(), "not readable") {
		t.Fatalf("error = %v, want the bounded not-readable error", err)
	}
}
