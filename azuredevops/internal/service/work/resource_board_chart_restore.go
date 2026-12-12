package work

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// boardChartPriorKey names the private state entry that records the settings a
// chart had when the resource first managed it.
const boardChartPriorKey = "board_chart_prior"

// adopt records the settings the chart holds before the first write, so that
// destroying the resource can put them back.
func (r *BoardChartResource) adopt(ctx context.Context, resp *resource.CreateResponse, plan boardChartModel) {
	chart, err := r.getChart(ctx, plan)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Setting the board chart", fmt.Sprintf("chart %q of board %q of team %q does not exist", plan.Name.ValueString(), plan.Board.ValueString(), plan.TeamID.ValueString()))
			return
		}
		resp.Diagnostics.AddError("Setting the board chart", fmt.Sprintf("reading the chart before changing it: %s", err))
		return
	}
	prior, err := boardChartSettingsFromAPI(chart)
	if err != nil {
		resp.Diagnostics.AddError("Setting the board chart", fmt.Sprintf("reading the settings the chart has now: %s", err))
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, boardChartPriorKey, prior)...)
}

// restorePlan says how to put the recorded settings of one chart back.
func (r *BoardChartResource) restorePlan(id boardChartModel) adoption.Plan[boardChartSettings] {
	return adoption.Plan[boardChartSettings]{
		What: fmt.Sprintf("board chart %q of board %q of team %q", id.Name.ValueString(), id.Board.ValueString(), id.TeamID.ValueString()),
		Key:  boardChartPriorKey,
		Put: func(ctx context.Context, recorded boardChartSettings) error {
			_, err := r.patchChart(ctx, id, recorded)
			return err
		},
		Get: func(ctx context.Context) (boardChartSettings, error) {
			chart, err := r.getChart(ctx, id)
			if err != nil {
				return boardChartSettings{}, err
			}
			return boardChartSettingsFromAPI(chart)
		},
		Matches:  func(want, got boardChartSettings) bool { return want.equal(got) },
		Gone:     utils.ResponseWasNotFound,
		Timeout:  r.settle.timeout,
		Interval: r.settle.interval,
	}
}

// restore puts the recorded settings back (see adoption.Restore).
func (r *BoardChartResource) restore(ctx context.Context, private adoption.Store, id boardChartModel) diag.Diagnostics {
	return adoption.Restore(ctx, private, r.restorePlan(id))
}
