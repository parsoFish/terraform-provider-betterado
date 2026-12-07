package taskagent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The service is eventually consistent after a write: the elastic pool GET, the
// agent pool GET and the pool list that reports autoSize are separately indexed
// and can each serve the old value for a few seconds. State is therefore set
// only from a read that reflects what was written.
const (
	elasticPoolSettleInterval = 2 * time.Second
	elasticPoolSettleTimeout  = 2 * time.Minute
)

// elasticPoolExpectation is what a write put in place. A null or unknown value
// is not expected back.
type elasticPoolExpectation struct {
	name                 types.String
	azureResourceID      types.String
	serviceEndpointID    types.String
	serviceEndpointScope types.String
	desiredIdle          types.Int64
	maxCapacity          types.Int64
	recycleAfterEachUse  types.Bool
	agentInteractiveUI   types.Bool
	timeToLiveMinutes    types.Int64
	autoProvision        types.Bool
	autoUpdate           types.Bool
	osType               types.String
	maxSavedNodeCount    types.Int64
	orchestrationType    types.String
	autoSize             types.Bool
}

// newElasticPoolExpectation expects every planned value back; the attributes the
// service chooses when unset are expected only when the configuration sets them.
func newElasticPoolExpectation(plan, cfg elasticPoolModel) elasticPoolExpectation {
	return elasticPoolExpectation{
		name:                 plan.Name,
		azureResourceID:      plan.AzureResourceID,
		serviceEndpointID:    plan.ServiceEndpointID,
		serviceEndpointScope: plan.ServiceEndpointScope,
		desiredIdle:          plan.DesiredIdle,
		maxCapacity:          plan.MaxCapacity,
		recycleAfterEachUse:  plan.RecycleAfterEachUse,
		agentInteractiveUI:   plan.AgentInteractiveUI,
		timeToLiveMinutes:    plan.TimeToLiveMinutes,
		autoProvision:        plan.AutoProvision,
		autoUpdate:           plan.AutoUpdate,
		osType:               cfg.OsType,
		maxSavedNodeCount:    cfg.MaxSavedNodeCount,
		orchestrationType:    cfg.OrchestrationType,
		autoSize:             cfg.AutoSize,
	}
}

// mismatches names every written attribute the read does not reflect yet.
func (e elasticPoolExpectation) mismatches(got elasticPoolModel) []string {
	checks := []struct {
		name      string
		want, got attr.Value
	}{
		{"name", e.name, got.Name},
		{"azure_resource_id", e.azureResourceID, got.AzureResourceID},
		{"service_endpoint_id", lowerString(e.serviceEndpointID), lowerString(got.ServiceEndpointID)},
		{"service_endpoint_scope", lowerString(e.serviceEndpointScope), lowerString(got.ServiceEndpointScope)},
		{"desired_idle", e.desiredIdle, got.DesiredIdle},
		{"max_capacity", e.maxCapacity, got.MaxCapacity},
		{"recycle_after_each_use", e.recycleAfterEachUse, got.RecycleAfterEachUse},
		{"agent_interactive_ui", e.agentInteractiveUI, got.AgentInteractiveUI},
		{"time_to_live_minutes", e.timeToLiveMinutes, got.TimeToLiveMinutes},
		{"auto_provision", e.autoProvision, got.AutoProvision},
		{"auto_update", e.autoUpdate, got.AutoUpdate},
		{"os_type", e.osType, got.OsType},
		{"max_saved_node_count", e.maxSavedNodeCount, got.MaxSavedNodeCount},
		{"orchestration_type", e.orchestrationType, got.OrchestrationType},
		{"auto_size", e.autoSize, got.AutoSize},
	}
	var out []string
	for _, c := range checks {
		if c.want.IsNull() || c.want.IsUnknown() || c.want.Equal(c.got) {
			continue
		}
		out = append(out, fmt.Sprintf("%s is %s, want %s", c.name, c.got, c.want))
	}
	return out
}

// lowerString folds the case of a UUID string: the service reports it in lower case.
func lowerString(v types.String) attr.Value {
	if v.IsNull() || v.IsUnknown() {
		return v
	}
	return types.StringValue(strings.ToLower(v.ValueString()))
}

// settle reads the pool until the read reflects the expectation, then stores
// that read in model. The wait is bounded, stops with ctx and ends in an error
// naming what never reflected the write. A read error other than a not-yet
// visible pool is returned at once.
func (r *ElasticPoolResource) settle(ctx context.Context, model *elasticPoolModel, want elasticPoolExpectation) error {
	interval, timeout := r.settleInterval, r.settleTimeout
	if interval <= 0 {
		interval = elasticPoolSettleInterval
	}
	if timeout <= 0 {
		timeout = elasticPoolSettleTimeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	var last []string
	for {
		observed := *model
		// Read auto_size from the service only: the prior value would hide a stale list.
		observed.AutoSize = types.BoolUnknown()
		if diags := r.readIntoModel(&observed); diags.HasError() {
			return fmt.Errorf("reading elastic pool after the write: %s", diags.Errors()[0].Detail())
		}
		if observed.ID.IsNull() {
			last = []string{"the pool is not visible yet"}
		} else if last = want.mismatches(observed); len(last) == 0 {
			observed.ID = model.ID
			*model = observed
			return nil
		}

		wait := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			wait.Stop()
			return fmt.Errorf("waiting for the elastic pool to reflect the write: %w (last read: %s)", ctx.Err(), strings.Join(last, "; "))
		case <-deadline.C:
			wait.Stop()
			return fmt.Errorf("timed out after %s waiting for the elastic pool to reflect the write: %s", timeout, strings.Join(last, "; "))
		case <-wait.C:
		}
	}
}
