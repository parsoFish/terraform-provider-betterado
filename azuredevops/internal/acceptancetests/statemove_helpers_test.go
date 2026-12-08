package acceptancetests

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The acceptance tests of the `moved` blocks that carry a removed type to its replacement create
// the object with the released provider 2.0.2 under the old type, then plan and apply with the
// built provider under the new type and a `moved` block.

const (
	// statemoveReleasedVersion is the release the old type is created with.
	statemoveReleasedVersion = "2.0.2"
	// statemoveRegistrySource is the registry address of the provider, which is also the address
	// the move request carries as the source provider.
	statemoveRegistrySource = "parsoFish/betterado"
	// statemoveRegistryNamespace is the namespace the harness gives the built provider, so that the
	// state of step one (2.0.2 from the registry) and the built provider are the same provider.
	statemoveRegistryNamespace = "parsoFish"
)

// statemoveReleasedProvider is the 2.0.2 release from the registry, for the step that creates the old type.
func statemoveReleasedProvider() map[string]resource.ExternalProvider {
	return map[string]resource.ExternalProvider{
		"betterado": {Source: statemoveRegistrySource, VersionConstraint: statemoveReleasedVersion},
	}
}

// statemoveUseRegistryAddress makes the harness serve the built provider under the registry
// address of the released one, as a person who upgrades has it. It cannot run in a parallel test.
func statemoveUseRegistryAddress(t *testing.T) {
	t.Helper()
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", statemoveRegistryNamespace)
}

// statemoveBlock is the `moved` block a person writes to carry a resource over to its new type.
func statemoveBlock(fromType, toType, name string) string {
	return fmt.Sprintf(`
moved {
  from = %[1]s.%[3]s
  to   = %[2]s.%[3]s
}
`, fromType, toType, name)
}

// statemoveExpectMove is a plan check: the plan holds the resource at `to` as moved from `from`,
// and nothing is created, replaced, updated or destroyed for either address.
type statemoveExpectMove struct{ from, to string }

func (c statemoveExpectMove) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	moved := false
	for _, change := range req.Plan.ResourceChanges {
		if change.Address != c.to && change.Address != c.from {
			continue
		}
		if change.Change == nil {
			resp.Error = fmt.Errorf("%s has no change in the plan", change.Address)
			return
		}
		if !change.Change.Actions.NoOp() {
			resp.Error = fmt.Errorf("%s is planned as %v, want no change", change.Address, change.Change.Actions)
			return
		}
		if change.Address == c.from {
			resp.Error = fmt.Errorf("%s is still planned: the move did not happen", c.from)
			return
		}
		if change.PreviousAddress == c.from {
			moved = true
		}
	}
	if !moved {
		resp.Error = fmt.Errorf("the plan has no resource %s moved from %s", c.to, c.from)
	}
}

// statemoveMovedPlanChecks are the checks of the plan of the step that applies the `moved` block:
// a move, with no replacement and no change.
func statemoveMovedPlanChecks(fromType, toType, name string) resource.ConfigPlanChecks {
	from, to := fromType+"."+name, toType+"."+name
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		statemoveExpectMove{from: from, to: to},
		plancheck.ExpectResourceAction(to, plancheck.ResourceActionNoop),
	}}
}

// statemoveHasNoResourceOfType is a state check: no resource of the type is left in the state.
func statemoveHasNoResourceOfType(resourceType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for key, res := range s.RootModule().Resources {
			if res.Type == resourceType {
				return fmt.Errorf("the state still holds %s", key)
			}
		}
		return nil
	}
}
