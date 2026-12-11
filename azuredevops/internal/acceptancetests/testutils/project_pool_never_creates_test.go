package testutils

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
)

// poolCountingAPI counts every call to the fake, reads included.
type poolCountingAPI struct {
	*poolFakeAPI
	mu    sync.Mutex
	calls []string
}

func (c *poolCountingAPI) note(call string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, call)
}

func (c *poolCountingAPI) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

func (c *poolCountingAPI) RenameProject(ctx context.Context, id uuid.UUID, name string) error {
	c.note("RenameProject")
	return c.poolFakeAPI.RenameProject(ctx, id, name)
}

func (c *poolCountingAPI) Get(ctx context.Context, id uuid.UUID) (*poolProjectInfo, error) {
	c.note("Get")
	return c.poolFakeAPI.Get(ctx, id)
}

func (c *poolCountingAPI) ListTeams(ctx context.Context, id uuid.UUID) ([]poolTeam, error) {
	c.note("ListTeams")
	return c.poolFakeAPI.ListTeams(ctx, id)
}

func (c *poolCountingAPI) RenameTeam(ctx context.Context, id uuid.UUID, teamID, name string) error {
	c.note("RenameTeam")
	return c.poolFakeAPI.RenameTeam(ctx, id, teamID, name)
}

func (c *poolCountingAPI) GroupNames(ctx context.Context, id uuid.UUID) ([]string, error) {
	c.note("GroupNames")
	return c.poolFakeAPI.GroupNames(ctx, id)
}

func (c *poolCountingAPI) ListLive(ctx context.Context) (poolLiveProjects, error) {
	c.note("ListLive")
	return c.poolFakeAPI.ListLive(ctx)
}

// The compile-time proof that the pool cannot create, restore or delete a project: it
// reaches the organisation through poolAPI, and these are the only methods it has.
var _ interface {
	RenameProject(context.Context, uuid.UUID, string) error
	Get(context.Context, uuid.UUID) (*poolProjectInfo, error)
	ListTeams(context.Context, uuid.UUID) ([]poolTeam, error)
	RenameTeam(context.Context, uuid.UUID, string, string) error
	GroupNames(context.Context, uuid.UUID) ([]string, error)
	ListLive(context.Context) (poolLiveProjects, error)
} = poolAPI(nil)

func TestPoolWrapper_anUnservableConfigurationIsAnErrorAndMakesNoCall(t *testing.T) {
	for _, c := range []struct {
		label string
		known map[string]string
		want  []string
	}{
		{"Tfvc", map[string]string{"name": "test-acc-new0123456", "version_control": "Tfvc"}, []string{"Tfvc", "never creates a project"}},
		{"Scrum", map[string]string{"name": "test-acc-new0123456", "work_item_template": "Scrum"}, []string{"Scrum", "no project was created"}},
		{"a name that is not generated", map[string]string{"name": "Fabrikam", "version_control": "Git"}, []string{"Fabrikam", "not a generated fixture name"}},
	} {
		t.Run(c.label, func(t *testing.T) {
			fake := newPoolFakeAPI()
			poolStandingTestRange(fake, 2)
			api := &poolCountingAPI{poolFakeAPI: fake}
			wrapper := poolTestWrapper(t, api)
			wrapper.bring = func(context.Context, resource.CreateRequest, uuid.UUID) (tfsdk.State, diag.Diagnostics) {
				t.Error("an unservable plan must not reach the real Read and Update")
				return tfsdk.State{}, nil
			}
			plan := poolTestPlan(t, c.known)
			resp := poolTestCreateResponse(plan)
			wrapper.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

			if !resp.Diagnostics.HasError() {
				t.Fatalf("diagnostics %v, want an error", resp.Diagnostics)
			}
			for _, want := range c.want {
				if !strings.Contains(fmt.Sprint(resp.Diagnostics), want) {
					t.Errorf("diagnostics %v do not say %q", resp.Diagnostics, want)
				}
			}
			if !resp.State.Raw.IsNull() {
				t.Error("no state may be set for a project that was not served")
			}
			if api.count() != 0 {
				t.Errorf("API calls %v, want none", api.calls)
			}
		})
	}
}

