package serviceendpoint

// resource_serviceendpoint_runpipeline_move_framework.go — the state mover that lets a `moved`
// block carry a betterado_serviceendpoint_azuredevops resource (removed before 3.0.0, deprecated
// in 2.0.2) to betterado_serviceendpoint_runpipeline.
//
// Both types manage the same service connection of type azdoapi. The old state holds everything
// the new one needs: org_url gives organization_name, the personal access token moves into the
// sensitive auth_personal block, and the rest is carried as it is. release_api_url has no
// attribute in the new type, which sends https://vsrm.dev.azure.com/<organization> on every write.

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/statemove"
)

var _ resource.ResourceWithMoveState = (*ServiceEndpointRunPipelineResource)(nil)

const (
	// seRunPipelineMoveSourceType is the removed type this resource takes over.
	seRunPipelineMoveSourceType = "betterado_serviceendpoint_azuredevops"
	// seRunPipelineMoveSourceSchemaVersion is the schema version the removed type had: it never set one.
	seRunPipelineMoveSourceSchemaVersion = 0
)

// seRunPipelineMoveSource is a betterado_serviceendpoint_azuredevops state as 2.0.2 wrote it.
type seRunPipelineMoveSource struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	OrgURL              types.String `tfsdk:"org_url"`
	ReleaseAPIURL       types.String `tfsdk:"release_api_url"`
	PersonalAccessToken types.String `tfsdk:"personal_access_token"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func seRunPipelineMoveSourceSchema() *schema.Schema {
	return &schema.Schema{Attributes: map[string]schema.Attribute{
		"id":                    schema.StringAttribute{Computed: true},
		"project_id":            schema.StringAttribute{Required: true},
		"service_endpoint_name": schema.StringAttribute{Required: true},
		"description":           schema.StringAttribute{Optional: true, Computed: true},
		"org_url":               schema.StringAttribute{Required: true},
		"release_api_url":       schema.StringAttribute{Required: true},
		"personal_access_token": schema.StringAttribute{Required: true, Sensitive: true},
		"authorization":         schema.MapAttribute{Computed: true, ElementType: types.StringType},
	}}
}

// MoveState accepts the state of a betterado_serviceendpoint_azuredevops resource of this provider.
func (r *ServiceEndpointRunPipelineResource) MoveState(context.Context) []resource.StateMover {
	return []resource.StateMover{{
		SourceSchema: seRunPipelineMoveSourceSchema(),
		StateMover:   seRunPipelineMoveFromAzureDevOps,
	}}
}

// seRunPipelineMoveFromAzureDevOps writes the state of betterado_serviceendpoint_runpipeline from
// the state of a betterado_serviceendpoint_azuredevops. A request for any other source is skipped.
// The mapping:
//
//	id, project_id, service_endpoint_name, description, authorization -> the same
//	org_url                -> organization_name (the path of the URL, as the read derives it)
//	personal_access_token  -> auth_personal { personal_access_token }, sensitive in the target
//	release_api_url        -> dropped; a value other than the one the target sends is a warning
//
// A diagnostic never carries the token.
func seRunPipelineMoveFromAzureDevOps(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	if req.SourceTypeName != seRunPipelineMoveSourceType || !statemove.IsThisProvider(req.SourceProviderAddress) {
		return
	}
	fail := func(detail string) {
		resp.Diagnostics.AddError("Cannot move betterado_serviceendpoint_azuredevops", detail)
	}
	if req.SourceSchemaVersion != seRunPipelineMoveSourceSchemaVersion {
		fail(fmt.Sprintf("The state has schema version %d; only version %d was ever written by this provider.",
			req.SourceSchemaVersion, seRunPipelineMoveSourceSchemaVersion))
		return
	}
	if req.SourceState == nil {
		fail("The state could not be read: it is not valid JSON of the shape this provider wrote.")
		return
	}

	var source seRunPipelineMoveSource
	resp.Diagnostics.Append(req.SourceState.Get(ctx, &source)...)
	if resp.Diagnostics.HasError() {
		return
	}

	for name, value := range map[string]types.String{"id": source.ID, "project_id": source.ProjectID} {
		if _, err := uuid.Parse(value.ValueString()); err != nil {
			fail(fmt.Sprintf("The state has %s %q, which is not a UUID.", name, value.ValueString()))
			return
		}
	}
	if strings.TrimSpace(source.ServiceEndpointName.ValueString()) == "" {
		fail("The state has no service_endpoint_name.")
		return
	}
	orgURL := source.OrgURL.ValueString()
	organization := seRunPipelineOrganizationFromURL(&orgURL)
	if organization == "" {
		fail(fmt.Sprintf("The organization name cannot be derived from org_url %q: it must be https://dev.azure.com/<organization>.", orgURL))
		return
	}
	if want := "https://vsrm.dev.azure.com/" + organization; !strings.EqualFold(strings.TrimRight(source.ReleaseAPIURL.ValueString(), "/"), want) {
		resp.Diagnostics.AddWarning(
			"release_api_url is not carried over",
			fmt.Sprintf("betterado_serviceendpoint_runpipeline has no release_api_url: it sends %s on every write. The state has %q, "+
				"which the service keeps until the next change of the endpoint rewrites it.", want, source.ReleaseAPIURL.ValueString()),
		)
	}

	model := serviceEndpointRunPipelineModel{
		ID:                  source.ID,
		ProjectID:           source.ProjectID,
		ServiceEndpointName: source.ServiceEndpointName,
		Description:         source.Description,
		OrganizationName:    types.StringValue(organization),
		Authorization:       source.Authorization,
		AuthPersonal:        []seRunPipelinePATModel{},
	}
	if !source.PersonalAccessToken.IsNull() && !source.PersonalAccessToken.IsUnknown() {
		model.AuthPersonal = append(model.AuthPersonal, seRunPipelinePATModel{PAT: source.PersonalAccessToken})
	}
	resp.Diagnostics.Append(resp.TargetState.Set(ctx, &model)...)
}
