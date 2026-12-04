//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
)

func workItemValidateString(v validator.String, value types.String) bool {
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: value}, resp)
	return resp.Diagnostics.HasError()
}

func workItemValidateTags(tags ...string) bool {
	vals := make([]attr.Value, 0, len(tags))
	for _, t := range tags {
		vals = append(vals, types.StringValue(t))
	}
	resp := &validator.SetResponse{}
	workItemTags().ValidateSet(context.Background(), validator.SetRequest{
		Path:        path.Root("tags"),
		ConfigValue: types.SetValueMust(types.StringType, vals),
	}, resp)
	return resp.Diagnostics.HasError()
}

// wit-021
func TestWorkItemJSONObjectValidator(t *testing.T) {
	for _, ok := range []string{`{}`, `{"Custom.A": 1}`, `{"System.Title": "x", "n": null}`, ``} {
		assert.False(t, workItemValidateString(workItemJSONObject(), types.StringValue(ok)), "accepts %q", ok)
	}
	for _, bad := range []string{`{`, `[1,2]`, `"text"`, `not json`, `{"a": }`, `42`} {
		assert.True(t, workItemValidateString(workItemJSONObject(), types.StringValue(bad)), "rejects %q", bad)
	}
	assert.False(t, workItemValidateString(workItemJSONObject(), types.StringNull()))
	assert.False(t, workItemValidateString(workItemJSONObject(), types.StringUnknown()))
}

// wit-022
func TestWorkItemTagsValidator(t *testing.T) {
	assert.False(t, workItemValidateTags("a", "b c", "Tag-3"))
	assert.False(t, workItemValidateTags(strings.Repeat("x", workItemTagMaxLength)))

	assert.True(t, workItemValidateTags("a;b"), "a semicolon splits the tag in two on read-back")
	assert.True(t, workItemValidateTags("ok", " "), "blank")
	assert.True(t, workItemValidateTags(""), "empty")
	assert.True(t, workItemValidateTags(" padded"), "leading whitespace is trimmed by the service")
	assert.True(t, workItemValidateTags("padded "), "trailing whitespace is trimmed by the service")
	assert.True(t, workItemValidateTags("Tag", "tag"), "tags are case-insensitive")
	assert.True(t, workItemValidateTags(strings.Repeat("x", workItemTagMaxLength+1)))

	resp := &validator.SetResponse{}
	workItemTags().ValidateSet(context.Background(), validator.SetRequest{ConfigValue: types.SetUnknown(types.StringType)}, resp)
	assert.False(t, resp.Diagnostics.HasError())
}

func TestWorkItemRelValidator(t *testing.T) {
	assert.False(t, workItemValidateString(workItemRelNotManagedElsewhere(), types.StringValue("System.LinkTypes.Related")))
	assert.False(t, workItemValidateString(workItemRelNotManagedElsewhere(), types.StringValue("Hyperlink")))
	assert.True(t, workItemValidateString(workItemRelNotManagedElsewhere(), types.StringValue("System.LinkTypes.Hierarchy-Reverse")))
	assert.True(t, workItemValidateString(workItemRelNotManagedElsewhere(), types.StringValue("system.linktypes.hierarchy-reverse")))
	assert.True(t, workItemValidateString(workItemRelNotManagedElsewhere(), types.StringValue("AttachedFile")))
}

func TestWorkItemRelTargetValidator(t *testing.T) {
	for _, ok := range []string{"12", "https://example.com/a", "vstfs:///Git/Ref/p%2Fr%2FGBmain"} {
		assert.False(t, workItemValidateString(workItemRelTarget(), types.StringValue(ok)), "accepts %q", ok)
	}
	for _, bad := range []string{"0", "-3", "not a target", "example.com/path", "https://dev.azure.com/o/p/_apis/wit/workItems/5", ""} {
		assert.True(t, workItemValidateString(workItemRelTarget(), types.StringValue(bad)), "rejects %q", bad)
	}
}

func TestWorkItemBase64Validator(t *testing.T) {
	assert.False(t, workItemValidateString(workItemBase64(), types.StringValue("aGVsbG8=")))
	assert.False(t, workItemValidateString(workItemBase64(), types.StringValue("")))
	assert.True(t, workItemValidateString(workItemBase64(), types.StringValue("not base64!")))
}
