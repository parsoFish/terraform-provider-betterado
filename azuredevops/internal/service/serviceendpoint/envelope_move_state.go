package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// envelope_move_state.go: the envelope forwards the state movers of the typed resource it wraps, so
// that a `moved` block can carry the state of a removed type to a typed service endpoint resource.

var _ resource.ResourceWithMoveState = (*envelopeResource)(nil)

// MoveState returns the state movers of the typed resource, each writing its target state in the
// typed resource's own schema; the envelope then adds its attributes, which are null until the read
// that follows the move fills them (as after an import). A typed resource without movers has none.
func (e *envelopeResource) MoveState(ctx context.Context) []resource.StateMover {
	movable, ok := e.inner.(resource.ResourceWithMoveState)
	if !ok {
		return nil
	}
	inner := movable.MoveState(ctx)
	movers := make([]resource.StateMover, 0, len(inner))
	for _, mover := range inner {
		movers = append(movers, resource.StateMover{
			SourceSchema: mover.SourceSchema,
			StateMover:   e.forwardMove(mover.StateMover),
		})
	}
	return movers
}

// forwardMove runs one mover of the typed resource against a response in the typed schema, and
// extends the state it wrote to the envelope's schema. A mover that skips the request leaves the
// response untouched.
func (e *envelopeResource) forwardMove(move func(context.Context, resource.MoveStateRequest, *resource.MoveStateResponse)) func(context.Context, resource.MoveStateRequest, *resource.MoveStateResponse) {
	return func(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
		e.schemas(ctx)
		innerResp := resource.MoveStateResponse{
			TargetState:    tfsdk.State{Schema: e.innerSchema, Raw: tftypes.NewValue(e.innerType(ctx), nil)},
			TargetPrivate:  resp.TargetPrivate,
			TargetIdentity: resp.TargetIdentity,
		}
		move(ctx, req, &innerResp)
		resp.Diagnostics.Append(innerResp.Diagnostics...)
		resp.TargetPrivate = innerResp.TargetPrivate
		resp.TargetIdentity = innerResp.TargetIdentity
		if resp.Diagnostics.HasError() || innerResp.TargetState.Raw.IsNull() {
			return
		}
		raw, err := e.extend(ctx, innerResp.TargetState.Raw, tftypes.NewValue(tftypes.Object{}, nil), false)
		if err != nil {
			resp.Diagnostics.AddError("Internal error building the moved service endpoint state", err.Error())
			return
		}
		resp.TargetState.Raw = raw
		if e.hasExtra(envAttrDeleteServicePrincipal) {
			resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root(envAttrDeleteServicePrincipal), false)...)
		}
	}
}
