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
)

// poolStandingTestLock returns a lock in a fresh directory.
func poolStandingTestLock(t *testing.T) *poolFileLock {
	t.Helper()
	lock, err := newPoolFileLock(t.TempDir(), "https://example.invalid/fabrikam")
	if err != nil {
		t.Fatal(err)
	}
	return lock
}

// poolStandingTestRange adds n free standing projects (numbered from 1) and returns their ids.
func poolStandingTestRange(api *poolFakeAPI, n int) []uuid.UUID {
	ids := make([]uuid.UUID, 0, n)
	for i := 1; i <= n; i++ {
		ids = append(ids, api.addLive(poolStandingName(i)))
	}
	return ids
}

func TestPoolStandingNames_neverOverlapTheFixtureOrSweeperPatterns(t *testing.T) {
	for n := 1; n <= poolMaxIndex; n++ {
		name := poolStandingName(n)
		if !IsStandingProjectName(name) {
			t.Fatalf("%q is not a standing name", name)
		}
		if isPoolFixtureName(name) || strings.HasPrefix(name, "AccTest") || strings.HasPrefix(name, fixtureNamePrefix) {
			t.Fatalf("standing name %q overlaps the fixture or the sweeper pattern", name)
		}
	}
	for _, tag := range []string{"", "pool", "pst", "p042", "abcdefgh"} {
		t.Setenv(RunTagEnvVar, tag)
		for i := 0; i < 50; i++ {
			if name := GenerateResourceName(); IsStandingProjectName(name) {
				t.Fatalf("generated fixture name %q is a standing name", name)
			}
		}
	}
	for _, name := range []string{
		"test-acc-pool-abcdefghij", "test-acc-abcdefghij", "betterado-standing-demo", "Fabrikam", "Contoso Web", "AdventureWorks",
		"betterado-acc-pool-1", "betterado-acc-pool-1000", "betterado-acc-pool-0a", "betterado-acc-pool-01-x",
		"x-betterado-acc-pool-01", "Betterado-acc-pool-01", "betterado-acc-pool-01 ", "betterado-acc-pool-", "",
	} {
		if IsStandingProjectName(name) {
			t.Errorf("%q must not be a standing name", name)
		}
	}
}

func TestPoolIsPoolManagedName(t *testing.T) {
	for name, want := range map[string]bool{
		"betterado-acc-pool-07": true, "test-acc-abcdefghij": true, "test-acc-pst-abcdefghij": true,
		"Fabrikam": false, "Contoso Web": false, "betterado-standing-demo": false, "acctest-test-acc-abcdefghij": false,
	} {
		if got := isPoolManagedName(name); got != want {
			t.Errorf("isPoolManagedName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestPoolSizeFromEnv(t *testing.T) {
	for raw, want := range map[string]int{"": poolDefaultSize, "1": 1, "24": 24, "99": 99} {
		t.Setenv(ProjectPoolSizeEnvVar, raw)
		got, err := poolSizeFromEnv()
		if err != nil || got != want {
			t.Errorf("%s=%q: %d, %v; want %d", ProjectPoolSizeEnvVar, raw, got, err, want)
		}
	}
	for _, raw := range []string{"0", "-3", "100", "abc", "2.5", " 4", "1e1"} {
		t.Setenv(ProjectPoolSizeEnvVar, raw)
		if _, err := poolSizeFromEnv(); err == nil || !strings.Contains(err.Error(), ProjectPoolSizeEnvVar) {
			t.Errorf("%s=%q must be refused naming the variable, got %v", ProjectPoolSizeEnvVar, raw, err)
		}
	}
}

func TestPoolLease_picksAFreeStandingProject(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 3)
	leased := api.addLive("test-acc-aaaaaaaaaa")

	got, err := poolLeaseStanding(context.Background(), api, poolStandingTestLock(t), "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("lease: %v", err)
	}
	if got.ID != ids[0] || got.Name != "test-acc-new0123456" || got.Was != poolStandingName(1) {
		t.Fatalf("leased %+v, want the first standing project renamed", got)
	}
	if api.nameOf(ids[0]) != "test-acc-new0123456" || api.nameOf(ids[1]) != poolStandingName(2) || api.nameOf(leased) != "test-acc-aaaaaaaaaa" {
		t.Fatal("a lease must rename exactly the project it picked")
	}
	if len(api.restoreLog) != 0 || len(api.softDeleted) != 0 {
		t.Fatalf("restores %v, soft deletes %v: a lease of a free standing project needs neither", api.restoreLog, api.softDeleted)
	}
}

func TestPoolLease_neverRenamesToANameThatIsNotAFixtureName(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 2)
	for _, name := range []string{"", "Fabrikam", "acctest-test-acc-abcdefghij", poolStandingName(9)} {
		if _, err := poolLeaseStanding(context.Background(), api, poolStandingTestLock(t), name, nil, poolTestOptions()); err == nil {
			t.Errorf("a lease for %q must be refused", name)
		}
	}
	if api.renameCallsN != 0 {
		t.Fatalf("%d rename call(s) for refused names", api.renameCallsN)
	}
}

func TestPoolLease_skipsExcludedProjects(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 2)
	got, err := poolLeaseStanding(context.Background(), api, poolStandingTestLock(t), "test-acc-new0123456",
		map[uuid.UUID]struct{}{ids[0]: {}}, poolTestOptions())
	if err != nil || got.ID != ids[1] {
		t.Fatalf("lease = %+v, %v; want the second project", got, err)
	}
}

