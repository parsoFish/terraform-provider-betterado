package testutils

import (
	"context"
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

// poolTestLeasedByHand renames a free standing project to name as a lease does, with
// another team beside its default team, and returns it.
func poolTestLeasedByHand(t *testing.T, api *poolFakeAPI, name string) poolProject {
	t.Helper()
	standing := poolStandingName(1)
	id := api.addLive(standing)
	api.teams[id] = append(api.teams[id], poolTeam{ID: "other-" + id.String(), Name: "Another Team"})
	if err := api.RenameProject(context.Background(), id, name); err != nil {
		t.Fatalf("rename: %v", err)
	}
	return poolProject{ID: id, Name: name, Was: standing}
}

func TestPoolRenameDefaultTeam(t *testing.T) {
	const newName = "test-acc-new0123456"
	for _, hide := range []bool{false, true} {
		api := newPoolFakeAPI()
		leased := poolTestLeasedByHand(t, api, newName)
		api.hideDefaultFor[leased.ID] = hide
		info, err := api.Get(context.Background(), leased.ID)
		if err != nil || info == nil {
			t.Fatalf("fake Get = %v, %v", info, err)
		}

		if err := poolRenameDefaultTeam(context.Background(), api, leased, info, poolTestOptions()); err != nil {
			t.Fatalf("hidden default team %v: rename: %v", hide, err)
		}
		if len(api.renames) != 1 || api.renames[0] != newName+" Team" {
			t.Fatalf("hidden default team %v: renames = %v, want one to %q", hide, api.renames, newName+" Team")
		}
		for _, team := range api.teams[leased.ID] {
			if team.Name != "Another Team" && team.Name != newName+" Team" {
				t.Fatalf("a team has the unexpected name %q: %v", team.Name, api.teams[leased.ID])
			}
		}

		// already named as a fresh project's team: no further call
		if err := poolRenameDefaultTeam(context.Background(), api, leased, info, poolTestOptions()); err != nil || len(api.renames) != 1 {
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
	api := newPoolFakeAPI()
	api.renameFails = 3
	leased := poolTestLeasedByHand(t, api, "test-acc-new0123456")
	info, _ := api.Get(context.Background(), leased.ID) //nolint:errcheck // the fake never fails
	opts := poolTestOptions()
	opts.TeamWait = 500 * time.Millisecond
	if err := poolRenameDefaultTeam(context.Background(), api, leased, info, opts); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if len(api.renames) != 1 {
		t.Fatalf("renames = %v, want the one that finally succeeded", api.renames)
	}

	api = newPoolFakeAPI()
	api.renameFails = 1000
	leased = poolTestLeasedByHand(t, api, "test-acc-new0123456")
	info, _ = api.Get(context.Background(), leased.ID) //nolint:errcheck // the fake never fails
	err := poolRenameDefaultTeam(context.Background(), api, leased, info, poolTestOptions())
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("error = %v, want the last rename error after the bounded wait", err)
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
		"ReadBackWait": opts.ReadBackWait, "TeamWait": opts.TeamWait, "PollInterval": opts.PollInterval,
		"RenameWait": opts.RenameWait, "LeaseWait": opts.LeaseWait, "LeasePoll": opts.LeasePoll,
		"ClaimWait": opts.ClaimWait, "ClaimPoll": opts.ClaimPoll, "GroupWait": opts.GroupWait,
	} {
		if d <= 0 {
			t.Errorf("%s = %s, want a positive bound", name, d)
		}
	}
	if opts.Intn == nil {
		t.Error("Intn is not set")
	}
}

func TestSkipIfProjectPoolCannotServe(t *testing.T) {
	t.Setenv(ProjectPoolEnvVar, "1")
	sub := &testing.T{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		SkipIfProjectPoolCannotServe(sub, "a Tfvc project")
	}()
	<-done
	if !sub.Skipped() {
		t.Fatal("the test is not skipped with the pool on")
	}
}