func TestPoolWrapper_noFreeStandingProjectIsAnErrorAfterTheWaitWithoutCreatingAnything(t *testing.T) {
	fake := newPoolFakeAPI()
	fake.addLive("test-acc-aaaaaaaaaa") // leased by another test
	fake.addLive("test-acc-bbbbbbbbbb")
	fake.addLive("Fabrikam") // no business of the pool
	api := &poolCountingAPI{poolFakeAPI: fake}
	wrapper := poolTestWrapper(t, api)
	wrapper.bring = poolStandingFreshBring(t)
	resp := poolStandingCreate(t, wrapper, "test-acc-new0123456")

	if !resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics %v, want an error", resp.Diagnostics)
	}
	for _, want := range []string{"no standing project is free", "0 standing projects exist, 2 fixture-named projects are leased", "No project is created or restored"} {
		if !strings.Contains(fmt.Sprint(resp.Diagnostics), want) {
			t.Errorf("diagnostics %v do not say %q", resp.Diagnostics, want)
		}
	}
	if strings.Contains(fmt.Sprint(resp.Diagnostics), "Fabrikam") {
		t.Errorf("diagnostics %v name a project that is not the pool's", resp.Diagnostics)
	}
	if api.count() == 0 {
		t.Error("the lease never looked at the organisation")
	}
	for _, call := range api.calls {
		if call != "ListLive" {
			t.Errorf("a lease with nothing free made the call %q, want only listings", call)
		}
	}
	if fake.renameCallsN != 0 || fake.callLog() != "" {
		t.Errorf("mutating calls %q (renames %d), want none", fake.callLog(), fake.renameCallsN)
	}
}

func TestPoolWrapper_deleteOfAProjectThatIsNotALeasedFixtureIsAnErrorAndMakesNoCall(t *testing.T) {
	id := uuid.New().String()
	for _, name := range []string{"betterado-standing-demo", poolStandingName(1), "Fabrikam", "acctest-test-acc-abcdefghij", "test-acc-abcdefghij-renamed", ""} {
		t.Run(name, func(t *testing.T) {
			fake := newPoolFakeAPI()
			standing := fake.addLive(poolStandingName(1))
			api := &poolCountingAPI{poolFakeAPI: fake}
			wrapper := poolTestWrapper(t, api)
			resp := &resource.DeleteResponse{}
			wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, id, name), resp)

			if !resp.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(resp.Diagnostics), "No call was made") {
				t.Fatalf("diagnostics %v, want an error that says no call was made", resp.Diagnostics)
			}
			if api.count() != 0 || fake.callLog() != "" {
				t.Errorf("API calls %v / %q, want none", api.calls, fake.callLog())
			}
			if fake.nameOf(standing) != poolStandingName(1) {
				t.Errorf("a standing project was touched: %q", fake.nameOf(standing))
			}
		})
	}

	// the project the service shows under another name than the state says is refused too
	fake := newPoolFakeAPI()
	shared := fake.addLive("betterado-standing-demo")
	wrapper := poolTestWrapper(t, fake)
	resp := &resource.DeleteResponse{}
	wrapper.Delete(context.Background(), poolStandingDeleteRequest(t, shared.String(), "test-acc-abcdefghij"), resp)
	if !resp.Diagnostics.HasError() || fake.nameOf(shared) != "betterado-standing-demo" || fake.renameCallsN != 0 {
		t.Fatalf("diagnostics %v, name %q, renames %d; want an error and the project untouched", resp.Diagnostics, fake.nameOf(shared), fake.renameCallsN)
	}
}

func poolUpdateRequest(t *testing.T, was, name string) resource.UpdateRequest {
	t.Helper()
	plan := poolTestPlan(t, map[string]string{"name": name})
	state := poolStandingDeleteRequest(t, uuid.New().String(), was).State
	return resource.UpdateRequest{Plan: plan, State: state}
}

func TestPoolWrapper_updateRefusesAProjectThePoolDidNotLease(t *testing.T) {
	wrapper := poolTestWrapper(t, &poolCountingAPI{poolFakeAPI: newPoolFakeAPI()})
	for _, c := range []struct{ was, name string }{
		{"betterado-standing-demo", "betterado-standing-demo"},
		{"betterado-standing-demo", "test-acc-abcdefghij"},
		{"test-acc-abcdefghij", "test-acc-abcdefghij-renamed"},
	} {
		req := poolUpdateRequest(t, c.was, c.name)
		resp := &resource.UpdateResponse{State: req.State}
		wrapper.Update(context.Background(), req, resp)
		if !resp.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(resp.Diagnostics), "Nothing was changed") {
			t.Errorf("update %q -> %q: diagnostics %v, want a refusal", c.was, c.name, resp.Diagnostics)
		}
	}
}

// poolProjectRouteAllowed lists the two files that still reference a route that creates or
// deletes a project: another change removes both, and this list is then emptied.
var poolProjectRouteAllowed = map[string]bool{
	"shared_fixtures_project.go":              true,
	"resource_variable_group_sharing_test.go": true,
}

// The acceptance package may not create or delete a project by a route of its own: it
// would reach the live organisation whatever the pool does.
func TestAcceptanceTestsHaveNoRouteToCreateOrDeleteAProject(t *testing.T) {
	var offenders []string
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || d.Name() == "project_pool_never_creates_test.go" || poolProjectRouteAllowed[d.Name()] {
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, route := range []string{"QueueCreateProject", "QueueDeleteProject"} {
			if strings.Contains(string(src), route) {
				offenders = append(offenders, fmt.Sprintf("%s references %s", path, route))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(offenders) > 0 {
		t.Fatalf("a route to create or delete a project in the live organisation:\n%s", strings.Join(offenders, "\n"))
	}
}