func TestPoolLease_asksForASeedWhenNoneIsFreeAndTheRangeIsBelowItsSize(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-zzzzzzzzzz"))
	poolStandingTestRange(api, 1)
	api.addLive("test-acc-aaaaaaaaaa") // leased: 1 standing + 1 leased < size 4
	opts := poolTestOptions()
	excluded := map[uuid.UUID]struct{}{}
	for id, info := range api.live {
		if IsStandingProjectName(info.Name) {
			excluded[id] = struct{}{}
		}
	}
	if _, err := poolLeaseStanding(context.Background(), api, poolStandingTestLock(t), "test-acc-new0123456", excluded, opts); !errors.Is(err, errPoolSeed) {
		t.Fatalf("lease = %v, want errPoolSeed", err)
	}
}

func TestPoolObtain_seedsByRestoreWhenNoneIsFree(t *testing.T) {
	fixture := poolTestProject("test-acc-zzzzzzzzzz")
	api := newPoolFakeAPI(poolTestProject("Fabrikam"), fixture)
	api.addLive("test-acc-aaaaaaaaaa") // leased, nothing standing: 1 < size 4

	picked, seeded, err := poolObtain(context.Background(), api, poolStandingTestLock(t), "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("obtain: %v", err)
	}
	if !seeded || picked.ID != fixture.ID || picked.Name != "test-acc-new0123456" {
		t.Fatalf("obtained %+v seeded=%v, want the restored fixture as the lease", picked, seeded)
	}
	if len(api.restoreLog) != 1 || api.restoreLog[0] != fixture.ID {
		t.Fatalf("restores = %v, want exactly the fixture", api.restoreLog)
	}
}

func TestPoolLease_waitsForAReleaseWhenTheRangeIsFull(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-zzzzzzzzzz"))
	opts := poolTestOptions()
	opts.Size, opts.LeaseWait = 2, 5*time.Second
	first := api.addLive("test-acc-aaaaaaaaaa")
	api.addLive("test-acc-bbbbbbbbbb")
	lock := poolStandingTestLock(t)

	go func() {
		time.Sleep(30 * time.Millisecond)
		if _, err := poolReleaseStanding(context.Background(), api, lock, first, poolTestOptions()); err != nil {
			t.Errorf("release: %v", err)
		}
	}()
	got, err := poolLeaseStanding(context.Background(), api, lock, "test-acc-new0123456", nil, opts)
	if err != nil {
		t.Fatalf("lease: %v", err)
	}
	if got.ID != first {
		t.Fatalf("leased %v, want the released project %v", got.ID, first)
	}
	if len(api.restoreLog) != 0 {
		t.Fatalf("a full range must wait, not restore: %v", api.restoreLog)
	}
}

func TestPoolLease_failsClearlyWhenTheRangeStaysFull(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-zzzzzzzzzz"))
	opts := poolTestOptions()
	opts.Size, opts.LeaseWait = 2, 30*time.Millisecond
	api.addLive("test-acc-aaaaaaaaaa")
	api.addLive("test-acc-bbbbbbbbbb")

	_, err := poolLeaseStanding(context.Background(), api, poolStandingTestLock(t), "test-acc-new0123456", nil, opts)
	if err == nil {
		t.Fatal("a full range with no release must fail")
	}
	for _, want := range []string{"every standing project is leased", "0 free, 2 leased, size 2", ProjectPoolSizeEnvVar, "TestAccProjectPoolRelease"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
	if len(api.restoreLog) != 0 || api.renameCallsN != 0 {
		t.Fatalf("a full range changes nothing: restores %v, renames %d", api.restoreLog, api.renameCallsN)
	}
}

func TestPoolLease_waitingEndsWithTheContext(t *testing.T) {
	api := newPoolFakeAPI()
	opts := poolTestOptions()
	opts.Size, opts.LeaseWait = 1, time.Hour
	api.addLive("test-acc-aaaaaaaaaa")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := poolLeaseStanding(ctx, api, poolStandingTestLock(t), "test-acc-new0123456", nil, opts); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lease = %v, want the context's deadline", err)
	}
}

