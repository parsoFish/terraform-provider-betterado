package release

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// ModifyPlan warns about variables whose value an update would lose (releaseDefinitionWarnVariables)
// and pins the computed `revision` to its prior-state value on a no-op
// plan, while leaving it unknown ("known after apply") on a genuine change.
//
// Why this is needed: `revision` is Computed with no plan modifier. The
// framework's plan gate (MarkComputedNilsAsUnknown) flips every config-null
// Computed attribute to unknown whenever the proposed new state differs from
// prior state — which happens on EVERY plan, because Terraform core nulls the
// config-omitted Optional+Computed nested blocks under the Required `stages`
// list. Those nested blocks are restored by their useStateForUnknown* plan
// modifiers, but `revision` had none, so it surfaced as a perpetual
// `~ revision = N -> (known after apply)` diff (the idempotency failure).
//
// A plain UseStateForUnknown is wrong for `revision`: ADO increments the
// revision on every update, so pinning it to prior on a real update produces a
// "Provider produced inconsistent result after apply". Instead this runs at
// resource scope — after all attribute plan modifiers have restored the nested
// blocks — and pins `revision` only when the rest of the planned state is
// byte-identical to prior state (a true no-op, where ADO will NOT bump the
// revision). On any real change it leaves `revision` unknown so the
// server-incremented value is accepted at apply.
func (r *releaseDefinitionFrameworkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Create (no prior state) or destroy (null plan): nothing to pin.
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	// The framework's plan gate (MarkComputedNilsAsUnknown) flips every
	// config-null Computed attribute to unknown whenever the proposed new state
	// differs from prior state — which happens on EVERY plan, because Terraform
	// core nulls the config-omitted Optional+Computed nested blocks under the
	// Required `stages` list. On a true no-op this leaves a spray of
	// `(known after apply)` diffs (revision, stage ids, ADO-assigned environment
	// ids, …) and, worse, "inconsistent result after apply" when ADO re-assigns
	// those server-managed values on the next write.
	//
	// If the ONLY differences between the proposed plan and prior state are
	// attributes the gate marked unknown, this is a genuine no-op: snap the whole
	// plan back to prior state so the plan is empty and nothing is sent to ADO.
	// On any real change, leave the plan untouched so server-(re)assigned
	// computed values are accepted at apply.
	if planIsNoOp(req.Plan.Raw, req.State.Raw) {
		resp.Plan.Raw = req.State.Raw.Copy()
		return
	}
	resp.Diagnostics.Append(releaseDefinitionWarnVariables(ctx, req)...)
}

// planIsNoOp reports whether `plan` equals `state` everywhere `plan` carries a
// known value — i.e. every difference is an unknown introduced by the framework's
// computed-nil gate. Such a plan represents no real change. A known value that
// differs from prior state (or a changed collection length) is a real change.
func planIsNoOp(plan, state tftypes.Value) bool {
	if !plan.IsKnown() {
		return true // unknown subtree — would be snapped back to prior state
	}
	if plan.IsNull() || state.IsNull() {
		return plan.Equal(state)
	}
	ty := plan.Type()
	switch {
	case ty.Is(tftypes.Object{}), ty.Is(tftypes.Map{}):
		var pm, sm map[string]tftypes.Value
		if err := plan.As(&pm); err != nil {
			return plan.Equal(state)
		}
		if err := state.As(&sm); err != nil {
			return false
		}
		if len(pm) != len(sm) {
			return false
		}
		for k, pv := range pm {
			sv, ok := sm[k]
			if !ok || !planIsNoOp(pv, sv) {
				return false
			}
		}
		return true
	case ty.Is(tftypes.List{}), ty.Is(tftypes.Set{}), ty.Is(tftypes.Tuple{}):
		var pl, sl []tftypes.Value
		if err := plan.As(&pl); err != nil {
			return plan.Equal(state)
		}
		if err := state.As(&sl); err != nil {
			return false
		}
		if len(pl) != len(sl) {
			return false
		}
		for i := range pl {
			if !planIsNoOp(pl[i], sl[i]) {
				return false
			}
		}
		return true
	default:
		return plan.Equal(state)
	}
}

