package acceptancetests

import (
	"errors"
	"reflect"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
)

func TestParseSweepKeepProjects(t *testing.T) {
	cases := []struct {
		raw    string
		always []string
		want   []string
	}{
		{"", nil, nil},
		{"", []string{"shared-fixture"}, []string{"shared-fixture"}},
		{"Fabrikam", nil, []string{"Fabrikam"}},
		{"Fabrikam,Contoso Web, AdventureWorks ", nil, []string{"AdventureWorks", "Contoso Web", "Fabrikam"}},
		{" , ,,Fabrikam,, ", []string{"shared-fixture"}, []string{"Fabrikam", "shared-fixture"}},
		{"Fabrikam,Fabrikam", nil, []string{"Fabrikam"}},
	}
	for _, c := range cases {
		got := make([]string, 0)
		for name := range parseSweepKeepProjects(c.raw, c.always...) {
			got = append(got, name)
		}
		sort.Strings(got)
		want := c.want
		if want == nil {
			want = []string{}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("parse(%q, %v) = %v, want %v", c.raw, c.always, got, want)
		}
	}
}

func TestKeepProjects_alwaysHoldTheSharedFixture(t *testing.T) {
	if !keepProjects[SharedFixtureProjectName] {
		t.Fatalf("%s must always be kept", SharedFixtureProjectName)
	}
}

func TestIsSweepableProject_aKeptNameIsNeverSwept(t *testing.T) {
	keep := parseSweepKeepProjects("test-acc-keepkeep00, AccTestKept ,Fabrikam")
	for _, name := range []string{"test-acc-keepkeep00", "AccTestKept", "Fabrikam"} {
		if isSweepableProject(name, keep) {
			t.Errorf("%q is kept and must never be swept", name)
		}
	}
	// the same names are swept (when they match a pattern) without the keep list, and the
	// patterns alone decide with an empty list
	for name, want := range map[string]bool{"test-acc-keepkeep00": true, "AccTestKept": true, "Fabrikam": false, "Contoso Web": false} {
		if got := isSweepableProject(name, parseSweepKeepProjects("")); got != want {
			t.Errorf("without a keep list, %q swept = %v, want %v", name, got, want)
		}
	}
}

func sweepTestProject(name string) core.TeamProjectReference {
	id := uuid.New()
	return core.TeamProjectReference{Id: &id, Name: &name}
}

type sweepRecorder struct {
	removed  []string
	released []uuid.UUID
}

func (r *sweepRecorder) ops(poolOn bool, releaseErr error) sweepOps {
	return sweepOps{
		poolOn: poolOn,
		remove: func(id string) error { r.removed = append(r.removed, id); return nil },
		release: func(id uuid.UUID) (string, error) {
			r.released = append(r.released, id)
			return "betterado-acc-pool-01", releaseErr
		},
	}
}

func TestSweepProjects_withThePoolOnALeasedProjectIsReturnedNeverDeleted(t *testing.T) {
	leased := []core.TeamProjectReference{sweepTestProject("test-acc-pst-aaaaaaaaaa"), sweepTestProject("test-acc-bbbbbbbbbb")}
	legacy := sweepTestProject("AccTestLeftover")
	foreign := []core.TeamProjectReference{sweepTestProject("Fabrikam"), sweepTestProject("betterado-acc-pool-01"), sweepTestProject(SharedFixtureProjectName)}
	var rec sweepRecorder

	all := append(append(append([]core.TeamProjectReference{}, leased...), legacy), foreign...)
	if err := sweepProjects(all, rec.ops(true, nil)); err != nil {
		t.Fatal(err)
	}
	for _, p := range leased {
		for _, id := range rec.removed {
			if id == p.Id.String() {
				t.Fatalf("leased project %s reached the delete", *p.Name)
			}
		}
	}
	if len(rec.released) != 2 || rec.released[0] != *leased[0].Id || rec.released[1] != *leased[1].Id {
		t.Fatalf("released %v, want exactly the two leased projects", rec.released)
	}
	if len(rec.removed) != 1 || rec.removed[0] != legacy.Id.String() {
		t.Fatalf("deleted %v, want only the AccTest leftover, which is not a pool project", rec.removed)
	}
}

func TestSweepProjects_withThePoolOffItDeletesAsOnTheBase(t *testing.T) {
	leased := sweepTestProject("test-acc-pst-aaaaaaaaaa")
	legacy := sweepTestProject("AccTestLeftover")
	standing := sweepTestProject("betterado-acc-pool-02")
	var rec sweepRecorder
	if err := sweepProjects([]core.TeamProjectReference{leased, legacy, standing, sweepTestProject("Contoso Web")}, rec.ops(false, nil)); err != nil {
		t.Fatal(err)
	}
	if len(rec.released) != 0 {
		t.Fatalf("with the pool off nothing is returned to it: %v", rec.released)
	}
	if len(rec.removed) != 2 || rec.removed[0] != leased.Id.String() || rec.removed[1] != legacy.Id.String() {
		t.Fatalf("deleted %v, want the fixture-named and the AccTest project, in order", rec.removed)
	}
}

func TestSweepProjects_aFailedReturnIsReportedAndNothingIsDeletedInItsPlace(t *testing.T) {
	var rec sweepRecorder
	err := sweepProjects([]core.TeamProjectReference{sweepTestProject("test-acc-pst-aaaaaaaaaa")}, rec.ops(true, errors.New("boom")))
	if err == nil {
		t.Fatal("a failed return must fail the sweep")
	}
	if len(rec.removed) != 0 {
		t.Fatalf("a project that could not be returned was deleted instead: %v", rec.removed)
	}
}

func TestSweepProjects_skipsEntriesWithoutAnIDOrName(t *testing.T) {
	var rec sweepRecorder
	name := "test-acc-pst-aaaaaaaaaa"
	if err := sweepProjects([]core.TeamProjectReference{{Name: &name}, {}}, rec.ops(true, nil)); err != nil {
		t.Fatal(err)
	}
	if len(rec.removed)+len(rec.released) != 0 {
		t.Fatal("an entry without an id or name must be skipped")
	}
}