func TestPoolLease_aLostClaimIsRetriedWithTheNextProject(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 2)
	// another process renames the first project to its own name right after our rename
	api.afterRename[ids[0]] = "test-acc-other00000"

	got, err := poolLeaseStanding(context.Background(), api, poolStandingTestLock(t), "test-acc-new0123456", nil, poolTestOptions())
	if err != nil {
		t.Fatalf("lease: %v", err)
	}
	if got.ID != ids[1] || api.nameOf(ids[1]) != "test-acc-new0123456" {
		t.Fatalf("leased %+v, want the second project after the first claim was lost", got)
	}
	if api.nameOf(ids[0]) != "test-acc-other00000" {
		t.Fatalf("the project the other process won is now %q, it must keep that name", api.nameOf(ids[0]))
	}
}

func TestPoolLease_skipsAProjectTheListShowsStale(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 2)
	// the list still shows the first project under its standing name, the project says otherwise
	api.lagOldName[ids[0]], api.lagLeft[ids[0]] = "test-acc-other00000", 1

	got, err := poolLeaseStanding(context.Background(), api, poolStandingTestLock(t), "test-acc-new0123456", nil, poolTestOptions())
	if err != nil || got.ID != ids[1] {
		t.Fatalf("lease = %+v, %v; want the second project", got, err)
	}
	if api.renameCallsN != 1 {
		t.Fatalf("%d rename call(s), want 1: a project that no longer carries its standing name is not renamed", api.renameCallsN)
	}
}

func TestPoolConcurrentLeasesNeverShareAProject(t *testing.T) {
	api := newPoolFakeAPI()
	api.renameDelay = 3 * time.Millisecond
	poolStandingTestRange(api, 12)
	lock := poolStandingTestLock(t)
	opts := poolTestOptions()
	opts.LeaseWait = 30 * time.Second      // it bounds the wait for the lock
	opts.Intn = func(int) int { return 0 } // every worker wants the same project first

	const workers = 12
	var wg sync.WaitGroup
	got := make(chan poolProject, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, err := poolLeaseStanding(context.Background(), api, lock, fmt.Sprintf("test-acc-conc%06d", i), nil, opts)
			if err != nil {
				t.Errorf("lease %d: %v", i, err)
				return
			}
			got <- p
		}(i)
	}
	wg.Wait()
	close(got)
	seen := map[uuid.UUID]string{}
	for p := range got {
		if other, dup := seen[p.ID]; dup {
			t.Fatalf("project %v leased as %q and as %q", p.ID, other, p.Name)
		}
		seen[p.ID] = p.Name
		if api.nameOf(p.ID) != p.Name {
			t.Errorf("project %v is %q, its lease says %q", p.ID, api.nameOf(p.ID), p.Name)
		}
	}
	if len(seen) != workers {
		t.Fatalf("%d projects leased, want %d", len(seen), workers)
	}
	if n := api.maxInFlight; n != 1 {
		t.Fatalf("%d renames ran at once: a claim must hold the lock", n)
	}
}

