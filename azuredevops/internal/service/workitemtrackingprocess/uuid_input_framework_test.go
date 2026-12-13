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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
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

// witUUIDInputObject is an object value of the schema with every attribute null except the given strings
// (names the schema does not have are ignored).
func witUUIDInputObject(t *testing.T, objType tftypes.Object, strs map[string]string) tftypes.Value {
	t.Helper()
	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range strs {
		if _, ok := objType.AttributeTypes[name]; ok {
			vals[name] = tftypes.NewValue(tftypes.String, v)
		}
	}
	return tftypes.NewValue(objType, vals)
}

// witUUIDInputRequireAttached fails unless call returned, without panicking, an error attached to attr.
func witUUIDInputRequireAttached(t *testing.T, what, attr string, call func() diag.Diagnostics) {
	t.Helper()
	var diags diag.Diagnostics
	panicked := false
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				panicked = true
				t.Errorf("%s panicked on a malformed %s: %v", what, attr, rec)
			}
		}()
		diags = call()
	}()
	if panicked {
		return
	}
	for _, d := range diags.Errors() {
		if withPath, ok := d.(diag.DiagnosticWithPath); ok && withPath.Path().Equal(path.Root(attr)) {
			require.Contains(t, d.Detail(), attr, what)
			require.Contains(t, d.Detail(), "UUID", what)
			return
		}
	}
	t.Errorf("%s: no error is attached to %q: %v", what, attr, diags)
}

// TestWorkItemTrackingProcessUUIDInput_methodsReturnAttachedErrorOnMalformedID: a malformed process_id (or an id
// that is parsed as a UUID) in the plan or the state gives an error attached to that attribute from Create, Read,
// Update and Delete, before anything is sent to the service (the client has no services, so reaching one panics).
func TestWorkItemTrackingProcessUUIDInput_methodsReturnAttachedErrorOnMalformedID(t *testing.T) {
	type tc struct {
		newResource func() resource.Resource
		createAttr  string // attribute checked in Create; "" when Create takes no id
		idAttr      string // an attribute other than process_id that is parsed as a UUID; "" for none
	}
	cases := map[string]tc{
		"control":               {NewControlResource, "process_id", ""},
		"field":                 {NewFieldResource, "process_id", ""},
		"group":                 {NewGroupResource, "process_id", ""},
		"inherited_control":     {NewInheritedControlResource, "process_id", ""},
		"inherited_page":        {NewInheritedPageResource, "process_id", ""},
		"inherited_state":       {NewInheritedStateResource, "process_id", "id"},
		"inherited_wit":         {NewInheritedWorkItemTypeResource, "process_id", ""},
		"page":                  {NewPageResource, "process_id", ""},
		"process":               {NewProcessResource, "parent_process_type_id", "id"},
		"rule":                  {NewRuleResource, "process_id", ""},
		"state":                 {NewStateResource, "process_id", "id"},
		"system_control":        {NewSystemControlResource, "process_id", ""},
		"work_item_type":        {NewWorkItemTypeResource, "process_id", ""},
		"workitemtype_behavior": {NewWorkItemTypeBehaviorResource, "process_id", ""},
	}
	ctx := context.Background()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := c.newResource()
			var sresp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &sresp)
			var cresp resource.ConfigureResponse
			r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &cresp)
			require.False(t, cresp.Diagnostics.HasError())
			objType, ok := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
			require.True(t, ok)

			plan := func(m map[string]string) tfsdk.Plan {
				return tfsdk.Plan{Schema: sresp.Schema, Raw: witUUIDInputObject(t, objType, m)}
			}
			state := func(m map[string]string) tfsdk.State {
				return tfsdk.State{Schema: sresp.Schema, Raw: witUUIDInputObject(t, objType, m)}
			}
			// Every other id is well formed; only the named attribute is a name.
			bad := func(attr string) map[string]string {
				m := map[string]string{
					"process_id": witUUIDInputGoodID, "id": witUUIDInputGoodID, "parent_process_type_id": witUUIDInputGoodID,
					"work_item_type_id": "Custom.Bug", "name": "x",
				}
				m[attr] = witUUIDInputBadName
				return m
			}
			attrs := []string{"process_id"}
			if c.idAttr != "" {
				attrs = append(attrs, c.idAttr)
			}
			if name == "process" {
				attrs = []string{"id"} // the process resource has no process_id
			}

			witUUIDInputRequireAttached(t, "Create", c.createAttr, func() diag.Diagnostics {
				resp := &resource.CreateResponse{State: state(nil)}
				r.Create(ctx, resource.CreateRequest{Plan: plan(bad(c.createAttr))}, resp)
				return resp.Diagnostics
			})
			for _, attr := range attrs {
				m := bad(attr)
				witUUIDInputRequireAttached(t, "Read("+attr+")", attr, func() diag.Diagnostics {
					resp := &resource.ReadResponse{State: state(m)}
					r.Read(ctx, resource.ReadRequest{State: state(m)}, resp)
					return resp.Diagnostics
				})
				witUUIDInputRequireAttached(t, "Update("+attr+")", attr, func() diag.Diagnostics {
					resp := &resource.UpdateResponse{State: state(m)}
					r.Update(ctx, resource.UpdateRequest{Plan: plan(m), State: state(m)}, resp)
					return resp.Diagnostics
				})
				witUUIDInputRequireAttached(t, "Delete("+attr+")", attr, func() diag.Diagnostics {
					resp := &resource.DeleteResponse{State: state(m)}
					r.Delete(ctx, resource.DeleteRequest{State: state(m)}, resp)
					return resp.Diagnostics
				})
			}
		})
	}
}

// TestWorkItemTrackingProcessUUIDInput_dataSourcesReturnAttachedErrorOnMalformedID: the data sources
// that parse the process id after the plan validator (a value unknown at plan time is validated only now).
func TestWorkItemTrackingProcessUUIDInput_dataSourcesReturnAttachedErrorOnMalformedID(t *testing.T) {
	cases := map[string]struct {
		newDataSource func() datasource.DataSource
		attr          string
	}{
		"process":         {NewProcessDataSource, "id"},
		"work_item_types": {NewWorkItemTypesDataSource, "process_id"},
		"work_item_type":  {NewWorkItemTypeDataSource, "process_id"},
	}
	ctx := context.Background()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d := c.newDataSource()
			var sresp datasource.SchemaResponse
			d.Schema(ctx, datasource.SchemaRequest{}, &sresp)
			var cresp datasource.ConfigureResponse
			d.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &cresp)
			require.False(t, cresp.Diagnostics.HasError())
			objType, ok := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
			require.True(t, ok)
			m := map[string]string{"process_id": witUUIDInputGoodID, "id": witUUIDInputGoodID, "work_item_type_id": "Custom.Bug"}
			m[c.attr] = witUUIDInputBadName
			witUUIDInputRequireAttached(t, "Read", c.attr, func() diag.Diagnostics {
				cfg := tfsdk.Config{Schema: sresp.Schema, Raw: witUUIDInputObject(t, objType, m)}
				resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema, Raw: witUUIDInputObject(t, objType, nil)}}
				d.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
				return resp.Diagnostics
			})
		})
	}
}
