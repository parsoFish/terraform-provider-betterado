package serviceendpoint

// resource_serviceendpoint_runpipeline_move_framework.go — the state mover that lets a `moved`
// block carry a betterado_serviceendpoint_azuredevops resource (removed before 3.0.0, deprecated
// in 2.0.2) to betterado_serviceendpoint_runpipeline.
//
// Both types manage the same service connection of type azdoapi. The old state holds everything
// the new one needs: org_url gives organization_name, the personal access token moves into the
// sensitive auth_personal block, and the rest is carried as it is. release_api_url has no
// attribute in the new type, which sends the release URL of the organization on every write.

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/statemove"
)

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

// seRunPipelineMoveState accepts the state of a betterado_serviceendpoint_azuredevops resource of this provider.
func seRunPipelineMoveState(context.Context) []resource.StateMover {
	return []resource.StateMover{{
		SourceSchema: seRunPipelineMoveSourceSchema(),
		StateMover:   seRunPipelineMoveFromAzureDevOps,
	}}
}

// seRunPipelineMoveFromAzureDevOps writes the state of betterado_serviceendpoint_runpipeline from
// the state of a betterado_serviceendpoint_azuredevops. A request for any other source is skipped.
// The mapping:
//
//	id (canonical lower-case UUID), project_id, service_endpoint_name, description, authorization -> the same
//	org_url                -> organization_name (derived as the read derives it; the legacy
//	                          https://<organization>.visualstudio.com form is accepted, with a warning)
//	personal_access_token  -> auth_personal { personal_access_token }, sensitive in the target
//	release_api_url        -> dropped; a value other than the one the target sends is a warning
//
// A diagnostic never carries a value of the old state, the token and the URLs included.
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

	// The values of the old state are free text and may hold credentials: a diagnostic names the
	// attribute and the form expected, never the value.
	endpointID, err := uuid.Parse(source.ID.ValueString())
	if err != nil {
		fail("The state's id is not a UUID.")
		return
	}
	if _, err := uuid.Parse(source.ProjectID.ValueString()); err != nil {
		fail("The state's project_id is not a UUID.")
		return
	}
	if strings.TrimSpace(source.ServiceEndpointName.ValueString()) == "" {
		fail("The state has no service_endpoint_name.")
		return
	}
	orgURL := source.OrgURL.ValueString()
	organization := seRunPipelineOrganizationFromURL(&orgURL)
	if organization == "" {
		fail("The organization name cannot be derived from the state's org_url: it must be https://dev.azure.com/<organization> or https://<organization>.visualstudio.com.")
		return
	}
	if !strings.EqualFold(strings.TrimRight(strings.TrimSpace(orgURL), "/"), seRunPipelineServiceURL(organization)) {
		resp.Diagnostics.AddWarning(
			"org_url is written in the dev.azure.com form",
			fmt.Sprintf("The state's org_url is not in the %s form. betterado_serviceendpoint_runpipeline has no org_url: it takes organization_name (%s) "+
				"and sends %s on every write, so the next change of the endpoint rewrites the URL the service holds.",
				seRunPipelineServiceURL("<organization>"), organization, seRunPipelineServiceURL(organization)),
		)
	}
	if !strings.EqualFold(strings.TrimRight(strings.TrimSpace(source.ReleaseAPIURL.ValueString()), "/"), seRunPipelineReleaseURL(organization)) {
		resp.Diagnostics.AddWarning(
			"release_api_url is not carried over",
			fmt.Sprintf("betterado_serviceendpoint_runpipeline has no release_api_url: it sends %s on every write. The state's release_api_url differs, "+
				"and the service keeps it until the next change of the endpoint rewrites it.", seRunPipelineReleaseURL(organization)),
		)
	}

	spec := serviceEndpointRunPipelineSpec()
	patType := spec.resourceAttrTypes()["auth_personal"].(types.SetType).ElemType
	patElems := []attr.Value{}
	if !source.PersonalAccessToken.IsNull() && !source.PersonalAccessToken.IsUnknown() {
		patElems = append(patElems, types.ObjectValueMust(patType.(types.ObjectType).AttrTypes,
			map[string]attr.Value{"personal_access_token": source.PersonalAccessToken}))
	}
	target := endpointValues{
		attrEndpointID:      types.StringValue(endpointID.String()),
		attrEndpointProj:    source.ProjectID,
		attrEndpointName:    source.ServiceEndpointName,
		attrEndpointDesc:    source.Description,
		"organization_name": types.StringValue(organization),
		attrEndpointAuth:    source.Authorization,
		"auth_personal":     types.SetValueMust(patType, patElems),
	}
	resp.Diagnostics.Append(storeEndpointValues(ctx, &resp.TargetState, spec.resourceAttrTypes(), target)...)
}
