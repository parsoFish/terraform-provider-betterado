package upgradetest

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// Session drives one resource through the steps a person runs: import, plan, apply, plan again. Unlike a Case it
// keeps the state between the steps, and the test may change the fake service between them (an edit in the portal).
type Session struct {
	h       *harness
	state   tftypes.Value
	config  tftypes.Value
	planned applyInput
	last    Result
}

// NewSession starts with no state.
func NewSession(t *testing.T, newResource func() resource.Resource, agg *client.AggregatedClient) *Session {
	t.Helper()
	h := newHarness(t, Case{NewResource: newResource, Client: agg})
	return &Session{h: h, state: tftypes.NewValue(h.objType, nil)}
}

// Import runs `terraform import`: the import and the read that follows it.
func (s *Session) Import(id string) Result {
	t, ctx := s.h.t, s.h.t.Context()
	t.Helper()
	var res Result
	imported, err := s.h.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: s.h.typeName, ID: id})
	require.NoError(t, err)
	res.collect(imported.Diagnostics)
	if len(res.Errors) > 0 {
		return res
	}
	require.Len(t, imported.ImportedResources, 1)
	read, err := s.h.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: s.h.typeName, CurrentState: imported.ImportedResources[0].State})
	require.NoError(t, err)
	res.collect(read.Diagnostics)
	if len(res.Errors) > 0 {
		return res
	}
	s.state, err = read.NewState.Unmarshal(s.h.objType)
	require.NoError(t, err)
	res.Refreshed = s.state
	return res
}

// Plan runs `terraform plan` for the configuration: a refresh of the state, then the plan. With no state it plans a create.
func (s *Session) Plan(config map[string]any) Result {
	t, ctx := s.h.t, s.h.t.Context()
	t.Helper()
	s.config = s.h.value(config)
	if s.state.IsNull() {
		s.last, s.planned = Result{}, applyInput{}
		plan, err := s.h.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
			TypeName: s.h.typeName, PriorState: s.h.dyn(s.state), Config: s.h.dyn(s.config),
			ProposedNewState: s.h.dyn(proposedNew(s.h.block, s.state, s.config)),
		})
		require.NoError(t, err)
		s.last.collect(plan.Diagnostics)
		if len(s.last.Errors) == 0 {
			s.planned = applyInput{plannedState: plan.PlannedState, plannedPrivate: plan.PlannedPrivate}
			s.last.Planned, err = plan.PlannedState.Unmarshal(s.h.objType)
			require.NoError(t, err)
		}
		return s.last
	}
	s.last, s.planned = s.h.run(s.state, s.config)
	if len(s.last.Errors) == 0 {
		s.state = s.last.Refreshed
	}
	return s.last
}

// Resolve plans again once the values that were Unknown in the last plan are known, as Terraform does during the apply. A
// known value of the last plan that is another one now is an error, as in Terraform core.
func (s *Session) Resolve(config map[string]any) Result {
	s.h.t.Helper()
	first := s.last.Planned
	s.Plan(config)
	if len(s.last.Errors) == 0 {
		for _, p := range inconsistencies("", first, s.last.Planned) {
			s.last.Errors = append(s.last.Errors, "Provider produced inconsistent final plan: "+p)
		}
	}
	return s.last
}

// Apply applies the last plan, without a refresh, as `terraform apply` does once the plan is confirmed. A result that
// differs from a known planned value is an error, as in Terraform core.
func (s *Session) Apply() Result {
	t, ctx := s.h.t, s.h.t.Context()
	t.Helper()
	require.NotNil(t, s.planned.plannedState, "Apply needs a plan without errors")
	var res Result
	applied, err := s.h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: s.h.typeName, PriorState: s.h.dyn(s.state), PlannedState: s.planned.plannedState,
		Config: s.h.dyn(s.config), PlannedPrivate: s.planned.plannedPrivate,
	})
	require.NoError(t, err)
	res.collect(applied.Diagnostics)
	if applied.NewState == nil {
		return res
	}
	newState, err := applied.NewState.Unmarshal(s.h.objType)
	require.NoError(t, err)
	if len(res.Errors) == 0 {
		for _, p := range inconsistencies("", s.last.Planned, newState) {
			res.Errors = append(res.Errors, "Provider produced inconsistent result after apply: "+p)
		}
	}
	s.state = newState
	res.Refreshed = newState
	return res
}

// StateString returns a string of the state by its path, such as "variables", "KEY", "value"; list elements are ints.
func (s *Session) StateString(steps ...any) string {
	s.h.t.Helper()
	var out string
	require.NoError(s.h.t, s.stateValue(steps).As(&out))
	return out
}

// StateInt is StateString for a whole number.
func (s *Session) StateInt(steps ...any) int {
	s.h.t.Helper()
	var out *big.Float
	require.NoError(s.h.t, s.stateValue(steps).As(&out))
	require.NotNil(s.h.t, out, "null at %v", steps)
	n, _ := out.Int64()
	return int(n)
}

func (s *Session) stateValue(steps []any) tftypes.Value {
	t := s.h.t
	t.Helper()
	v := s.state
	for _, step := range steps {
		switch k := step.(type) {
		case int:
			items := elements(v)
			require.Less(t, k, len(items), "no element %v of %v", k, steps)
			v = items[k]
		case string:
			next, ok := entries(v)[k]
			require.True(t, ok, "no %q in the path %v", k, steps)
			v = next
		default:
			require.Failf(t, "bad path step", "%T", step)
		}
	}
	return v
}

// inconsistencies lists the paths where a known planned value is not what the apply returned.
func inconsistencies(path string, planned, got tftypes.Value) []string {
	if !planned.IsKnown() {
		return nil
	}
	if planned.IsNull() || got.IsNull() || !got.IsKnown() {
		if planned.Equal(got) {
			return nil
		}
		return []string{path}
	}
	typ := planned.Type()
	var out []string
	switch {
	case typ.Is(tftypes.Object{}), typ.Is(tftypes.Map{}):
		p, g := entries(planned), entries(got)
		if len(p) != len(g) {
			return []string{path}
		}
		for k, pv := range p {
			gv, ok := g[k]
			if !ok {
				out = append(out, path+"."+k)
				continue
			}
			out = append(out, inconsistencies(path+"."+k, pv, gv)...)
		}
	case typ.Is(tftypes.List{}):
		p, g := elements(planned), elements(got)
		if len(p) != len(g) {
			return []string{path}
		}
		for i := range p {
			out = append(out, inconsistencies(fmt.Sprintf("%s[%d]", path, i), p[i], g[i])...)
		}
	default:
		if planned.IsFullyKnown() && !planned.Equal(got) {
			out = append(out, path)
		}
	}
	return out
}
