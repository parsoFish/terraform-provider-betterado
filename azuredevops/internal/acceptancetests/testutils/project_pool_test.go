package testutils

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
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
		{"Fabrikam", false},
		{"Contoso Web", false},
		{"AdventureWorks", false},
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

func TestPoolCandidates_keepsOnlyFixtureNames(t *testing.T) {
	fixtureA, fixtureB := poolTestProject("test-acc-abcdefghij"), poolTestProject("test-acc-pool-0123456789")
	excluded := poolTestProject("test-acc-zzzzzzzzzz")
	deleted := []poolProject{
		poolTestProject("Fabrikam"), fixtureA, poolTestProject("Contoso Web"), poolTestProject("test-acc-"),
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
	api := newPoolFakeAPI(poolTestProject("Fabrikam"), poolTestProject("Contoso Web"), poolTestProject("AdventureWorks"), fixture, poolTestProject("test-acc-shortname"))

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
	api := newPoolFakeAPI(poolTestProject("Fabrikam"), poolTestProject("test-acc-"), poolTestProject("real-project"))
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

func TestPoolAcquire_failsClearlyOnceTheBudgetIsSpent(t *testing.T) {
	api := newPoolFakeAPI()
	api.deleted = poolConcurrentFixtures(200)
	for _, p := range api.deleted {
		api.restoreErr[p.ID] = errors.New("restore refused")
	}
	api.restoreDelay = 5 * time.Millisecond

	opts := poolTestOptions()
	opts.Budget = 60 * time.Millisecond
	_, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts)
	if err == nil {
		t.Fatal("acquire succeeded although every restore failed")
	}
	for _, want := range []string{"attempt(s)", "budget 60ms", "restore refused", `"test-acc-new0123456"`, "200 candidate(s)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
	if n := len(api.restoreLog); n < 2 || n >= 200 {
		t.Fatalf("restore calls = %d, want several (the old bound of 6 no longer applies) but stopped by the budget, not by running out of candidates", n)
	}
}

// A run of candidates that cannot be restored (another process holds them) costs time,
// not the test: more than the old 6 candidates are tried while the budget lasts.
func TestPoolAcquire_triesMoreThanSixCandidatesWithinTheBudget(t *testing.T) {
	api := newPoolFakeAPI(poolConcurrentFixtures(10)...)
	for _, p := range api.deleted[:9] {
		api.restoreErr[p.ID] = errors.New("TF200019: the project already exists")
	}

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err != nil || got.ID != api.deleted[9].ID {
		t.Fatalf("acquire = %+v, %v; want the tenth candidate", got, err)
	}
	if len(api.restoreLog) != 10 {
		t.Fatalf("restore calls = %d, want 10", len(api.restoreLog))
	}
}

func TestPoolAcquire_theFirstCandidateIsTriedWhateverTheBudget(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-aaaaaaaaaa"))
	opts := poolTestOptions()
	opts.Budget = 0
	if _, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts); err != nil {
		t.Fatalf("acquire with no budget: %v", err)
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

func TestPoolAcquire_restoresInTwoSteps(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(fixture)

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if want := "restore-only,rename-project"; api.callLog() != want {
		t.Fatalf("calls = %s, want %s: restore without the new name, then rename the project", api.callLog(), want)
	}
	if got.ID != fixture.ID || got.Name != "test-acc-new0123456" || got.Was != fixture.Name {
		t.Fatalf("acquired %+v, want the fixture renamed", got)
	}
	if info := api.live[fixture.ID]; info == nil || info.Name != "test-acc-new0123456" {
		t.Fatalf("live project = %+v, want it renamed", info)
	}
}

func TestPoolAcquire_waitsForTheDefaultTeamBeforeRenamingTheProject(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-aaaaaaaaaa"))
	api.defaultDelay = 4
	opts := poolTestOptions()
	opts.DefaultTeamWait = time.Second
	if _, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts); err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if api.getCalls[api.restoreLog[0]] <= api.defaultDelay {
		t.Fatalf("project read %d times, want it polled until the default team showed", api.getCalls[api.restoreLog[0]])
	}
}

// Under load most restored projects never report a default team (37 of 48 in the
// concurrent probe) and their default team renames all the same: such a project is used.
func TestPoolAcquire_goesOnWithAProjectThatReportsNoDefaultTeam(t *testing.T) {
	quiet, good := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(quiet, good)
	api.hideDefaultFor[quiet.ID] = true
	opts := poolTestOptions()
	opts.DefaultTeamWait = 5 * time.Millisecond

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts)
	if err != nil || got.ID != quiet.ID {
		t.Fatalf("acquire = %+v, %v; want the first candidate although it reports no default team", got, err)
	}
	if len(api.softDeleted) != 0 {
		t.Fatalf("soft deletes = %v, want none", api.softDeleted)
	}
	if info := api.live[quiet.ID]; info == nil || info.Name != "test-acc-new0123456" {
		t.Fatalf("live project = %+v, want it renamed", info)
	}
	// its default team is then found by its old name in the team list
	info, _ := api.Get(context.Background(), got.ID) //nolint:errcheck // the fake never fails
	if err := poolRenameDefaultTeam(context.Background(), api, got, info, poolTestOptions()); err != nil {
		t.Fatalf("renaming the default team of a project that reported none: %v", err)
	}
}

func TestPoolAcquire_aContextThatEndsDuringTheDefaultTeamWaitPutsTheProjectBack(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(fixture)
	api.hideDefaultFor[fixture.ID] = true
	opts := poolTestOptions()
	opts.DefaultTeamWait = time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	if _, err := poolAcquire(ctx, api, "test-acc-new0123456", nil, opts); err == nil {
		t.Fatal("acquire succeeded although its context ended")
	}
	if len(api.softDeleted) != 1 || api.softDeleted[0] != fixture.ID || len(api.live) != 0 {
		t.Fatalf("soft deletes = %v, live = %v; want the restored project put back", api.softDeleted, api.live)
	}
}

// Right after a restore the rename can be refused for a while ("ongoing work for the
// team project", seen in the concurrent probe): the rename is retried, not given up.
func TestPoolAcquire_retriesTheProjectRenameWhileTheRestoreIsAtWork(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(fixture)
	api.projectRenameFails = 5
	opts := poolTestOptions()
	opts.RenameWait = time.Second

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts)
	if err != nil || got.ID != fixture.ID {
		t.Fatalf("acquire = %+v, %v; want the project once the rename was accepted", got, err)
	}
	if len(api.softDeleted) != 0 {
		t.Fatalf("soft deletes = %v, want none", api.softDeleted)
	}
}

