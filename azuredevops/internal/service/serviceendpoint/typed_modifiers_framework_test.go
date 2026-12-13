//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

// The local plan modifiers are plain values so that two schemas built from one specification compare equal. They must
// still do exactly what the framework's own do: every request below runs through both and the responses are compared.
func TestEndpointPlanModifiers_BehaveLikeTheFrameworksOwn(t *testing.T) {
	existing := tftypes.NewValue(tftypes.String, "x")
	null := tftypes.NewValue(tftypes.String, nil)
	strs := map[string]types.String{
		"null": types.StringNull(), "unknown": types.StringUnknown(), "a": types.StringValue("a"), "b": types.StringValue("b"),
	}
	raws := map[string]tftypes.Value{"none": null, "some": existing}

	var requests []planmodifier.StringRequest
	var names []string
	for stateRaw, sr := range raws {
		for planRaw, pr := range raws {
			for st, sv := range strs {
				for pl, pv := range strs {
					for cf, cv := range strs {
						requests = append(requests, planmodifier.StringRequest{
							State: tfsdk.State{Raw: sr}, Plan: tfsdk.Plan{Raw: pr},
							StateValue: sv, PlanValue: pv, ConfigValue: cv,
						})
						names = append(names, "state:"+stateRaw+"/"+st+" plan:"+planRaw+"/"+pl+" config:"+cf)
					}
				}
			}
		}
	}

	pairs := map[string][2]planmodifier.String{
		"RequiresReplace":    {stringplanmodifier.RequiresReplace(), endpointRequiresReplace{}},
		"UseStateForUnknown": {stringplanmodifier.UseStateForUnknown(), endpointUseStateForUnknown{}},
	}
	for name, pair := range pairs {
		t.Run(name, func(t *testing.T) {
			for i, req := range requests {
				stock := &planmodifier.StringResponse{PlanValue: req.PlanValue}
				local := &planmodifier.StringResponse{PlanValue: req.PlanValue}
				pair[0].PlanModifyString(context.Background(), req, stock)
				pair[1].PlanModifyString(context.Background(), req, local)
				assert.Equal(t, stock.RequiresReplace, local.RequiresReplace, "%s: %s", name, names[i])
				assert.Equal(t, stock.PlanValue, local.PlanValue, "%s: %s", name, names[i])
				assert.Equal(t, stock.Diagnostics, local.Diagnostics, "%s: %s", name, names[i])
			}
		})
	}
}
