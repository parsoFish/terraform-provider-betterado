package testutils

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// poolHoldLock takes the lock the way another process would, and returns its release.
func poolHoldLock(t *testing.T, lock *poolFileLock) func() {
	t.Helper()
	other := &poolFileLock{path: lock.path}
	unlock, err := other.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return unlock
}

func TestPoolLease_waitsForABusyLockUntilItsOwnDeadline(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 1)
	lock := poolStandingTestLock(t)
	unlock := poolHoldLock(t, lock)
	opts := poolTestOptions()
	opts.LeaseWait = 10 * time.Second

	go func() {
		time.Sleep(60 * time.Millisecond)
		unlock()
	}()
	got, err := poolLeaseStanding(context.Background(), api, lock, "test-acc-new0123456", nil, opts)
	if err != nil || got.ID != ids[0] {
		t.Fatalf("lease = %+v, %v; want it to wait for the lock and then lease", got, err)
	}
}

func TestPoolLease_failsClearlyWhenTheLockStaysBusyPastTheLeaseDeadline(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 1)
	lock := poolStandingTestLock(t)
	unlock := poolHoldLock(t, lock)
	defer unlock()
	opts := poolTestOptions()
	opts.LeaseWait = 40 * time.Millisecond

	_, err := poolLeaseStanding(context.Background(), api, lock, "test-acc-new0123456", nil, opts)
	if !errors.Is(err, errPoolLockTimeout) {
		t.Fatalf("lease = %v, want the lock timeout", err)
	}
	if api.renameCallsN != 0 {
		t.Fatal("nothing may be renamed without the lock")
	}
}

func TestPoolRelease_waitsForABusyLockUntilTheLeaseDeadline(t *testing.T) {
	api := newPoolFakeAPI()
	id := api.addLive("test-acc-aaaaaaaaaa")
	lock := poolStandingTestLock(t)
	unlock := poolHoldLock(t, lock)
	opts := poolTestOptions()
	opts.LeaseWait = 10 * time.Second

	go func() {
		time.Sleep(60 * time.Millisecond)
		unlock()
	}()
	name, err := poolReleaseStanding(context.Background(), api, lock, id, opts)
	if err != nil || name != poolStandingName(1) {
		t.Fatalf("release = %q, %v; want it to wait for the lock and then release", name, err)
	}

	busy := poolHoldLock(t, lock)
	defer busy()
	other := api.addLive("test-acc-bbbbbbbbbb")
	opts.LeaseWait = 40 * time.Millisecond
	if _, err := poolReleaseStanding(context.Background(), api, lock, other, opts); !errors.Is(err, errPoolLockTimeout) {
		t.Fatalf("release = %v, want the lock timeout", err)
	}
	if api.nameOf(other) != "test-acc-bbbbbbbbbb" {
		t.Fatal("nothing may be renamed without the lock")
	}
}

func TestPoolLease_listsOutsideTheLock(t *testing.T) {
	api := newPoolFakeAPI()
	poolStandingTestRange(api, 1)
	lock := poolStandingTestLock(t)
	unlock := poolHoldLock(t, lock)
	defer unlock()
	opts := poolTestOptions()
	opts.LeaseWait = 40 * time.Millisecond

	// the lock is busy: the lease still got as far as the list, and failed only at the claim
	_, err := poolLeaseStanding(context.Background(), api, lock, "test-acc-new0123456", nil, opts)
	if !errors.Is(err, errPoolLockTimeout) {
		t.Fatalf("lease = %v", err)
	}
}

func TestPoolUndoClaim(t *testing.T) {
	standing := poolProject{Name: poolStandingName(4)}
	opts := poolTestOptions()

	t.Run("a project seen under the planned name is renamed back", func(t *testing.T) {
		api := newPoolFakeAPI()
		standing.ID = api.addLive("test-acc-new0123456")
		poolUndoClaim(api, standing, "test-acc-new0123456", opts)
		if api.nameOf(standing.ID) != poolStandingName(4) {
			t.Fatalf("project is %q, want it back under its standing name", api.nameOf(standing.ID))
		}
	})
	t.Run("a project under any other name is left alone", func(t *testing.T) {
		api := newPoolFakeAPI()
		standing.ID = api.addLive("test-acc-other00000")
		poolUndoClaim(api, standing, "test-acc-new0123456", opts)
		if api.renameCallsN != 0 {
			t.Fatal("a project another process owns must not be renamed")
		}
	})
	t.Run("a failed rename back is only logged", func(t *testing.T) {
		api := newPoolFakeAPI()
		standing.ID = api.addLive("test-acc-new0123456")
		api.projectRenameErr[standing.ID] = errors.New("boom")
		poolUndoClaim(api, standing, "test-acc-new0123456", opts)
		if api.nameOf(standing.ID) != "test-acc-new0123456" || api.renameCallsN != 1 {
			t.Fatalf("exactly one attempt expected, got %d", api.renameCallsN)
		}
	})
}

func TestPoolClaim_aReadBackThatTimesOutIsUndoneOnce(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 1)
	// the wait reads once (stale: still the standing name) and gives up; the undo then reads the new name
	api.renameLag = 1
	opts := poolTestOptions()
	opts.ClaimWait = 0

	pick := poolProject{ID: ids[0], Name: poolStandingName(1)}
	_, err := poolClaimOne(context.Background(), api, poolStandingTestLock(t), pick, "test-acc-new0123456", time.Now().Add(time.Minute), opts)
	if err == nil || !strings.Contains(err.Error(), "reading the claim back") {
		t.Fatalf("claim = %v, want the read-back failure", err)
	}
	if api.nameOf(ids[0]) != poolStandingName(1) {
		t.Fatalf("the abandoned claim left the project as %q, want it back as %q", api.nameOf(ids[0]), poolStandingName(1))
	}
	if api.renameCallsN != 2 {
		t.Fatalf("%d rename calls, want the claim and one attempt to put it back", api.renameCallsN)
	}
}

func TestPoolClaim_aLostClaimIsNotUndone(t *testing.T) {
	api := newPoolFakeAPI()
	ids := poolStandingTestRange(api, 1)
	api.afterRename[ids[0]] = "test-acc-other00000"
	pick := poolProject{ID: ids[0], Name: poolStandingName(1)}
	if _, err := poolClaimOne(context.Background(), api, poolStandingTestLock(t), pick, "test-acc-new0123456", time.Now().Add(time.Minute), poolTestOptions()); err == nil {
		t.Fatal("the claim was lost")
	}
	if api.nameOf(ids[0]) != "test-acc-other00000" || api.renameCallsN != 1 {
		t.Fatalf("project is %q after %d rename(s): another process's project must not be touched", api.nameOf(ids[0]), api.renameCallsN)
	}
}
