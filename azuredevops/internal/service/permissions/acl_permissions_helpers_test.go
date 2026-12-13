//go:build all || permissions

package permissions

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// aclPermissionsNullTimeouts is the value of an unset timeouts block.
func aclPermissionsNullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
	})}
}

// aclPermissionsTestApply runs the write path of r the way Create does, on a model holding the plan: the
// plan is the model, the timeout is the one the write waits for, and what the write leaves in state is read
// back into the model. The error of the write is returned as it is.
func aclPermissionsTestApply[M any](t *testing.T, r *aclPermissionsResource, model *M, timeout time.Duration) error {
	t.Helper()
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	sch := schemaResp.Schema
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	aclPermissionsTestNormalise(model, timeout)
	setDiags := plan.Set(ctx, model)
	require.False(t, setDiags.HasError(), "%v", setDiags)

	v, diags := r.values(ctx, plan)
	require.False(t, diags.HasError(), "%v", diags)
	token, details, err := r.applyPermissions(ctx, v, timeout)
	if err != nil {
		return err
	}
	state := tfsdk.State{Schema: sch, Raw: plan.Raw}
	require.False(t, state.SetAttribute(ctx, path.Root("id"), token+"/"+v.Principal).HasError())
	require.False(t, aclPermissionsSetComputed(ctx, &state, details).HasError())
	require.False(t, state.Get(ctx, model).HasError())
	return nil
}

// aclPermissionsTestNormalise gives the zero-valued attributes of a test model the typed null a plan
// holds: a null map, and the create timeout the write is to wait for.
func aclPermissionsTestNormalise[M any](model *M, timeout time.Duration) {
	value := reflect.ValueOf(model).Elem()
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		switch current := field.Interface().(type) {
		case timeouts.Value:
			field.Set(reflect.ValueOf(timeouts.Value{Object: types.ObjectValueMust(
				map[string]attr.Type{"create": types.StringType, "update": types.StringType},
				map[string]attr.Value{"create": types.StringValue(timeout.String()), "update": types.StringNull()},
			)}))
		case types.Map:
			if current.ElementType(context.Background()) == nil {
				field.Set(reflect.ValueOf(types.MapNull(types.StringType)))
			}
		}
	}
}

func init() {
	// Keep the data source settle loop fast in the unit tests.
	aclPermissionsDataSettleInterval = time.Millisecond
}