// mergePlanComputed returns a value that equals `plan` for every KNOWN attribute
// and takes `api` only where the plan value is UNKNOWN. It is the core of the
// plan-faithful write path: Create/Update build the result from the plan (so every
// configured attribute — including the Sensitive variable `value`s — is exactly
// what the practitioner wrote) and fill only the server-assigned computed values
// (resource id, revision, stage ids, schedule job_ids, owner, …) that the plan
// left unknown from the concrete API-derived value. This makes the apply result
// consistent with the plan for every configured attribute BY CONSTRUCTION: ADO
// normalising a value it was sent can no longer produce "inconsistent values for
// sensitive attribute" — a genuinely divergent stored value instead surfaces as
// ordinary drift on the next read/plan.
//
// The top-level `stages` list is matched by stage `name` (ADO returns
// environments in a rank-sorted order that need not match the configured order);
// all other lists are matched positionally, which only affects how computed
// (unknown) fills are aligned — never a configured value, since those always come
// from the plan.
func mergePlanComputed(plan, api tftypes.Value) tftypes.Value {
	// Unknown in the plan → take the concrete server value.
	if !plan.IsKnown() {
		return api
	}
	// Explicit null (or any value once we cannot recurse) → the plan wins.
	if plan.IsNull() {
		return plan
	}

	ty := plan.Type()
	switch {
	case ty.Is(tftypes.Object{}):
		var pm map[string]tftypes.Value
		if err := plan.As(&pm); err != nil {
			return plan
		}
		am := map[string]tftypes.Value{}
		if api.IsKnown() && !api.IsNull() {
			if err := api.As(&am); err != nil {
				return api
			}
		}
		out := make(map[string]tftypes.Value, len(pm))
		for k, pv := range pm {
			av, ok := am[k]
			if !ok {
				out[k] = pv
				continue
			}
			if k == "stages" {
				out[k] = mergeStages(pv, av)
			} else {
				out[k] = mergePlanComputed(pv, av)
			}
		}
		return tftypes.NewValue(plan.Type(), out)
	case ty.Is(tftypes.Map{}):
		var pm map[string]tftypes.Value
		if err := plan.As(&pm); err != nil {
			return plan
		}
		am := map[string]tftypes.Value{}
		if api.IsKnown() && !api.IsNull() {
			if err := api.As(&am); err != nil {
				return api
			}
		}
		out := make(map[string]tftypes.Value, len(pm))
		for k, pv := range pm {
			if av, ok := am[k]; ok {
				out[k] = mergePlanComputed(pv, av)
			} else {
				out[k] = pv
			}
		}
		return tftypes.NewValue(plan.Type(), out)
	case ty.Is(tftypes.List{}), ty.Is(tftypes.Set{}), ty.Is(tftypes.Tuple{}):
		var pl []tftypes.Value
		if err := plan.As(&pl); err != nil {
			return plan
		}
		var al []tftypes.Value
		if api.IsKnown() && !api.IsNull() {
			if err := api.As(&al); err != nil {
				return api
			}
		}
		out := make([]tftypes.Value, len(pl))
		for i, pv := range pl {
			if i < len(al) {
				out[i] = mergePlanComputed(pv, al[i])
			} else {
				out[i] = pv
			}
		}
		return tftypes.NewValue(plan.Type(), out)
	default:
		return plan
	}
}

// mergeStages merges the plan and API stage lists element-by-element, matched by
// the stage `name` attribute and emitted in the PLAN's order. A per-name queue
// keeps duplicate names stable. A plan stage with no API counterpart keeps its
// plan value (should not occur after a successful create/update, since ADO
// returns every stage that was sent).
func mergeStages(plan, api tftypes.Value) tftypes.Value {
	if !plan.IsKnown() {
		return api
	}
	if plan.IsNull() {
		return plan
	}
	var pl []tftypes.Value
	if err := plan.As(&pl); err != nil {
		return plan
	}

	queues := map[string][]tftypes.Value{}
	if api.IsKnown() && !api.IsNull() {
		var al []tftypes.Value
		if err := api.As(&al); err != nil {
			return api
		}
		for _, av := range al {
			if n, ok := stageNameFromRaw(av); ok {
				queues[n] = append(queues[n], av)
			}
		}
	}

	out := make([]tftypes.Value, len(pl))
	for i, pv := range pl {
		if n, ok := stageNameFromRaw(pv); ok {
			if q := queues[n]; len(q) > 0 {
				out[i] = mergePlanComputed(pv, q[0])
				queues[n] = q[1:]
				continue
			}
		}
		out[i] = pv
	}
	return tftypes.NewValue(plan.Type(), out)
}

// stripUnknowns recursively replaces any remaining unknown value with a typed
// null. After mergePlanComputed every plan-unknown that had an API counterpart is
// already filled with a concrete value; the only unknowns that can survive are in
// the "no API counterpart" fallbacks (a plan list element or stage with no matching
// API element, where the plan element still carries unknown computed children).
// Terraform core rejects an apply result that contains any unknown value, but a
// typed null is consistency-legal for a Computed attribute — so this final pass
// guarantees the create/update result is fully known.
func stripUnknowns(v tftypes.Value) tftypes.Value {
	if !v.IsKnown() {
		return tftypes.NewValue(v.Type(), nil) // typed null
	}
	if v.IsNull() {
		return v
	}
	ty := v.Type()
	switch {
	case ty.Is(tftypes.Object{}), ty.Is(tftypes.Map{}):
		var m map[string]tftypes.Value
		if err := v.As(&m); err != nil {
			return v
		}
		out := make(map[string]tftypes.Value, len(m))
		for k, e := range m {
			out[k] = stripUnknowns(e)
		}
		return tftypes.NewValue(v.Type(), out)
	case ty.Is(tftypes.List{}), ty.Is(tftypes.Set{}), ty.Is(tftypes.Tuple{}):
		var l []tftypes.Value
		if err := v.As(&l); err != nil {
			return v
		}
		out := make([]tftypes.Value, len(l))
		for i, e := range l {
			out[i] = stripUnknowns(e)
		}
		return tftypes.NewValue(v.Type(), out)
	default:
		return v
	}
}

// stageNameFromRaw extracts a stage object's `name` attribute as a string.
func stageNameFromRaw(v tftypes.Value) (string, bool) {
	if !v.IsKnown() || v.IsNull() {
		return "", false
	}
	var m map[string]tftypes.Value
	if err := v.As(&m); err != nil {
		return "", false
	}
	nv, ok := m["name"]
	if !ok || !nv.IsKnown() || nv.IsNull() {
		return "", false
	}
	var s string
	if err := nv.As(&s); err != nil {
		return "", false
	}
	return s, true
}
