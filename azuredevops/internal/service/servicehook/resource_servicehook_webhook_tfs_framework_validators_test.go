//go:build all || resource_servicehook_webhook_tfs

package servicehook

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tfsStringAttr returns a top-level string attribute, or the attribute inside
// an event block when block is not empty.
func tfsStringAttr(t *testing.T, block, name string) schema.StringAttribute {
	t.Helper()
	s := tfsTestSchema(t)
	attrs := s.Attributes
	if block != "" {
		b, ok := s.Blocks[block].(schema.ListNestedBlock)
		require.True(t, ok, "block %q missing", block)
		attrs = b.NestedObject.Attributes
	}
	a, ok := attrs[name].(schema.StringAttribute)
	require.True(t, ok, "attribute %s.%s is not a string attribute", block, name)
	return a
}

func tfsStringErrors(a schema.StringAttribute, value string) bool {
	resp := &validator.StringResponse{}
	for _, v := range a.Validators {
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
	}
	return resp.Diagnostics.HasError()
}

func TestServicehookWebhookTfs_BasicAuthValidators(t *testing.T) {
	for _, name := range []string{"basic_auth_username", "basic_auth_password"} {
		t.Run(name, func(t *testing.T) {
			a := tfsStringAttr(t, "", name)
			for _, ok := range []string{"", "user", "p@ss:word!", strings.Repeat("a", 256)} {
				assert.False(t, tfsStringErrors(a, ok), "%q must be accepted", ok)
			}
			for _, bad := range []string{"has space", "tab\there", " lead", "trail ", "new\nline", strings.Repeat("a", 257)} {
				assert.True(t, tfsStringErrors(a, bad), "%q must be rejected", bad)
			}
		})
	}
}

func TestServicehookWebhookTfs_BusinessJustificationValidator(t *testing.T) {
	a := tfsStringAttr(t, "", "business_justification")
	assert.True(t, a.Optional)
	assert.False(t, tfsStringErrors(a, "needed for audit"))
	assert.False(t, tfsStringErrors(a, strings.Repeat("a", 1024)))
	assert.True(t, tfsStringErrors(a, strings.Repeat("a", 1025)))
	assert.True(t, tfsStringErrors(a, ""))
}

func TestServicehookWebhookTfs_RepositoryIDMustBeGUID(t *testing.T) {
	blocks := []string{
		"git_pull_request_commented", "git_pull_request_created", "git_pull_request_merge_attempted",
		"git_pull_request_updated", "git_push",
	}
	for _, block := range blocks {
		t.Run(block, func(t *testing.T) {
			a := tfsStringAttr(t, block, "repository_id")
			assert.False(t, tfsStringErrors(a, tfsTestRepoID))
			assert.True(t, tfsStringErrors(a, "my-repo"))
			assert.True(t, tfsStringErrors(a, "44444444-4444-4444-4444"))
		})
	}
}

func TestServicehookWebhookTfs_EnumValidators(t *testing.T) {
	cases := []struct {
		block, attr string
		valid       []string
	}{
		{"build_completed", "build_status", []string{"Succeeded", "PartiallySucceeded", "Failed", "Stopped"}},
		{"git_pull_request_merge_attempted", "merge_result", []string{"Succeeded", "Unsuccessful", "Conflicts", "Failure", "RejectedByPolicy"}},
		{"git_pull_request_updated", "notification_type", []string{"PushNotification", "ReviewersUpdateNotification", "StatusUpdateNotification", "ReviewerVoteNotification"}},
	}
	for _, c := range cases {
		t.Run(c.block+"."+c.attr, func(t *testing.T) {
			a := tfsStringAttr(t, c.block, c.attr)
			for _, v := range c.valid {
				assert.False(t, tfsStringErrors(a, v), "%q must be accepted", v)
			}
			for _, bad := range []string{"succeeded", "Unknown", "", "Succeeded "} {
				assert.True(t, tfsStringErrors(a, bad), "%q must be rejected", bad)
			}
		})
	}
}

