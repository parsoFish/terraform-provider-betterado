package build

// resource_build_definition_framework_latest_build.go — the computed latest_build attribute of
// betterado_build_definition. The service returns the latest build only when the definition is
// read with includeLatestBuilds, so it is set on read and carried over unchanged by a write.

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

var bdFwLatestBuildObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":             types.Int64Type,
	"build_number":   types.StringType,
	"status":         types.StringType,
	"result":         types.StringType,
	"source_branch":  types.StringType,
	"source_version": types.StringType,
	"queue_time":     types.StringType,
	"start_time":     types.StringType,
	"finish_time":    types.StringType,
}}

func bdFwLatestBuildAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":             schema.Int64Attribute{Computed: true, Description: "The build ID."},
		"build_number":   schema.StringAttribute{Computed: true, Description: "The build number."},
		"status":         schema.StringAttribute{Computed: true, Description: "The build status, for example `inProgress` or `completed`."},
		"result":         schema.StringAttribute{Computed: true, Description: "The build result, for example `succeeded`; null until the build has finished."},
		"source_branch":  schema.StringAttribute{Computed: true, Description: "The branch the build ran against."},
		"source_version": schema.StringAttribute{Computed: true, Description: "The commit the build ran against."},
		"queue_time":     schema.StringAttribute{Computed: true, Description: "When the build was queued (RFC 3339)."},
		"start_time":     schema.StringAttribute{Computed: true, Description: "When the build started (RFC 3339)."},
		"finish_time":    schema.StringAttribute{Computed: true, Description: "When the build finished (RFC 3339)."},
	}
}

// flattenBdFwLatestBuild maps definition.latestBuild; no build yields a null object.
func flattenBdFwLatestBuild(b *build.Build) (types.Object, error) {
	if b == nil {
		return types.ObjectNull(bdFwLatestBuildObjType.AttrTypes), nil
	}
	id := types.Int64Null()
	if b.Id != nil {
		id = types.Int64Value(int64(*b.Id))
	}
	status, result := types.StringNull(), types.StringNull()
	if b.Status != nil {
		status = types.StringValue(string(*b.Status))
	}
	if b.Result != nil {
		result = types.StringValue(string(*b.Result))
	}
	obj, diags := types.ObjectValue(bdFwLatestBuildObjType.AttrTypes, map[string]attr.Value{
		"id":             id,
		"build_number":   bdFwStringOrNull(b.BuildNumber),
		"status":         status,
		"result":         result,
		"source_branch":  bdFwStringOrNull(b.SourceBranch),
		"source_version": bdFwStringOrNull(b.SourceVersion),
		"queue_time":     bdFwTimeOrNull(b.QueueTime),
		"start_time":     bdFwTimeOrNull(b.StartTime),
		"finish_time":    bdFwTimeOrNull(b.FinishTime),
	})
	if diags.HasError() {
		return types.ObjectNull(bdFwLatestBuildObjType.AttrTypes), fmt.Errorf("converting latest_build: %s", diags)
	}
	return obj, nil
}

func bdFwTimeOrNull(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}
