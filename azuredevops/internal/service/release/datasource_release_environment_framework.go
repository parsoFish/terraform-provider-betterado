package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var _ datasource.DataSource = &releaseEnvironmentDataSource{}

// releaseEnvironmentDataSource is the data source for betterado_release_environment.
type releaseEnvironmentDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseEnvironmentDataSource returns the data source for betterado_release_environment.
func NewReleaseEnvironmentDataSource() datasource.DataSource {
	return &releaseEnvironmentDataSource{}
}

// releaseEnvironmentDeployStep is one deployment attempt of a release environment.
type releaseEnvironmentDeployStep struct {
	ID              types.Int64  `tfsdk:"id"`
	DeploymentID    types.Int64  `tfsdk:"deployment_id"`
	Attempt         types.Int64  `tfsdk:"attempt"`
	Status          types.String `tfsdk:"status"`
	OperationStatus types.String `tfsdk:"operation_status"`
	Reason          types.String `tfsdk:"reason"`
	HasStarted      types.Bool   `tfsdk:"has_started"`
	RequestedBy     types.String `tfsdk:"requested_by"`
	RequestedFor    types.String `tfsdk:"requested_for"`
	QueuedOn        types.String `tfsdk:"queued_on"`
	LastModifiedOn  types.String `tfsdk:"last_modified_on"`
}

type releaseEnvironmentDataModel struct {
	ID                      types.String                   `tfsdk:"id"`
	ProjectID               types.String                   `tfsdk:"project_id"`
	ReleaseID               types.Int64                    `tfsdk:"release_id"`
	EnvironmentID           types.Int64                    `tfsdk:"environment_id"`
	Name                    types.String                   `tfsdk:"name"`
	Status                  types.String                   `tfsdk:"status"`
	Rank                    types.Int64                    `tfsdk:"rank"`
	DefinitionEnvironmentID types.Int64                    `tfsdk:"definition_environment_id"`
	ReleaseName             types.String                   `tfsdk:"release_name"`
	ReleaseDefinitionID     types.Int64                    `tfsdk:"release_definition_id"`
	ReleaseDefinitionName   types.String                   `tfsdk:"release_definition_name"`
	TriggerReason           types.String                   `tfsdk:"trigger_reason"`
	Owner                   types.String                   `tfsdk:"owner"`
	CreatedOn               types.String                   `tfsdk:"created_on"`
	ModifiedOn              types.String                   `tfsdk:"modified_on"`
	ScheduledDeploymentTime types.String                   `tfsdk:"scheduled_deployment_time"`
	NextScheduledUTCTime    types.String                   `tfsdk:"next_scheduled_utc_time"`
	TimeToDeploy            types.Float64                  `tfsdk:"time_to_deploy"`
	DeploySteps             []releaseEnvironmentDeployStep `tfsdk:"deploy_steps"`
}

func (d *releaseEnvironmentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_environment"
}

func (d *releaseEnvironmentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	computedInt := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the state of one stage (environment) of a release from Azure DevOps. " +
			"A release and its stages are runtime state: Terraform cannot create them.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, Description: "A stable ID for this data source."},
			"project_id": schema.StringAttribute{Required: true, Description: "The ID of the project."},
			"release_id": schema.Int64Attribute{Required: true, Description: "The numeric ID of the release."},
			"environment_id": schema.Int64Attribute{
				Required:    true,
				Description: "The numeric ID of the stage in the release (not the ID of the stage in the release definition).",
			},
			"name":                      computedString("The name of the stage."),
			"status":                    computedString("The status of the stage, for example notStarted, inProgress, succeeded or rejected."),
			"rank":                      computedInt("The rank (order) of the stage."),
			"definition_environment_id": computedInt("The ID of the stage in the release definition."),
			"release_name":              computedString("The name of the release."),
			"release_definition_id":     computedInt("The ID of the release definition."),
			"release_definition_name":   computedString("The name of the release definition."),
			"trigger_reason":            computedString("Why the stage was triggered."),
			"owner":                     computedString("The display name of the owner of the stage."),
			"created_on":                computedString("When the stage was created (RFC 3339)."),
			"modified_on":               computedString("When the stage was last modified (RFC 3339)."),
			"scheduled_deployment_time": computedString("When the deployment of the stage is scheduled (RFC 3339)."),
			"next_scheduled_utc_time":   computedString("The next time the stage's schedule fires (RFC 3339)."),
			"time_to_deploy": schema.Float64Attribute{
				Computed:    true,
				Description: "The time the stage took to deploy, in minutes.",
			},
			"deploy_steps": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The deployment attempts of the stage.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               computedInt("The ID of the deployment step."),
						"deployment_id":    computedInt("The ID of the deployment."),
						"attempt":          computedInt("The attempt number."),
						"status":           computedString("The status of the attempt."),
						"operation_status": computedString("The operation status of the attempt."),
						"reason":           computedString("Why the attempt was started."),
						"has_started": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the attempt has started.",
						},
						"requested_by":     computedString("The display name of the identity that requested the attempt."),
						"requested_for":    computedString("The display name of the identity the attempt was requested for."),
						"queued_on":        computedString("When the attempt was queued (RFC 3339)."),
						"last_modified_on": computedString("When the attempt was last modified (RFC 3339)."),
					},
				},
			},
		},
	}
}