func tfsHeadersErrors(t *testing.T, headers map[string]string) bool {
	t.Helper()
	a, ok := tfsTestSchema(t).Attributes["http_headers"].(schema.MapAttribute)
	require.True(t, ok)
	val, diags := types.MapValueFrom(context.Background(), types.StringType, headers)
	require.False(t, diags.HasError())
	resp := &validator.MapResponse{}
	for _, v := range a.Validators {
		v.ValidateMap(context.Background(), validator.MapRequest{ConfigValue: val}, resp)
	}
	return resp.Diagnostics.HasError()
}

func TestServicehookWebhookTfs_HttpHeadersValidators(t *testing.T) {
	assert.False(t, tfsHeadersErrors(t, map[string]string{"X-Token": "abc", "Accept": "application/json; q=0.9"}))
	assert.False(t, tfsHeadersErrors(t, map[string]string{"X-Empty": ""}))
	assert.True(t, tfsHeadersErrors(t, map[string]string{"X:Token": "abc"}), "colon in a name")
	assert.True(t, tfsHeadersErrors(t, map[string]string{"X Token": "abc"}), "space in a name")
	assert.True(t, tfsHeadersErrors(t, map[string]string{"": "abc"}), "empty name")
	assert.True(t, tfsHeadersErrors(t, map[string]string{"X-Token": "line1\nline2"}), "newline in a value")
	assert.True(t, tfsHeadersErrors(t, map[string]string{"X-Token": "a\rb"}), "carriage return in a value")
}

// tfsConfigErrors runs every ConfigValidator over a config and reports whether
// any raised an error.
func tfsConfigErrors(t *testing.T, attrs map[string]tftypes.Value) bool {
	t.Helper()
	r := NewServicehookWebhookTfsResource().(resource.ResourceWithConfigValidators)
	cfg := tfsConfigWith(t, attrs)
	resp := &resource.ValidateConfigResponse{}
	for _, v := range r.ConfigValidators(context.Background()) {
		v.ValidateResource(context.Background(), resource.ValidateConfigRequest{Config: cfg}, resp)
	}
	return resp.Diagnostics.HasError()
}

func TestServicehookWebhookTfs_ExactlyOneEventBlock(t *testing.T) {
	base := map[string]tftypes.Value{"project_id": tfsStr(tfsTestProjectID), "url": tfsStr("https://example.com")}
	with := func(blocks ...string) map[string]tftypes.Value {
		m := map[string]tftypes.Value{}
		for k, v := range base {
			m[k] = v
		}
		for _, b := range blocks {
			m[b] = tfsBlock(t, b, nil)
		}
		return m
	}
	assert.True(t, tfsConfigErrors(t, with()), "no event block must be rejected")
	assert.False(t, tfsConfigErrors(t, with("git_push")))
	assert.False(t, tfsConfigErrors(t, with("work_item_updated")))
	assert.True(t, tfsConfigErrors(t, with("git_push", "build_completed")), "two event blocks must be rejected")
}

func TestServicehookWebhookTfs_NestedProjectIDMustMatchTopLevel(t *testing.T) {
	for _, block := range []string{"repository_created", "service_connection_created", "service_connection_updated"} {
		t.Run(block, func(t *testing.T) {
			cfg := func(nested tftypes.Value) map[string]tftypes.Value {
				return map[string]tftypes.Value{
					"project_id": tfsStr(tfsTestProjectID),
					block:        tfsBlock(t, block, map[string]tftypes.Value{"project_id": nested}),
				}
			}
			assert.False(t, tfsConfigErrors(t, cfg(tfsStr(tfsTestProjectID))), "same project accepted")
			assert.False(t, tfsConfigErrors(t, cfg(tftypes.NewValue(tftypes.String, nil))), "unset accepted")
			assert.False(t, tfsConfigErrors(t, cfg(tftypes.NewValue(tftypes.String, tftypes.UnknownValue))), "unknown accepted")
			assert.True(t, tfsConfigErrors(t, cfg(tfsStr(tfsTestOtherID))), "another project rejected")
		})
	}
}
