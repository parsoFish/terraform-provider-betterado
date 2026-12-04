package testutils

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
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

func TestPoolFixtureNameFilter(t *testing.T) {
	cases := []struct {
		name  string
		match bool
	}{
		{"test-acc-abcdefghij", true},
		{"test-acc-0123456789", true},
		{"test-acc-pool-abcdefghij", true},
		{"test-acc-p185r-dh4xbioqzj", true},
		{"test-acc-12345678-abcdefghij", true},
		// real-looking names and the real projects must never match
		{"Ohana", false},
		{"DPLife", false},
		{"PublicProjects", false},
		{"betterado-standing-demo", false},
		{"my-test-acc-abcdefghij", false},
		{"Test-Acc-abcdefghij", false},
		{"TEST-ACC-ABCDEFGHIJ", false},
		// wrong shapes after the prefix
		{"test-acc-", false},
		{"test-acc", false},
		{"", false},
		{"test-acc-abcdefghi", false},            // 9 random characters
		{"test-acc-abcdefghijk", false},          // 11 random characters
		{"test-acc-pool-abcdefghi", false},       // 9 after a tag
		{"test-acc-pool-abcdefghijk", false},     // 11 after a tag
		{"test-acc-123456789-abcdefghij", false}, // tag longer than 8
		{"test-acc--abcdefghij", false},          // empty tag
		{"test-acc-po_ol-abcdefghij", false},
		{"test-acc-pool-abcdefghij-renamed", false},
		{"acctest-test-acc-abcdefghij", false},
		{"test-acc-abcdefghij ", false},
		{" test-acc-abcdefghij", false},
		{"test-acc-abcdefghij\n", false},
		{"test-acc-abcde fghij", false},
		{"test-acc-abcdefghi.", false},
		{"AccTestabcdefghij", false}, // the sweeper's other prefix is not the pool's business
	}
	for _, c := range cases {
		if got := isPoolFixtureName(c.name); got != c.match {
			t.Errorf("isPoolFixtureName(%q) = %v, want %v", c.name, got, c.match)
		}
	}
}

func TestPoolFixtureNameFilter_acceptsGeneratedNames(t *testing.T) {
	for _, tag := range []string{"", "pool", "p042"} {
		t.Setenv(RunTagEnvVar, tag)
		for i := 0; i < 50; i++ {
			if name := GenerateResourceName(); !isPoolFixtureName(name) {
				t.Fatalf("generated name %q (tag %q) is not a pool fixture name", name, tag)
			}
		}
	}
}

func TestProjectPoolEnabled(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{{"1", true}, {"", false}, {"0", false}, {"true", false}, {"yes", false}, {" 1", false}, {"11", false}}
	for _, c := range cases {
		t.Setenv(ProjectPoolEnvVar, c.value)
		if got := ProjectPoolEnabled(); got != c.want {
			t.Errorf("%s=%q: enabled = %v, want %v", ProjectPoolEnvVar, c.value, got, c.want)
		}
	}
}

// poolFakeAPI is an in-memory poolAPI.
type poolFakeAPI struct {
	mu          sync.Mutex
	deleted     []poolProject
	listErr     error
	restoreErr  map[uuid.UUID]error  // restore calls that fail
	takenBy     map[uuid.UUID]string // a project another process renamed first
	live        map[uuid.UUID]*poolProjectInfo
	teams       map[uuid.UUID][]poolTeam
	brokenTeam  map[uuid.UUID]bool // RenameTeam always answers "does not exist" for these
	renameFails int                // RenameTeam answers "does not exist" this many times first
	hideDefault bool               // Get does not report the default team of a restored project
	restoreLog  []uuid.UUID
	renames     []string
	softDeleted []uuid.UUID
}

func newPoolFakeAPI(deleted ...poolProject) *poolFakeAPI {
	return &poolFakeAPI{
		deleted:    deleted,
		restoreErr: map[uuid.UUID]error{},
		takenBy:    map[uuid.UUID]string{},
		live:       map[uuid.UUID]*poolProjectInfo{},
		teams:      map[uuid.UUID][]poolTeam{},
	}
}

func (f *poolFakeAPI) ListDeleted(context.Context) ([]poolProject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]poolProject(nil), f.deleted...), f.listErr
}

