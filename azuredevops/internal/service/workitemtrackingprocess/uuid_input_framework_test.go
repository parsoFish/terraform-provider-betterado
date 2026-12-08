//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

const (
	witUUIDInputGoodID  = "6c1f1c3e-6b2a-4a43-9f0e-2f5d3f8f2d11"
	witUUIDInputBadName = "Fabrikam Agile"
)

// witUUIDInputValidate runs the validators of a string attribute over a configured value.
func witUUIDInputValidate(t *testing.T, vs []validator.String, attr string, v types.String) diag.Diagnostics {
	t.Helper()
	var all diag.Diagnostics
	for _, val := range vs {
		resp := &validator.StringResponse{}
		val.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attr), ConfigValue: v}, resp)
		all.Append(resp.Diagnostics...)
	}
	return all
}

func witUUIDInputRequireRejected(t *testing.T, vs []validator.String, attr string) {
	t.Helper()
	require.NotEmpty(t, vs, "%s has no validator, so a bad value is only found at apply", attr)
	require.False(t, witUUIDInputValidate(t, vs, attr, types.StringValue(witUUIDInputGoodID)).HasError())
	require.False(t, witUUIDInputValidate(t, vs, attr, types.StringUnknown()).HasError(), "a value unknown at plan time must pass")
	diags := witUUIDInputValidate(t, vs, attr, types.StringValue(witUUIDInputBadName))
	require.True(t, diags.HasError(), "a process name must be rejected")
	require.Contains(t, diags.Errors()[0].Detail(), attr)
	require.Contains(t, diags.Errors()[0].Detail(), "UUID")
}

func TestWorkItemTrackingProcessUUIDInput_processIDRejectedAtPlan(t *testing.T) {
	resources := map[string]func() resource.Resource{
		"control":           NewControlResource,
		"field":             NewFieldResource,
		"group":             NewGroupResource,
		"inherited_control": NewInheritedControlResource,
		"inherited_page":    NewInheritedPageResource,
		"inherited_state":   NewInheritedStateResource,
		"page":              NewPageResource,
		"rule":              NewRuleResource,
		"state":             NewStateResource,
		"system_control":    NewSystemControlResource,
		"work_item_type":    NewWorkItemTypeResource,
	}
	for name, newResource := range resources {
		t.Run("resource/"+name, func(t *testing.T) {
			var resp resource.SchemaResponse
			newResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
			attr, ok := resp.Schema.Attributes["process_id"].(rschema.StringAttribute)
			require.True(t, ok)
			witUUIDInputRequireRejected(t, attr.Validators, "process_id")
		})
	}

	dataSources := map[string]struct {
		newDataSource func() datasource.DataSource
		attr          string
	}{
		"work_item_type":  {NewWorkItemTypeDataSource, "process_id"},
		"work_item_types": {NewWorkItemTypesDataSource, "process_id"},
		"process":         {NewProcessDataSource, "id"},
	}
	for name, tc := range dataSources {
		t.Run("data/"+name, func(t *testing.T) {
			var resp datasource.SchemaResponse
			tc.newDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
			attr, ok := resp.Schema.Attributes[tc.attr].(dschema.StringAttribute)
			require.True(t, ok)
			witUUIDInputRequireRejected(t, attr.Validators, tc.attr)
		})
	}
}

// TestWorkItemTrackingProcessUUIDInput_importRejectsMalformedProcessID: an import ID is typed by a
// person, and its process segment goes to the API as a UUID; a name must be an error, not a panic.
func TestWorkItemTrackingProcessUUIDInput_importRejectsMalformedProcessID(t *testing.T) {
	cases := map[string]struct {
		newResource func() resource.Resource
		importID    string
	}{
		"field":          {NewFieldResource, witUUIDInputBadName + "/Microsoft.VSTS.Common.Priority/field-1"},
		"rule":           {NewRuleResource, witUUIDInputBadName + "/Custom.Bug/" + witUUIDInputGoodID},
		"work_item_type": {NewWorkItemTypeResource, witUUIDInputBadName + "/Custom.Bug"},
		"process":        {NewProcessResource, witUUIDInputBadName},
		"state":          {NewStateResource, witUUIDInputBadName + "/Custom.Bug/" + witUUIDInputGoodID},
		"group":          {NewGroupResource, witUUIDInputBadName + "/Custom.Bug/p/s/g"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			r := tc.newResource()
			var sresp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &sresp)
			objType, ok := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
			require.True(t, ok)
			vals := map[string]tftypes.Value{}
			for k, typ := range objType.AttributeTypes {
				vals[k] = tftypes.NewValue(typ, nil)
			}
			resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(objType, vals)}}
			require.NotPanics(t, func() {
				r.(resource.ResourceWithImportState).ImportState(ctx, resource.ImportStateRequest{ID: tc.importID}, resp)
			})
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}
