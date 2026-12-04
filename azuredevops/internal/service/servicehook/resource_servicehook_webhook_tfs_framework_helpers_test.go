//go:build all || resource_servicehook_webhook_tfs

package servicehook

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

const (
	tfsTestProjectID = "11111111-1111-1111-1111-111111111111"
	tfsTestOtherID   = "22222222-2222-2222-2222-222222222222"
	tfsTestSubID     = "33333333-3333-3333-3333-333333333333"
	tfsTestRepoID    = "44444444-4444-4444-4444-444444444444"
)

// tfsTestSchema returns the live resource schema.
func tfsTestSchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	NewServicehookWebhookTfsResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

// tfsTestObjectType is the terraform object type of the whole resource.
func tfsTestObjectType(t *testing.T) tftypes.Object {
	t.Helper()
	typ, ok := tfsTestSchema(t).Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	return typ
}

// tfsNullValues is an all-null value map for an object type.
func tfsNullValues(typ tftypes.Object) map[string]tftypes.Value {
	vals := make(map[string]tftypes.Value, len(typ.AttributeTypes))
	for name, at := range typ.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	return vals
}

// tfsBlock builds a one-element list value for the named event block, every
// attribute null apart from the ones given.
func tfsBlock(t *testing.T, name string, attrs map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	listType, ok := tfsTestObjectType(t).AttributeTypes[name].(tftypes.List)
	require.True(t, ok, "block %q is not a list", name)
	objType, ok := listType.ElementType.(tftypes.Object)
	require.True(t, ok)
	vals := tfsNullValues(objType)
	for k, v := range attrs {
		vals[k] = v
	}
	return tftypes.NewValue(listType, []tftypes.Value{tftypes.NewValue(objType, vals)})
}

// tfsConfigWith builds a tfsdk.Config in which everything is null except what
// is given.
func tfsConfigWith(t *testing.T, attrs map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	typ := tfsTestObjectType(t)
	vals := tfsNullValues(typ)
	for k, v := range attrs {
		vals[k] = v
	}
	return tfsdk.Config{Schema: tfsTestSchema(t), Raw: tftypes.NewValue(typ, vals)}
}

func tfsStr(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
func tfsBool(b bool) tftypes.Value  { return tftypes.NewValue(tftypes.Bool, b) }

// tfsPlanBase is a plan with every default applied and every server-computed
// attribute unknown: what Create receives for a minimal configuration.
func tfsPlanBase(t *testing.T) map[string]tftypes.Value {
	t.Helper()
	typ := tfsTestObjectType(t)
	vals := tfsNullValues(typ)
	for _, name := range []string{"id", "action_description", "event_description", "created_date", "tfs_subscription_id", "modified_date", "last_probation_retry_date"} {
		vals[name] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	}
	for _, name := range []string{"created_by", "modified_by", "subscriber", "probation_retries"} {
		vals[name] = tftypes.NewValue(typ.AttributeTypes[name], tftypes.UnknownValue)
	}
	vals["status"] = tfsStr("enabled")
	vals["project_id"] = tfsStr(tfsTestProjectID)
	vals["url"] = tfsStr("https://example.com/hook")
	vals["accept_untrusted_certs"] = tfsBool(false)
	vals["basic_auth_username"] = tfsStr("")
	vals["basic_auth_password"] = tfsStr("")
	vals["resource_details_to_send"] = tfsStr("all")
	vals["messages_to_send"] = tfsStr("all")
	vals["detailed_messages_to_send"] = tfsStr("all")
	vals["resource_version"] = tfsStr("latest")
	return vals
}