func (f *poolFakeAPI) Restore(_ context.Context, id uuid.UUID, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restoreLog = append(f.restoreLog, id)
	if err := f.restoreErr[id]; err != nil {
		return err
	}
	if other := f.takenBy[id]; other != "" {
		name = other
	}
	oldName := "old"
	for _, p := range f.deleted {
		if p.ID == id {
			oldName = p.Name
		}
	}
	teamID := "team-" + id.String()
	f.teams[id] = []poolTeam{{ID: "other-" + id.String(), Name: "Another Team"}, {ID: teamID, Name: oldName + " Team"}}
	info := &poolProjectInfo{Name: name, State: poolWellFormedState, DefaultTeamID: teamID, DefaultTeamName: oldName + " Team"}
	if f.hideDefault {
		info.DefaultTeamID, info.DefaultTeamName = "", ""
	}
	f.live[id] = info
	return nil
}

func (f *poolFakeAPI) Get(_ context.Context, id uuid.UUID) (*poolProjectInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if info, ok := f.live[id]; ok {
		copied := *info
		return &copied, nil
	}
	return nil, nil
}

func (f *poolFakeAPI) ListTeams(_ context.Context, id uuid.UUID) ([]poolTeam, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]poolTeam(nil), f.teams[id]...), nil
}

func (f *poolFakeAPI) RenameTeam(_ context.Context, id uuid.UUID, teamID, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.brokenTeam[id] {
		return errors.New("the team does not exist, or you do not have permission to access it")
	}
	if f.renameFails > 0 {
		f.renameFails--
		return errors.New("the team does not exist, or you do not have permission to access it")
	}
	f.renames = append(f.renames, name)
	for i := range f.teams[id] {
		if f.teams[id][i].ID == teamID {
			f.teams[id][i].Name = name
		}
	}
	return nil
}

func (f *poolFakeAPI) SoftDelete(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.softDeleted = append(f.softDeleted, id)
	delete(f.live, id)
	return nil
}

func poolTestOptions() poolOptions {
	return poolOptions{
		MaxAttempts:  4,
		RestoreWait:  40 * time.Millisecond,
		TeamWait:     40 * time.Millisecond,
		DeleteWait:   40 * time.Millisecond,
		PollInterval: time.Millisecond,
		Intn:         func(int) int { return 0 },
	}
}

func poolTestProject(name string) poolProject {
	return poolProject{ID: uuid.New(), Name: name}
}

func TestPoolCandidates_keepsOnlyFixtureNames(t *testing.T) {
	fixtureA, fixtureB := poolTestProject("test-acc-abcdefghij"), poolTestProject("test-acc-pool-0123456789")
	excluded := poolTestProject("test-acc-zzzzzzzzzz")
	deleted := []poolProject{
		poolTestProject("Ohana"), fixtureA, poolTestProject("DPLife"), poolTestProject("test-acc-"),
		fixtureB, poolTestProject("betterado-standing-demo"), excluded, poolTestProject("prod-test-acc-abcdefghij"),
	}
	got := poolCandidates(deleted, map[uuid.UUID]struct{}{excluded.ID: {}})
	if len(got) != 2 || got[0] != fixtureA || got[1] != fixtureB {
		t.Fatalf("candidates = %v, want exactly the two fixture projects", got)
	}
}

func TestPoolPick(t *testing.T) {
	a, b, c := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb"), poolTestProject("test-acc-cccccccccc")
	candidates := []poolProject{a, b, c}
	last := func(n int) int { return n - 1 }

	if got, ok := poolPick(candidates, nil, last); !ok || got != c {
		t.Fatalf("pick = %v, %v; want %v", got, ok, c)
	}
	tried := map[uuid.UUID]struct{}{c.ID: {}}
	if got, ok := poolPick(candidates, tried, last); !ok || got != b {
		t.Fatalf("pick with %v tried = %v, %v; want %v", c.Name, got, ok, b)
	}
	tried[a.ID], tried[b.ID] = struct{}{}, struct{}{}
	if _, ok := poolPick(candidates, tried, last); ok {
		t.Fatal("pick with everything tried must report no candidate")
	}
	if _, ok := poolPick(nil, nil, last); ok {
		t.Fatal("pick from nothing must report no candidate")
	}
}

func TestPoolAcquire_restoresOnlyAFixtureProject(t *testing.T) {
	fixture := poolTestProject("test-acc-abcdefghij")
	api := newPoolFakeAPI(poolTestProject("Ohana"), poolTestProject("DPLife"), poolTestProject("PublicProjects"), fixture, poolTestProject("test-acc-shortname"))

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if got.ID != fixture.ID || got.Name != "test-acc-new0123456" {
		t.Fatalf("acquired %+v, want the fixture project renamed", got)
	}
	if len(api.restoreLog) != 1 || api.restoreLog[0] != fixture.ID {
		t.Fatalf("restore calls %v, want exactly one, for the fixture project", api.restoreLog)
	}
}