func TestPoolAcquire_putsBackAProjectThatCannotBeRenamed(t *testing.T) {
	stuck, good := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(stuck, good)
	api.projectRenameErr[stuck.ID] = errors.New("rename refused")

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err != nil || got.ID != good.ID {
		t.Fatalf("acquire = %+v, %v; want the other project", got, err)
	}
	if len(api.softDeleted) != 1 || api.softDeleted[0] != stuck.ID {
		t.Fatalf("soft deletes = %v, want the project that could not be renamed put back", api.softDeleted)
	}
}

// A rename is not visible at once: a project still wellFormed under the name it was
// restored with is the rename's lag, not a project another process took.
func TestPoolAcquire_waitsForTheRenameToShow(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(fixture)
	api.renameLag = 5
	opts := poolTestOptions()
	opts.RestoreWait = time.Second

	got, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, opts)
	if err != nil || got.ID != fixture.ID {
		t.Fatalf("acquire = %+v, %v; want the project once its new name showed", got, err)
	}
	if len(api.softDeleted) != 0 {
		t.Fatalf("soft deletes = %v, want none", api.softDeleted)
	}
}

func TestPoolAcquire_putsBackAProjectWhoseRenameNeverShows(t *testing.T) {
	fixture := poolTestProject("test-acc-aaaaaaaaaa")
	api := newPoolFakeAPI(fixture)
	api.renameLag = 1_000_000
	_, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions())
	if err == nil || errors.Is(err, errPoolTaken) {
		t.Fatalf("error = %v, want a timeout that is not \"taken by another process\"", err)
	}
	if len(api.softDeleted) != 1 || api.softDeleted[0] != fixture.ID {
		t.Fatalf("soft deletes = %v, want the project put back: its rename may still land", api.softDeleted)
	}
}

func TestPoolAcquire_leavesAProjectAnotherProcessTookAlone(t *testing.T) {
	taken, good := poolTestProject("test-acc-aaaaaaaaaa"), poolTestProject("test-acc-bbbbbbbbbb")
	api := newPoolFakeAPI(taken, good)
	api.takenBy[taken.ID] = "test-acc-other012345"
	if _, err := poolAcquire(context.Background(), api, "test-acc-new0123456", nil, poolTestOptions()); err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if len(api.softDeleted) != 0 {
		t.Fatalf("soft deletes = %v: a project another process restored is not the pool's to delete", api.softDeleted)
	}
}

func TestPoolRenameDefaultTeam(t *testing.T) {
	const newName = "test-acc-new0123456"
	for _, hide := range []bool{false, true} {
		fixture := poolTestProject("test-acc-aaaaaaaaaa")
		api := newPoolFakeAPI(fixture)
		api.hideDefault = hide
		var restored poolProject
		if hide {
			// an acquire refuses a project that reports no default team: restore by hand
			if err := api.Restore(context.Background(), fixture.ID, newName); err != nil {
				t.Fatalf("restore: %v", err)
			}
			restored = poolProject{ID: fixture.ID, Name: newName, Was: fixture.Name}
		} else {
			var err error
			if restored, err = poolAcquire(context.Background(), api, newName, nil, poolTestOptions()); err != nil {
				t.Fatalf("acquire: %v", err)
			}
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

func TestPoolSoftDeleteRestored_softDeletesAndWaits(t *testing.T) {
	id := uuid.New()
	api := newPoolFakeAPI()
	api.live[id] = &poolProjectInfo{Name: "p", State: poolWellFormedState}
	if err := poolSoftDeleteRestored(context.Background(), api, id, poolTestOptions()); err != nil {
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

// Every bound of the production options is set: a zero wait would make the loop it
// bounds give up at its first miss.
func TestDefaultPoolOptions_everyBoundIsSet(t *testing.T) {
	opts := defaultPoolOptions()
	for name, d := range map[string]time.Duration{
		"Budget": opts.Budget, "RestoreWait": opts.RestoreWait, "TeamWait": opts.TeamWait, "DeleteWait": opts.DeleteWait,
		"PollInterval": opts.PollInterval, "DefaultTeamWait": opts.DefaultTeamWait, "RenameWait": opts.RenameWait,
	} {
		if d <= 0 {
			t.Errorf("%s = %s, want a positive bound", name, d)
		}
	}
	if opts.Budget != 5*time.Minute {
		t.Errorf("Budget = %s, want 5m", opts.Budget)
	}
	if opts.Intn == nil {
		t.Error("Intn is not set")
	}
}
