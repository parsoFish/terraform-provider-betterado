//go:build all || resource_task_group_framework

package taskagent

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func taskGroupRunStringValidators(validators []validator.String, value string) bool {
	var vr validator.StringResponse
	req := validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}
	for _, v := range validators {
		v.ValidateString(context.Background(), req, &vr)
	}
	return vr.Diagnostics.HasError()
}

func taskGroupSchemaAttributes(t *testing.T) map[string]schema.Attribute {
	t.Helper()
	resp := &resource.SchemaResponse{}
	NewTaskGroupResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema.Attributes
}

// TestUnitTaskGroup_Schema_RestoredSDKv2Validators holds the plan-time constraints
// provider 2.0.2 had: not-blank names and task fields, UUID ids, non-negative
// version numbers, at least one task and exactly one version.
func TestUnitTaskGroup_Schema_RestoredSDKv2Validators(t *testing.T) {
	attrs := taskGroupSchemaAttributes(t)
	task := attrs["task"].(schema.ListNestedAttribute).NestedObject.Attributes
	notBlank := map[string]bool{"x": false, "a b": false, "": true, "   ": true, "\t\n": true}
	uuids := map[string]bool{uuid.NewString(): false, "": true, "not-a-uuid": true, "3dc37e79": true}

	cases := []struct {
		name       string
		validators []validator.String
		values     map[string]bool
	}{
		{"name", attrs["name"].(schema.StringAttribute).Validators, notBlank},
		{"project_id", attrs["project_id"].(schema.StringAttribute).Validators, uuids},
		{"task.display_name", task["display_name"].(schema.StringAttribute).Validators, notBlank},
		{"task.task_id", task["task_id"].(schema.StringAttribute).Validators, uuids},
		{"task.task_version", task["task_version"].(schema.StringAttribute).Validators, notBlank},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.NotEmpty(t, c.validators, "the constraint of provider 2.0.2 is back")
			for value, wantErr := range c.values {
				assert.Equal(t, wantErr, taskGroupRunStringValidators(c.validators, value), "value %q", value)
			}
		})
	}
}

func TestUnitTaskGroup_Schema_VersionNumbersAreNotNegative(t *testing.T) {
	version := taskGroupSchemaAttributes(t)["version"].(schema.ListNestedAttribute).NestedObject.Attributes
	for _, field := range []string{"major", "minor", "patch"} {
		validators := version[field].(schema.Int64Attribute).Validators
		require.NotEmpty(t, validators, field)
		for value, wantErr := range map[int64]bool{0: false, 1: false, 12: false, -1: true, -100: true} {
			var vr validator.Int64Response
			req := validator.Int64Request{Path: path.Root(field), ConfigValue: types.Int64Value(value)}
			for _, v := range validators {
				v.ValidateInt64(context.Background(), req, &vr)
			}
			assert.Equal(t, wantErr, vr.Diagnostics.HasError(), "%s = %d", field, value)
		}
	}
}

func taskGroupRunListValidators(validators []validator.List, elems int) bool {
	values := make([]types.String, elems)
	for i := range values {
		values[i] = types.StringValue("x")
	}
	list, _ := types.ListValueFrom(context.Background(), types.StringType, values)
	var vr validator.ListResponse
	req := validator.ListRequest{Path: path.Root("x"), ConfigValue: list}
	for _, v := range validators {
		v.ValidateList(context.Background(), req, &vr)
	}
	return vr.Diagnostics.HasError()
}

func TestUnitTaskGroup_Schema_TaskAndVersionListSizes(t *testing.T) {
	attrs := taskGroupSchemaAttributes(t)

	taskValidators := attrs["task"].(schema.ListNestedAttribute).Validators
	require.NotEmpty(t, taskValidators)
	assert.True(t, taskGroupRunListValidators(taskValidators, 0), "an empty task list is rejected")
	assert.False(t, taskGroupRunListValidators(taskValidators, 1))
	assert.False(t, taskGroupRunListValidators(taskValidators, 3))

	versionValidators := attrs["version"].(schema.ListNestedAttribute).Validators
	require.NotEmpty(t, versionValidators)
	assert.True(t, taskGroupRunListValidators(versionValidators, 0), "an empty version list is rejected")
	assert.False(t, taskGroupRunListValidators(versionValidators, 1))
	assert.True(t, taskGroupRunListValidators(versionValidators, 2), "more than one version is rejected")
}

func TestUnitTaskGroupDataSource_Schema_ProjectIDValidator(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewTaskGroupDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	validators := resp.Schema.Attributes["project_id"].(dsschema.StringAttribute).Validators
	require.NotEmpty(t, validators, "the UUID constraint of provider 2.0.2 is back")
	for value, wantErr := range map[string]bool{uuid.NewString(): false, "": true, "not-a-uuid": true} {
		assert.Equal(t, wantErr, taskGroupRunStringValidators(validators, value), "value %q", value)
	}
}