func TestPoolRelease_renamesBackAndNeverDeletes(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 3)
	leased := api.addLive("test-acc-aaaaaaaaaa")
	// the lease took the second standing project: its name is free
	api.mu.Lock()
	api.live[ids[1]].Name = "test-acc-bbbbbbbbbb"
	api.mu.Unlock()
	api.mu.Lock()
	api.teams[ids[1]] = []poolTeam{{ID: "team-" + ids[1].String(), Name: "test-acc-bbbbbbbbbb Team"}}
	api.live[ids[1]].DefaultTeamID = "team-" + ids[1].String()
	api.mu.Unlock()

	name, err := poolReleaseStanding(context.Background(), api, poolStandingTestLock(t), ids[1], poolTestOptions())
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if name != poolStandingName(2) || api.nameOf(ids[1]) != poolStandingName(2) {
		t.Fatalf("released as %q (now %q), want the free standing name %q", name, api.nameOf(ids[1]), poolStandingName(2))
	}
	if len(api.softDeleted) != 0 || strings.Contains(api.callLog(), "soft-delete") {
		t.Fatalf("a release deleted something: %v / %s", api.softDeleted, api.callLog())
	}
	if api.nameOf(leased) != "test-acc-aaaaaaaaaa" || api.nameOf(ids[0]) != poolStandingName(1) {
		t.Fatal("a release renames only its own project")
	}
	if len(api.renames) != 1 || api.renames[0] != poolStandingName(2)+" Team" {
		t.Fatalf("team renames = %v, want the default team named after the standing project", api.renames)
	}
}

func TestPoolRelease_isIdempotentAndLeavesAGoneProjectAlone(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 2)
	lock := poolStandingTestLock(t)

	name, err := poolReleaseStanding(context.Background(), api, lock, ids[0], poolTestOptions())
	if err != nil || name != poolStandingName(1) || api.renameCallsN != 0 {
		t.Fatalf("release of a standing project = %q, %v with %d rename(s); want a no-op", name, err, api.renameCallsN)
	}
	if name, err := poolReleaseStanding(context.Background(), api, lock, uuid.New(), poolTestOptions()); err != nil || name != "" {
		t.Fatalf("release of a project that is gone = %q, %v; want a no-op", name, err)
	}
}

func TestPoolRelease_neverTouchesAProjectWithAForeignName(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 1)
	for _, name := range []string{"Fabrikam", "Contoso Web", "AdventureWorks", "acctest-test-acc-abcdefghij", "test-acc-pst-abcdefghij-renamed"} {
		id := api.addLive(name)
		_, err := poolReleaseStanding(context.Background(), api, poolStandingTestLock(t), id, poolTestOptions())
		if !errors.Is(err, errPoolForeignName) {
			t.Errorf("release of %q = %v, want errPoolForeignName", name, err)
		}
		if api.nameOf(id) != name {
			t.Errorf("%q was renamed to %q", name, api.nameOf(id))
		}
	}
	if api.renameCallsN != 0 || len(api.softDeleted) != 0 || len(api.restoreLog) != 0 {
		t.Fatalf("a foreign name was touched: renames %d, soft deletes %v, restores %v", api.renameCallsN, api.softDeleted, api.restoreLog)
	}
}

func TestPoolRelease_retriesWhileTheServiceRefusesTheRename(t *testing.T) {
	api := newPoolFakeAPI()
	id := api.addLive("test-acc-aaaaaaaaaa")
	api.projectRenameFails = 2
	opts := poolTestOptions()
	opts.RenameWait = time.Second
	name, err := poolReleaseStanding(context.Background(), api, poolStandingTestLock(t), id, opts)
	if err != nil || name != poolStandingName(1) {
		t.Fatalf("release = %q, %v; want %q after the refusals", name, err, poolStandingName(1))
	}
}

func TestPoolRelease_failsClearlyWhenTheRenameNeverWorks(t *testing.T) {
	api := newPoolFakeAPI()
	id := api.addLive("test-acc-aaaaaaaaaa")
	api.projectRenameErr[id] = errors.New("boom")
	_, err := poolReleaseStanding(context.Background(), api, poolStandingTestLock(t), id, poolTestOptions())
	if err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "not returned to the range") {
		t.Fatalf("release = %v, want the cause and that the project was not returned", err)
	}
	if len(api.softDeleted) != 0 {
		t.Fatal("a failed release must not delete the project")
	}
}