func TestPoolAcquire_neverRestoresWhenNothingMatches(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("Ohana"), poolTestProject("test-acc-"), poolTestProject("real-project"))
	_, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err == nil || !strings.Contains(err.Error(), "no soft-deleted project matches the fixture pattern") {
		t.Fatalf("error = %v, want the no-candidate message", err)
	}
	if len(api.restoreLog) != 0 {
		t.Fatalf("restore was called for %v although no project matched", api.restoreLog)
	}
}

func TestPoolAcquire_retriesAnotherCandidateWhenARestoreFails(t *testing.T) {
	a, b, c := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb"), poolTestProject("test-acc-cccccccccc")
	api := newPoolFakeAPI(a, b, c)
	api.restoreErr[a.ID] = errors.New("409 conflict")
	api.restoreErr[b.ID] = errors.New("409 conflict")

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if got.ID != c.ID {
		t.Fatalf("acquired %v, want the third candidate", got.ID)
	}
	if len(api.restoreLog) != 3 {
		t.Fatalf("restore calls %v, want 3 (two failures, one success)", api.restoreLog)
	}
}

func TestPoolAcquire_movesOnWhenAnotherProcessTookTheCandidate(t *testing.T) {
	a, b := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(a, b)
	api.takenBy[a.ID] = "test-acc-other012345" // another process wins the race for a

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if got.ID != b.ID {
		t.Fatalf("acquired %v, want the second candidate", got.ID)
	}
}

