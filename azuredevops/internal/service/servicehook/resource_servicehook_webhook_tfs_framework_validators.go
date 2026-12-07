package servicehook

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// tfsProjectScopedEventBlocks are the event blocks whose descriptor declares
// no input of their own, so their nested project_id can only repeat the
// top-level one.
var tfsProjectScopedEventBlocks = []string{
	"repository_created",
	"service_connection_created",
	"service_connection_updated",
}

// ConfigValidators enforces that exactly one of the 19 event blocks is set (an
// empty eventType is rejected by the service), and that the nested project_id
// of the events without inputs repeats the top-level project_id.
func (r *servicehookWebhookTfsResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("build_completed"),
			path.MatchRoot("git_pull_request_commented"),
			path.MatchRoot("git_pull_request_created"),
			path.MatchRoot("git_pull_request_merge_attempted"),
			path.MatchRoot("git_pull_request_updated"),
			path.MatchRoot("git_push"),
			path.MatchRoot("repository_created"),
			path.MatchRoot("repository_deleted"),
			path.MatchRoot("repository_forked"),
			path.MatchRoot("repository_renamed"),
			path.MatchRoot("repository_status_changed"),
			path.MatchRoot("service_connection_created"),
			path.MatchRoot("service_connection_updated"),
			path.MatchRoot("tfvc_checkin"),
			path.MatchRoot("work_item_commented"),
			path.MatchRoot("work_item_created"),
			path.MatchRoot("work_item_deleted"),
			path.MatchRoot("work_item_restored"),
			path.MatchRoot("work_item_updated"),
		),
		nestedProjectIDValidator{},
	}
}

// nestedProjectIDValidator rejects a nested project_id that differs from the
// top-level one: the service filters on the top-level project only, so a
// different nested value would be silently ignored.
type nestedProjectIDValidator struct{}

func (nestedProjectIDValidator) Description(_ context.Context) string {
	return "the nested project_id of repository_created, service_connection_created and service_connection_updated must equal the top-level project_id"
}

func (v nestedProjectIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v nestedProjectIDValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var projectID types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &projectID)...)
	if resp.Diagnostics.HasError() || projectID.IsNull() || projectID.IsUnknown() {
		return
	}

	for _, block := range tfsProjectScopedEventBlocks {
		var elems types.List
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(block), &elems)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if elems.IsNull() || elems.IsUnknown() {
			continue
		}
		for i, elem := range elems.Elements() {
			obj, ok := elem.(types.Object)
			if !ok || obj.IsNull() || obj.IsUnknown() {
				continue
			}
			nested, ok := obj.Attributes()["project_id"].(types.String)
			if !ok || nested.IsNull() || nested.IsUnknown() {
				continue
			}
			if nested.ValueString() != projectID.ValueString() {
				resp.Diagnostics.AddAttributeError(
					path.Root(block).AtListIndex(i).AtName("project_id"),
					"Invalid project_id",
					fmt.Sprintf("%s.project_id is %q but the top-level project_id is %q. The event has no project input of its own: "+
						"the subscription is filtered by the top-level project_id. Leave the nested project_id unset or set it to the same value.",
						block, nested.ValueString(), projectID.ValueString()),
				)
			}
		}
	}
}

var _ resource.ConfigValidator = nestedProjectIDValidator{}