func (d *releaseEnvironmentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseTrackingConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseEnvironmentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		releaseTrackingNotConfigured(&resp.Diagnostics, "betterado_release_environment")
		return
	}
	var model releaseEnvironmentDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	environmentID := int(model.EnvironmentID.ValueInt64())
	environment, err := d.client.ReleaseClient.GetReleaseEnvironment(d.client.Ctx, releaseapi.GetReleaseEnvironmentArgs{
		Project:       &projectID,
		ReleaseId:     &releaseID,
		EnvironmentId: &environmentID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading environment %d of release %d (project: %s): %+v", environmentID, releaseID, projectID, err))
		return
	}
	if environment == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("the service returned no environment %d of release %d (project: %s)", environmentID, releaseID, projectID))
		return
	}

	flattenReleaseEnvironment(&model, environment)
	model.ID = types.StringValue(fmt.Sprintf("release-environment-%s-%d-%d", projectID, releaseID, environmentID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenReleaseEnvironment copies the service's environment into the model's computed attributes.
func flattenReleaseEnvironment(model *releaseEnvironmentDataModel, environment *releaseapi.ReleaseEnvironment) {
	model.Name = releaseTrackingString(environment.Name)
	model.Status = releaseTrackingEnum(environment.Status)
	model.Rank = releaseTrackingInt(environment.Rank)
	model.DefinitionEnvironmentID = releaseTrackingInt(environment.DefinitionEnvironmentId)
	model.ReleaseName = types.StringNull()
	if environment.Release != nil {
		model.ReleaseName = releaseTrackingString(environment.Release.Name)
	}
	model.ReleaseDefinitionID = types.Int64Null()
	model.ReleaseDefinitionName = types.StringNull()
	if environment.ReleaseDefinition != nil {
		model.ReleaseDefinitionID = releaseTrackingInt(environment.ReleaseDefinition.Id)
		model.ReleaseDefinitionName = releaseTrackingString(environment.ReleaseDefinition.Name)
	}
	model.TriggerReason = releaseTrackingString(environment.TriggerReason)
	model.Owner = releaseTrackingIdentity(environment.Owner)
	model.CreatedOn = releaseTrackingTime(environment.CreatedOn)
	model.ModifiedOn = releaseTrackingTime(environment.ModifiedOn)
	model.ScheduledDeploymentTime = releaseTrackingTime(environment.ScheduledDeploymentTime)
	model.NextScheduledUTCTime = releaseTrackingTime(environment.NextScheduledUtcTime)
	model.TimeToDeploy = types.Float64Null()
	if environment.TimeToDeploy != nil {
		model.TimeToDeploy = types.Float64Value(*environment.TimeToDeploy)
	}

	steps := make([]releaseEnvironmentDeployStep, 0)
	if environment.DeploySteps != nil {
		for _, step := range *environment.DeploySteps {
			hasStarted := types.BoolNull()
			if step.HasStarted != nil {
				hasStarted = types.BoolValue(*step.HasStarted)
			}
			steps = append(steps, releaseEnvironmentDeployStep{
				ID:              releaseTrackingInt(step.Id),
				DeploymentID:    releaseTrackingInt(step.DeploymentId),
				Attempt:         releaseTrackingInt(step.Attempt),
				Status:          releaseTrackingEnum(step.Status),
				OperationStatus: releaseTrackingEnum(step.OperationStatus),
				Reason:          releaseTrackingEnum(step.Reason),
				HasStarted:      hasStarted,
				RequestedBy:     releaseTrackingIdentity(step.RequestedBy),
				RequestedFor:    releaseTrackingIdentity(step.RequestedFor),
				QueuedOn:        releaseTrackingTime(step.QueuedOn),
				LastModifiedOn:  releaseTrackingTime(step.LastModifiedOn),
			})
		}
	}
	model.DeploySteps = steps
}
