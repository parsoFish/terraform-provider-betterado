package acceptancetests

import (
	"context"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestMain wires the Terraform SDK sweeper framework into this package. With the
// `-sweep` flag, `go test` runs the registered sweepers (reaping leaked fixtures)
// instead of the test functions; without it, tests run exactly as before.
func TestMain(m *testing.M) {
	resource.TestMain(m)
}

// fixtureProjectNameRE matches the names testutils.GenerateResourceName produces
// ("test-acc-" + 10 lowercase-alphanum, with an optional run tag of 1-8 lowercase
// alphanumerics before the random part). Acceptance fixtures also surface under an
// "AccTest" prefix, so the sweeper reaps both. keepProjects is a belt-and-suspenders
// allowlist of projects that must never be touched even if a name pattern ever
// widens to overlap one.
var fixtureProjectNameRE = regexp.MustCompile(`^test-acc-([a-z0-9]{1,8}-)?[a-z0-9]{10}$`)

// sweepKeepProjectsEnvVar names the projects, comma separated, that the sweeper (and the
// tests that pick "any other project") must never touch: the real projects of the live
// organisation. They are named in the environment, never in this public repository.
const sweepKeepProjectsEnvVar = "AZDO_TEST_SWEEP_KEEP_PROJECTS"

// keepProjects is read once, at start: the shared release-fixture project
// (SharedFixtureProjectName), which is reused across runs for BOTH the standing demo and
// live acceptance and must NEVER be reaped (reaping soft-deletes it, 28-day retention,
// and reintroduces the leak), plus what sweepKeepProjectsEnvVar names. With the variable
// unset the sweeper still only ever matches the fixture patterns.
var keepProjects = parseSweepKeepProjects(os.Getenv(sweepKeepProjectsEnvVar), SharedFixtureProjectName)

// parseSweepKeepProjects splits a comma separated list into a set: entries are trimmed
// and empty ones ignored. The extra names are always in the set.
func parseSweepKeepProjects(raw string, always ...string) map[string]bool {
	keep := map[string]bool{}
	for _, name := range always {
		keep[name] = true
	}
	for _, name := range strings.Split(raw, ",") {
		if name = strings.TrimSpace(name); name != "" {
			keep[name] = true
		}
	}
	return keep
}

// isFixtureProject reports whether a project name is an acceptance-test leftover
// safe to delete: a fixture-pattern or AccTest-prefixed name that is not a kept project.
func isFixtureProject(name string) bool {
	return isSweepableProject(name, keepProjects)
}

func isSweepableProject(name string, keep map[string]bool) bool {
	// The standing range of the project pool stays live for good: its names match no
	// fixture pattern, and are kept here as well in case a pattern ever widens.
	if keep[name] || testutils.IsStandingProjectName(name) {
		return false
	}
	return fixtureProjectNameRE.MatchString(name) || strings.HasPrefix(name, "AccTest")
}

func init() {
	resource.AddTestSweepers("betterado_project", &resource.Sweeper{
		Name: "betterado_project",
		F:    sweepFixtureProjects,
	})
}

// sweepFixtureProjects reaps ADO projects left behind by acceptance runs that were
// killed, timed out, or panicked before their per-test t.Cleanup / CheckDestroy
// could fire. The normal path is still handled per-test; this is the backstop for
// the abnormal one (and the reason orphans accumulated during the capstone).
//
// With the project pool on (AZDO_TEST_PROJECT_POOL=1) a live fixture-named project is a
// standing project under lease, left by a run that died: the sweep returns it to the
// standing range by rename instead of deleting it. It does not tell a dead run's lease
// from one in flight, so run it when no test run is. With the pool off it deletes.
//
// Run:
//
//	TF_ACC=1 go test -tags all -timeout 30m -sweep=ado \
//	  -sweep-run=betterado_project ./azuredevops/internal/acceptancetests/...
func sweepFixtureProjects(string) error {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	if orgURL == "" || pat == "" {
		return fmt.Errorf("sweep requires AZDO_ORG_SERVICE_URL and AZDO_PERSONAL_ACCESS_TOKEN")
	}

	clients, err := client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(pat), orgURL)
	if err != nil {
		return fmt.Errorf("sweep: build client: %w", err)
	}

	leaked, err := listFixtureProjects(clients)
	if err != nil {
		return err
	}
	log.Printf("[INFO] betterado_project sweep: %d leaked fixture project(s) to delete or return", len(leaked))
	return sweepProjects(leaked, sweepOps{
		poolOn: testutils.ProjectPoolEnabled(),
		remove: func(id string) error { return deleteFixtureProject(clients, id) },
		release: func(id uuid.UUID) (string, error) {
			return testutils.ReleaseProjectToPool(context.Background(), clients, id)
		},
	})
}

// sweepOps are the actions the sweep takes, so a test can stand in for the service.
type sweepOps struct {
	poolOn  bool
	remove  func(id string) error
	release func(id uuid.UUID) (string, error)
}

// sweepProjects deletes the leaked projects, or with the pool on returns every one that
// carries a generated fixture name to the standing range. A name that is not a sweepable
// fixture is never touched.
func sweepProjects(leaked []core.TeamProjectReference, ops sweepOps) error {
	var removed, returned, failed int
	for _, p := range leaked {
		if p.Id == nil || p.Name == nil || !isFixtureProject(*p.Name) {
			continue
		}
		id := p.Id.String()
		if ops.poolOn && fixtureProjectNameRE.MatchString(*p.Name) {
			standing, err := ops.release(*p.Id)
			if err != nil {
				log.Printf("[ERROR] sweep: return %s (%s) to the project pool: %v", *p.Name, id, err)
				failed++
				continue
			}
			log.Printf("[INFO] sweep: returned leased project %s (%s) to the standing range as %s", *p.Name, id, standing)
			returned++
			continue
		}
		if err := ops.remove(id); err != nil {
			log.Printf("[ERROR] sweep: delete %s (%s): %v", *p.Name, id, err)
			failed++
			continue
		}
		log.Printf("[INFO] sweep: deleted leaked project %s (%s)", *p.Name, id)
		removed++
	}
	log.Printf("[INFO] betterado_project sweep complete: %d deleted, %d returned to the project pool, %d failed", removed, returned, failed)
	if failed > 0 {
		return fmt.Errorf("sweep: %d project(s) failed to delete or return", failed)
	}
	return nil
}

// listFixtureProjects returns every WellFormed project whose name matches the
// acceptance-fixture pattern, paging through all results.
func listFixtureProjects(clients *client.AggregatedClient) ([]core.TeamProjectReference, error) {
	var out []core.TeamProjectReference
	token := ""
	for {
		args := core.GetProjectsArgs{StateFilter: converter.ToPtr(core.ProjectStateValues.WellFormed)}
		if token != "" {
			n, err := strconv.Atoi(token)
			if err != nil {
				return nil, fmt.Errorf("sweep: bad continuation token %q: %w", token, err)
			}
			args.ContinuationToken = &n
		}
		resp, err := clients.CoreClient.GetProjects(context.Background(), args)
		if err != nil {
			return nil, fmt.Errorf("sweep: list projects: %w", err)
		}
		for i := range resp.Value {
			if p := resp.Value[i]; p.Name != nil && p.Id != nil && isFixtureProject(*p.Name) {
				out = append(out, p)
			}
		}
		if resp.ContinuationToken == "" {
			return out, nil
		}
		token = resp.ContinuationToken
	}
}
