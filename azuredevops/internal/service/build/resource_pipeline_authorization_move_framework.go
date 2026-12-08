package build

// resource_pipeline_authorization_move_framework.go — the state mover that lets a `moved` block
// carry a betterado_resource_authorization resource (removed before 3.0.0, deprecated in 2.0.2) to
// betterado_pipeline_authorization.
//
// The two types authorize a resource for pipelines through the same service. The old state holds
// everything the new one needs: the project, the resource and its type, the pipeline when it
// authorized one, and the fact that the authorization exists. What the service reports about it
// (authorized_by, authorized_on) is left null for the read that follows the move to fill.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/statemove"
)

var _ resource.ResourceWithMoveState = (*PipelineAuthorizationResource)(nil)

const (
	// pipelineAuthorizationMoveSourceType is the removed type this resource takes over.
	pipelineAuthorizationMoveSourceType = "betterado_resource_authorization"
	// pipelineAuthorizationMoveSourceSchemaVersion is the schema version the removed type had: it never set one.
	pipelineAuthorizationMoveSourceSchemaVersion = 0
)

// pipelineAuthorizationMoveSource is a betterado_resource_authorization state as 2.0.2 wrote it.
type pipelineAuthorizationMoveSource struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	ResourceID   types.String `tfsdk:"resource_id"`
	DefinitionID types.Int64  `tfsdk:"definition_id"`
	Type         types.String `tfsdk:"type"`
	Authorized   types.Bool   `tfsdk:"authorized"`
}

func pipelineAuthorizationMoveSourceSchema() *schema.Schema {
	return &schema.Schema{Attributes: map[string]schema.Attribute{
		"id":            schema.StringAttribute{Computed: true},
		"project_id":    schema.StringAttribute{Required: true},
		"resource_id":   schema.StringAttribute{Required: true},
		"definition_id": schema.Int64Attribute{Optional: true},
		"type":          schema.StringAttribute{Optional: true, Computed: true},
		"authorized":    schema.BoolAttribute{Required: true},
	}}
}

// MoveState accepts the state of a betterado_resource_authorization resource of this provider.
func (r *PipelineAuthorizationResource) MoveState(context.Context) []resource.StateMover {
	return []resource.StateMover{{
		SourceSchema: pipelineAuthorizationMoveSourceSchema(),
		StateMover:   pipelineAuthorizationMoveFromResourceAuthorization,
	}}
}

// pipelineAuthorizationMoveFromResourceAuthorization writes the state of
// betterado_pipeline_authorization from the state of a betterado_resource_authorization. A request
// for any other source is skipped. The mapping:
//
//	project_id, resource_id  -> the same
//	type                     -> the same, lower-cased (the old type accepted any case)
//	definition_id            -> pipeline_id (absent or 0: every pipeline of the project)
//	id                       -> <project_id>/<type>/<resource_id>[;pipeline_id=<n>]
//
// A state with authorized = false has no equivalent, as the new type exists only while the
// authorization does: it is refused.
func pipelineAuthorizationMoveFromResourceAuthorization(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	if req.SourceTypeName != pipelineAuthorizationMoveSourceType || !statemove.IsThisProvider(req.SourceProviderAddress) {
		return
	}
	fail := func(detail string) {
		resp.Diagnostics.AddError("Cannot move betterado_resource_authorization", detail)
	}
	if req.SourceSchemaVersion != pipelineAuthorizationMoveSourceSchemaVersion {
		fail(fmt.Sprintf("The state has schema version %d; only version %d was ever written by this provider.",
			req.SourceSchemaVersion, pipelineAuthorizationMoveSourceSchemaVersion))
		return
	}
	if req.SourceState == nil {
		fail("The state could not be read: it is not valid JSON of the shape this provider wrote.")
		return
	}

	var source pipelineAuthorizationMoveSource
	resp.Diagnostics.Append(req.SourceState.Get(ctx, &source)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, resourceID := source.ProjectID.ValueString(), source.ResourceID.ValueString()
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(resourceID) == "" {
		fail(fmt.Sprintf("The state has no project_id or no resource_id (project_id %q, resource_id %q).", projectID, resourceID))
		return
	}
	resourceType := strings.ToLower(strings.TrimSpace(source.Type.ValueString()))
	if resourceType == "" {
		// 2.0.2 set type to endpoint when the configuration did not, but a refresh answered by the
		// service without a type wrote an empty one. The type is not guessed.
		fail("The state's type is empty (2.0.2 defaults it to endpoint, but a refresh that the service answered without a type leaves it empty). " +
			"Move the resource only once the type is known: run `terraform state rm` on the old address, then " +
			"`terraform import betterado_pipeline_authorization.<name> '<project_id>/<type>/<resource_id>'` with the type of the resource " +
			"(endpoint, queue or variablegroup), as in the old configuration.")
		return
	}
	if !pipelineAuthorizationKnownType(resourceType) {
		fail(fmt.Sprintf("The state has type %q, which betterado_pipeline_authorization does not serve (valid: %s).", source.Type.ValueString(), pipelineAuthorizationTypesText))
		return
	}
	if source.Authorized.IsNull() || !source.Authorized.ValueBool() {
		fail("The state has authorized = false (or none): the resource is not authorized, and betterado_pipeline_authorization " +
			"exists only while an authorization does. Remove the resource from the configuration and from the state " +
			"(terraform state rm) instead of moving it.")
		return
	}

	model := pipelineAuthorizationFrameworkModel{
		ProjectID:         types.StringValue(projectID),
		PipelineProjectID: types.StringNull(),
		ResourceID:        types.StringValue(resourceID),
		Type:              types.StringValue(resourceType),
		PipelineID:        types.Int64Null(),
		AuthorizedBy:      types.StringNull(),
		AuthorizedOn:      types.StringNull(),
	}
	id := pipelineAuthorizationId{projectId: projectID, typ: resourceType, resourceId: resourceID}
	if !source.DefinitionID.IsNull() && !source.DefinitionID.IsUnknown() {
		definitionID := source.DefinitionID.ValueInt64()
		if definitionID < 0 {
			fail(fmt.Sprintf("The state has definition_id %d, which is not a pipeline id.", definitionID))
			return
		}
		if definitionID > 0 {
			pipelineID := int(definitionID)
			id.pipelineId = &pipelineID
			model.PipelineID = types.Int64Value(definitionID)
		}
	}
	model.ID = types.StringValue(id.id())

	resp.Diagnostics.Append(resp.TargetState.Set(ctx, &model)...)
}

// pipelineAuthorizationKnownType reports whether the pipelinepermissions route serves the type.
func pipelineAuthorizationKnownType(resourceType string) bool {
	for _, known := range pipelineAuthorizationTypes {
		if resourceType == known {
			return true
		}
	}
	return false
}