func TestPoolAcquire_failsClearlyAfterTheBoundedAttempts(t *testing.T) {
	var deleted []poolProject
	api := newPoolFakeAPI()
	for i := 0; i < 10; i++ {
		p := poolTestProject(fmt.Sprintf("test-acc-%010d", i))
		deleted = append(deleted, p)
		api.restoreErr[p.ID] = errors.New("restore refused")
	}
	api.deleted = deleted

	opts := poolTestOptions()
	opts.MaxAttempts = 3
	_, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts)
	if err == nil {
		t.Fatal("acquire succeeded although every restore failed")
	}
	for _, want := range []string{"after 3 attempt(s)", "restore refused", `"test-acc-new0123456"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
	if len(api.restoreLog) != 3 {
		t.Fatalf("restore calls = %d, want the bound of 3", len(api.restoreLog))
	}
}

func TestPoolAcquire_listErrorAndContext(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-aaaaaaaaaa"))
	api.listErr = errors.New("boom")
	if _, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions()); err == nil || !strings.Contains(err.Error(), "listing deleted projects") {
		t.Fatalf("error = %v, want the list failure", err)
	}

	api = newPoolFakeAPI(poolTestProject("test-acc-aaaaaaaaaa"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := poolAcquire(ctx, api, "test-acc-new0123456", nil, poolTestOptions()); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if len(api.restoreLog) != 0 {
		t.Fatal("a cancelled context must not restore anything")
	}
}

func TestPoolAcquire_respectsExclusions(t *testing.T) {
	a, b := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(a, b)
	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", map[uuid.UUID]struct{}{a.ID: {}}, poolTestOptions())
	if err != nil || got.ID != b.ID {
		t.Fatalf("acquire = %v, %v; want the non-excluded project", got, err)
	}
}

func TestPoolRenameDefaultTeam(t *testing.T) {
	const newName = "test-acc-new0123456"
	for _, hide := range []bool{false, true} {
		fixture := poolTestProject("test-acc-aaaaaaaaaa")
		api := newPoolFakeAPI(fixture)
		api.hideDefault = hide
		restored, err := poolAcquire(context.Background(), api, newName, nil, poolTestOptions())
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}
		info, err := api.Get(context.Background(), restored.ID)
		if err != nil || info == nil {
			t.Fatalf("fake Get = %v, %v", info, err)
		}

		if err := poolRenameDefaultTeam(context.Background(), api, restored, info, poolTestOptions()); err != nil {
			t.Fatalf("hidden default team %v: rename: %v", hide, err)
		}
		if len(api.renames) != 1 || api.renames[0] != newName+" Team" {
			t.Fatalf("hidden default team %v: renames = %v, want one to %q", hide, api.renames, newName+" Team")
		}
		for _, team := range api.teams[restored.ID] {
			if team.Name == "Another Team" && team.ID != "other-"+restored.ID.String() {
				t.Fatalf("another team was touched: %v", api.teams[restored.ID])
			}
		}

		// already named as a fresh project's team: no further call
		if err := poolRenameDefaultTeam(context.Background(), api, restored, info, poolTestOptions()); err != nil || len(api.renames) != 1 {
			t.Fatalf("second rename: err=%v renames=%v, want no further call", err, api.renames)
		}
	}

	// no team carries the old name and the project reports none: a clear error, nothing renamed
	api := newPoolFakeAPI()
	missing := poolProject{ID: uuid.New(), Name: newName, Was: "test-acc-gone000000"}
	err := poolRenameDefaultTeam(context.Background(), api, missing, &poolProjectInfo{}, poolTestOptions())
	if err == nil || !strings.Contains(err.Error(), "could not be renamed") || len(api.renames) != 0 {
		t.Fatalf("error = %v, renames = %v; want the not-found error and no rename", err, api.renames)
	}
}

func TestPoolRenameDefaultTeam_retriesWhileTheTeamIsNotYetUpdatable(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-aaaaaaaaaa"))
	api.renameFails = 3
	restored, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	info, _ := api.Get(context.Background(), restored.ID) //nolint:errcheck // the fake never fails
	opts := poolTestOptions()
	opts.TeamWait = 500 * time.Millisecond
	if err := poolRenameDefaultTeam(context.Background(), api, restored, info, opts); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if len(api.renames) != 1 {
		t.Fatalf("renames = %v, want the one that finally succeeded", api.renames)
	}

	api = newPoolFakeAPI(poolTestProject("test-acc-bbbbbbbbbb"))
	api.renameFails = 1000
	restored, err = poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	info, _ = api.Get(context.Background(), restored.ID) //nolint:errcheck // the fake never fails
	err = poolRenameDefaultTeam(context.Background(), api, restored, info, poolTestOptions())
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("error = %v, want the last rename error after the bounded wait", err)
	}
}

func TestPoolRelease_softDeletesAndWaits(t *testing.T) {
	id := uuid.New()
	api := newPoolFakeAPI()
	api.live[id] = &poolProjectInfo{Name: "p", State: poolWellFormedState}
	if err := poolRelease(context.Background(), api, id, poolTestOptions()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if len(api.softDeleted) != 1 || api.softDeleted[0] != id {
		t.Fatalf("soft deletes = %v, want [%v]", api.softDeleted, id)
	}
}

func TestPoolUnservableReason(t *testing.T) {
	cases := []struct {
		versionControl, template string
		servable                 bool
	}{
		{"", "", true},
		{"Git", "", true},
		{"", "Agile", true},
		{"Git", "Agile", true},
		{"Tfvc", "", false},
		{"", "Scrum", false},
		{"", "CMMI", false},
		{"Git", "Basic", false},
		{"Tfvc", "Agile", false},
		{"git", "", false}, // the real resource's validator takes exactly Git or Tfvc
	}
	for _, c := range cases {
		reason := poolUnservableReason(c.versionControl, c.template)
		if (reason == "") != c.servable {
			t.Errorf("poolUnservableReason(%q, %q) = %q, servable want %v", c.versionControl, c.template, reason, c.servable)
		}
	}
}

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

func poolTestWrapper(api poolAPI) *poolProjectResource {
	poolRejected.Lock()
	poolRejected.ids = map[uuid.UUID]struct{}{}
	poolRejected.Unlock()
	wrapper := poolWrapProjectResource(coreservice.NewProjectResource()).(*poolProjectResource)
	wrapper.client = &client.AggregatedClient{}
	wrapper.newAPI = func(*client.AggregatedClient) poolAPI { return api }
	wrapper.opts = poolTestOptions()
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
		wrapper := poolTestWrapper(api)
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
	wrapper := poolTestWrapper(api)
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
	wrapper := poolTestWrapper(api)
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
	wrapper := poolTestWrapper(api)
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
	wrapper := poolTestWrapper(api)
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

func TestAcceptanceProvider_wrapperOnlyWhenPooled(t *testing.T) {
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
	nameA, nameB, nameC := "test-acc-aaaaaaaaaa", "Ohana", "test-acc-cccccccccc"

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
