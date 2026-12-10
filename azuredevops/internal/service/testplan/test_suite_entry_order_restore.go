package testplan

import (
	"context"
	"fmt"
	"net/http"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// testSuiteEntryOrderPriorKey is the private-state key holding the order the suite had
// before the resource first reordered it.
const testSuiteEntryOrderPriorKey = "prior_entry_order"

// adoptionHooks records the suite's current order before the reorder is sent and saves state as
// soon as the service has accepted it, so a failed read-back keeps the record. An error that
// Record returns is added to diags and also stops the apply.
func (r *TestSuiteEntryOrderResource) adoptionHooks(ctx context.Context, store adoption.Store, state *tfsdk.State, model testSuiteEntryOrderModel, diags *diag.Diagnostics) testSuiteEntryOrderHooks {
	return testSuiteEntryOrderHooks{
		before: func(current []testSuiteEntryOrderEntry) error {
			d := adoption.Record(ctx, store, testSuiteEntryOrderPriorKey, current)
			if d.HasError() {
				return fmt.Errorf("%s: %s", d.Errors()[0].Summary(), d.Errors()[0].Detail())
			}
			return nil
		},
		accepted: func() {
			diags.Append(adoption.Keep(ctx, state, &model)...)
		},
	}
}

// testSuiteEntryOrderRestoreOrder is the order to put the suite in: the recorded entries that
// still exist, in their recorded order, followed by entries added since, as they are.
func testSuiteEntryOrderRestoreOrder(recorded, current []testSuiteEntryOrderEntry) []testSuiteEntryOrderEntry {
	present := make(map[testSuiteEntryOrderEntry]bool, len(current))
	for _, e := range current {
		present[e] = true
	}
	known := make(map[testSuiteEntryOrderEntry]bool, len(recorded))
	out := make([]testSuiteEntryOrderEntry, 0, len(current))
	for _, e := range recorded {
		known[e] = true
		if present[e] {
			out = append(out, e)
		}
	}
	for _, e := range current {
		if !known[e] {
			out = append(out, e)
		}
	}
	return out
}

// testSuiteEntryOrderShared is the entries of in that are also in other, in the order of in.
func testSuiteEntryOrderShared(in, other []testSuiteEntryOrderEntry) []testSuiteEntryOrderEntry {
	has := make(map[testSuiteEntryOrderEntry]bool, len(other))
	for _, e := range other {
		has[e] = true
	}
	out := make([]testSuiteEntryOrderEntry, 0, len(in))
	for _, e := range in {
		if has[e] {
			out = append(out, e)
		}
	}
	return out
}

// restoreOrder puts the recorded order back and reads it back.
func (r *TestSuiteEntryOrderResource) restoreOrder(ctx context.Context, store adoption.Store, model *testSuiteEntryOrderModel) diag.Diagnostics {
	projectID := model.ProjectID.ValueString()
	suiteID, err := testSuiteEntryOrderParseID(model.SuiteID.ValueString(), "suite_id")
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Invalid suite_id", err.Error())
		return diags
	}
	read := func(ctx context.Context) ([]testSuiteEntryOrderEntry, error) {
		entries, err := r.client.TestPlanClient.GetSuiteEntries(ctx, testplan.GetSuiteEntriesArgs{Project: &projectID, SuiteId: &suiteID})
		if err != nil {
			return nil, err
		}
		return testSuiteEntryOrderFromAPI(entries), nil
	}
	return adoption.Restore(ctx, store, adoption.Plan[[]testSuiteEntryOrderEntry]{
		What: fmt.Sprintf("entry order of test suite %d", suiteID),
		Key:  testSuiteEntryOrderPriorKey,
		Put: func(ctx context.Context, recorded []testSuiteEntryOrderEntry) error {
			current, err := read(ctx)
			if err != nil {
				return err
			}
			order := testSuiteEntryOrderRestoreOrder(recorded, current)
			if len(order) == 0 || testSuiteEntryOrderSameOrder(order, current) {
				return nil
			}
			_, err = testSuiteEntryOrderApply(ctx, r.client.TestPlanClient, projectID, suiteID, order)
			return err
		},
		Get: read,
		Matches: func(recorded, got []testSuiteEntryOrderEntry) bool {
			return testSuiteEntryOrderSameOrder(testSuiteEntryOrderShared(recorded, got), testSuiteEntryOrderShared(got, recorded))
		},
		Gone: func(err error) bool { return utils.ResponseWasStatusCode(err, http.StatusNotFound) },
	})
}