func TestPoolReleasesAndLeasesNeverRenameAtOnce(t *testing.T) {
	api := newPoolFakeAPI()
	api.renameDelay = 3 * time.Millisecond
	poolStandingTestRange(api, 4)
	var leased []uuid.UUID
	for i := 0; i < 4; i++ {
		leased = append(leased, api.addLive(fmt.Sprintf("test-acc-rel%07d", i)))
	}
	lock := poolStandingTestLock(t)
	opts := poolTestOptions()
	opts.RenameWait = 2 * time.Second
	opts.LeaseWait = 30 * time.Second // it bounds the wait for the lock

	var wg sync.WaitGroup
	for i, id := range leased {
		wg.Add(2)
		go func(id uuid.UUID) {
			defer wg.Done()
			if _, err := poolReleaseStanding(context.Background(), api, lock, id, opts); err != nil {
				t.Errorf("release: %v", err)
			}
		}(id)
		go func(i int) {
			defer wg.Done()
			if _, err := poolLeaseStanding(context.Background(), api, lock, fmt.Sprintf("test-acc-new%07d", i), nil, opts); err != nil {
				t.Errorf("lease: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if n := api.maxInFlight; n != 1 {
		t.Fatalf("%d renames ran at once: picking and renaming must hold the lock", n)
	}
	standing := map[string]int{}
	for _, info := range api.live {
		if IsStandingProjectName(info.Name) {
			standing[info.Name]++
		}
	}
	for name, n := range standing {
		if n != 1 {
			t.Errorf("standing name %s is carried by %d projects", name, n)
		}
	}
}

func TestPoolReleaseTagged_touchesOnlyTheTaggedNames(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 1)
	tagged := []uuid.UUID{api.addLive("test-acc-pst-aaaaaaaaaa"), api.addLive("test-acc-pst-bbbbbbbbbb")}
	others := map[string]uuid.UUID{}
	for _, name := range []string{
		"test-acc-pstx-cccccccccc", "test-acc-ps-dddddddddd", "test-acc-eeeeeeeeee", "test-acc-xyz-ffffffffff",
		"Fabrikam", "Contoso Web", "acctest-test-acc-pst-gggggggggg", "test-acc-pst-hhhhhhhhhh-renamed", "test-acc-pst-short",
	} {
		others[name] = api.addLive(name)
	}
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }

	released, err := poolReleaseTagged(context.Background(), api, poolStandingTestLock(t), "pst", poolTestOptions(), logf)
	if err != nil || released != 2 {
		t.Fatalf("released %d, %v; want the two tagged projects", released, err)
	}
	for _, id := range tagged {
		if !IsStandingProjectName(api.nameOf(id)) {
			t.Errorf("tagged project is still %q", api.nameOf(id))
		}
	}
	for name, id := range others {
		if api.nameOf(id) != name {
			t.Errorf("%q was renamed to %q", name, api.nameOf(id))
		}
	}
	if len(api.softDeleted) != 0 || len(api.restoreLog) != 0 {
		t.Fatalf("release by tag deleted %v / restored %v", api.softDeleted, api.restoreLog)
	}
	if got := strings.Join(logged, "\n"); strings.Contains(got, "Fabrikam") || strings.Contains(got, "Contoso") {
		t.Fatalf("the log names a project outside the patterns: %s", got)
	}
}

func TestPoolReleaseTagged_refusesABadTagAndReportsFailures(t *testing.T) {
	api := newPoolFakeAPI()
	id := api.addLive("test-acc-pst-aaaaaaaaaa")
	for _, tag := range []string{"", "PST", "toolongtag1", "a-b", "ps t"} {
		if _, err := poolReleaseTagged(context.Background(), api, poolStandingTestLock(t), tag, poolTestOptions(), t.Logf); err == nil {
			t.Errorf("tag %q must be refused", tag)
		}
	}
	api.projectRenameErr[id] = errors.New("boom")
	released, err := poolReleaseTagged(context.Background(), api, poolStandingTestLock(t), "pst", poolTestOptions(), t.Logf)
	if released != 0 || err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("released %d, %v; want the failure reported", released, err)
	}
}

func TestPoolStatus_logsCountsOnly(t *testing.T) {
	api := newPoolFakeAPI(poolTestProject("test-acc-zzzzzzzzzz"), poolTestProject("test-acc-yyyyyyyyyy"), poolTestProject("Fabrikam"), poolTestProject("Contoso Web"))
	poolStandingTestRange(api, 3)
	api.addLive("test-acc-pst-aaaaaaaaaa")
	api.addLive("Fabrikam")
	api.addLive("AdventureWorks")
	api.otherLive = 5
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }

	if err := poolStatus(context.Background(), api, 24, logf); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(logged, "\n")
	if got != "project pool: size=24 standing_free=3 leased=1 soft_deleted_fixtures=2" {
		t.Fatalf("status = %q", got)
	}
	for _, name := range []string{"Fabrikam", "Contoso", "AdventureWorks", "test-acc", "betterado-acc"} {
		if strings.Contains(got, name) {
			t.Errorf("the status names %q", name)
		}
	}
	if api.renameCallsN != 0 || len(api.softDeleted) != 0 || len(api.restoreLog) != 0 {
		t.Fatal("status must change nothing")
	}
}
