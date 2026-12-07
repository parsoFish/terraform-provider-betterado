package release

import (
	"context"
	"fmt"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &releaseManualInterventionDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseManualInterventionDataSource{}
)

// releaseManualInterventionDataSource is the data source betterado_release_manual_intervention: one
// manual intervention of a release.
type releaseManualInterventionDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseManualInterventionDataSource returns a new framework data source for
// betterado_release_manual_intervention.
func NewReleaseManualInterventionDataSource() datasource.DataSource {
	return &releaseManualInterventionDataSource{}
}

type releaseManualInterventionDataModel struct {
	ID                     types.String `tfsdk:"id"`
	ProjectID              types.String `tfsdk:"project_id"`
	ReleaseID              types.Int64  `tfsdk:"release_id"`
	ManualInterventionID   types.Int64  `tfsdk:"manual_intervention_id"`
	Name                   types.String `tfsdk:"name"`
	Status                 types.String `tfsdk:"status"`
	Instructions           types.String `tfsdk:"instructions"`
	Comments               types.String `tfsdk:"comments"`
	Approver               types.String `tfsdk:"approver"`
	CreatedOn              types.String `tfsdk:"created_on"`
	ModifiedOn             types.String `tfsdk:"modified_on"`
	TaskInstanceID         types.String `tfsdk:"task_instance_id"`
	ReleaseDefinitionID    types.Int64  `tfsdk:"release_definition_id"`
	ReleaseDefinitionName  types.String `tfsdk:"release_definition_name"`
	ReleaseEnvironmentID   types.Int64  `tfsdk:"release_environment_id"`
	ReleaseEnvironmentName types.String `tfsdk:"release_environment_name"`
}

func (d *releaseManualInterventionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_manual_intervention"
}

func (d *releaseManualInterventionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := releaseManualInterventionComputedAttributes()
	maps.Copy(attributes, map[string]schema.Attribute{
		"id":                     releaseRuntimeIDAttribute(),
		"project_id":             releaseRuntimeProjectIDAttribute(),
		"release_id":             releaseRuntimeRequiredIDAttribute("The numeric ID of the release."),
		"manual_intervention_id": releaseRuntimeRequiredIDAttribute("The numeric ID of the manual intervention."),
	})
	resp.Schema = schema.Schema{
		Description: "Reads one manual intervention of a release from Azure DevOps.",
		Attributes:  attributes,
	}
}

func (d *releaseManualInterventionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseRuntimeConfigure(req.ProviderData, &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *releaseManualInterventionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_manual_intervention data source Read: provider client not configured")
		return
	}

	var model releaseManualInterventionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	interventionID := int(model.ManualInterventionID.ValueInt64())
	intervention, err := d.client.ReleaseClient.GetManualIntervention(ctx, releaseapi.GetManualInterventionArgs{
		Project:              &projectID,
		ReleaseId:            &releaseID,
		ManualInterventionId: &interventionID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading manual intervention %d of release %d (project: %s): %+v", interventionID, releaseID, projectID, err))
		return
	}
	if intervention == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("manual intervention %d of release %d (project: %s) was not returned", interventionID, releaseID, projectID))
		return
	}

	flat := releaseManualInterventionFlatten(*intervention)
	model.ID = types.StringValue(fmt.Sprintf("release-manual-intervention-%s-%d-%d", projectID, releaseID, interventionID))
	model.Name = flat.Name
	model.Status = flat.Status
	model.Instructions = flat.Instructions
	model.Comments = flat.Comments
	model.Approver = flat.Approver
	model.CreatedOn = flat.CreatedOn
	model.ModifiedOn = flat.ModifiedOn
	model.TaskInstanceID = flat.TaskInstanceID
	model.ReleaseDefinitionID = flat.ReleaseDefinitionID
	model.ReleaseDefinitionName = flat.ReleaseDefinitionName
	model.ReleaseEnvironmentID = flat.ReleaseEnvironmentID
	model.ReleaseEnvironmentName = flat.ReleaseEnvironmentName
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
