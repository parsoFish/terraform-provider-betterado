package release

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// releaseDeploymentsMaxPages bounds the continuation loop of the deployments listing, so a service that
// keeps answering with a continuation token cannot hold a plan forever.
const releaseDeploymentsMaxPages = 100

var _ datasource.DataSource = &releaseDeploymentsDataSource{}

// releaseDeploymentsDataSource is the data source for betterado_release_deployments.
type releaseDeploymentsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDeploymentsDataSource returns the data source for betterado_release_deployments.
func NewReleaseDeploymentsDataSource() datasource.DataSource {
	return &releaseDeploymentsDataSource{}
}

// releaseDeploymentItem is one element of the deployments list.
type releaseDeploymentItem struct {
	ID                      types.Int64  `tfsdk:"id"`
	Attempt                 types.Int64  `tfsdk:"attempt"`
	ReleaseID               types.Int64  `tfsdk:"release_id"`
	ReleaseName             types.String `tfsdk:"release_name"`
	ReleaseDefinitionID     types.Int64  `tfsdk:"release_definition_id"`
	ReleaseDefinitionName   types.String `tfsdk:"release_definition_name"`
	DefinitionEnvironmentID types.Int64  `tfsdk:"definition_environment_id"`
	ReleaseEnvironmentID    types.Int64  `tfsdk:"release_environment_id"`
	ReleaseEnvironmentName  types.String `tfsdk:"release_environment_name"`
	DeploymentStatus        types.String `tfsdk:"deployment_status"`
	OperationStatus         types.String `tfsdk:"operation_status"`
	Reason                  types.String `tfsdk:"reason"`
	RequestedBy             types.String `tfsdk:"requested_by"`
	RequestedFor            types.String `tfsdk:"requested_for"`
	QueuedOn                types.String `tfsdk:"queued_on"`
	StartedOn               types.String `tfsdk:"started_on"`
	CompletedOn             types.String `tfsdk:"completed_on"`
	LastModifiedOn          types.String `tfsdk:"last_modified_on"`
	ScheduledDeploymentTime types.String `tfsdk:"scheduled_deployment_time"`
}

type releaseDeploymentsDataModel struct {
	ID                      types.String            `tfsdk:"id"`
	ProjectID               types.String            `tfsdk:"project_id"`
	ReleaseDefinitionID     types.Int64             `tfsdk:"release_definition_id"`
	DefinitionEnvironmentID types.Int64             `tfsdk:"definition_environment_id"`
	CreatedBy               types.String            `tfsdk:"created_by"`
	CreatedFor              types.String            `tfsdk:"created_for"`
	DeploymentStatus        types.String            `tfsdk:"deployment_status"`
	OperationStatus         types.String            `tfsdk:"operation_status"`
	LatestAttemptsOnly      types.Bool              `tfsdk:"latest_attempts_only"`
	QueryOrder              types.String            `tfsdk:"query_order"`
	SourceBranch            types.String            `tfsdk:"source_branch"`
	Top                     types.Int64             `tfsdk:"top"`
	Deployments             []releaseDeploymentItem `tfsdk:"deployments"`
}

// releaseDeploymentStatuses and releaseDeploymentOperationStatuses are the values the service accepts as filters.
var (
	releaseDeploymentStatuses = []string{
		string(releaseapi.DeploymentStatusValues.Undefined),
		string(releaseapi.DeploymentStatusValues.NotDeployed),
		string(releaseapi.DeploymentStatusValues.InProgress),
		string(releaseapi.DeploymentStatusValues.Succeeded),
		string(releaseapi.DeploymentStatusValues.PartiallySucceeded),
		string(releaseapi.DeploymentStatusValues.Failed),
		string(releaseapi.DeploymentStatusValues.All),
	}
	releaseDeploymentOperationStatuses = []string{
		string(releaseapi.DeploymentOperationStatusValues.Undefined),
		string(releaseapi.DeploymentOperationStatusValues.Queued),
		string(releaseapi.DeploymentOperationStatusValues.Scheduled),
		string(releaseapi.DeploymentOperationStatusValues.Pending),
		string(releaseapi.DeploymentOperationStatusValues.Approved),
		string(releaseapi.DeploymentOperationStatusValues.Rejected),
		string(releaseapi.DeploymentOperationStatusValues.Deferred),
		string(releaseapi.DeploymentOperationStatusValues.QueuedForAgent),
		string(releaseapi.DeploymentOperationStatusValues.PhaseInProgress),
		string(releaseapi.DeploymentOperationStatusValues.PhaseSucceeded),
		string(releaseapi.DeploymentOperationStatusValues.PhasePartiallySucceeded),
		string(releaseapi.DeploymentOperationStatusValues.PhaseFailed),
		string(releaseapi.DeploymentOperationStatusValues.Canceled),
		string(releaseapi.DeploymentOperationStatusValues.PhaseCanceled),
		string(releaseapi.DeploymentOperationStatusValues.ManualInterventionPending),
		string(releaseapi.DeploymentOperationStatusValues.QueuedForPipeline),
		string(releaseapi.DeploymentOperationStatusValues.Cancelling),
		string(releaseapi.DeploymentOperationStatusValues.EvaluatingGates),
		string(releaseapi.DeploymentOperationStatusValues.GateFailed),
		string(releaseapi.DeploymentOperationStatusValues.All),
	}
	releaseDeploymentQueryOrders = []string{
		string(releaseapi.ReleaseQueryOrderValues.Ascending),
		string(releaseapi.ReleaseQueryOrderValues.Descending),
	}
)

func (d *releaseDeploymentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_deployments"
}

func (d *releaseDeploymentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	computedInt := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: description}
	}
	oneOf := func(values []string) []validator.String { return []validator.String{stringvalidator.OneOf(values...)} }

	resp.Schema = schema.Schema{
		Description: "Lists the deployments (the deployment history) of the releases of a project from Azure DevOps, " +
			"optionally filtered. A deployment is runtime state: Terraform cannot create one.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A stable ID for this data source."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"release_definition_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only deployments of releases of this release definition.",
			},
			"definition_environment_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only deployments to this stage of the release definition (the stage's ID in the definition).",
			},
			"created_by": schema.StringAttribute{
				Optional:    true,
				Description: "Only deployments of releases created by this identity (display name, unique name or ID).",
			},
			"created_for": schema.StringAttribute{
				Optional:    true,
				Description: "Only deployments requested for this identity (display name, unique name or ID).",
			},
			"deployment_status": schema.StringAttribute{
				Optional:    true,
				Description: "Only deployments with this status: " + joinReleaseTrackingValues(releaseDeploymentStatuses) + ".",
				Validators:  oneOf(releaseDeploymentStatuses),
			},
			"operation_status": schema.StringAttribute{
				Optional:    true,
				Description: "Only deployments with this operation status: " + joinReleaseTrackingValues(releaseDeploymentOperationStatuses) + ".",
				Validators:  oneOf(releaseDeploymentOperationStatuses),
			},
			"latest_attempts_only": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to list only the latest attempt of each deployment.",
			},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "The order of the list by deployment time: " + joinReleaseTrackingValues(releaseDeploymentQueryOrders) + ".",
				Validators:  oneOf(releaseDeploymentQueryOrders),
			},
			"source_branch": schema.StringAttribute{
				Optional:    true,
				Description: "Only deployments of releases built from this source branch.",
			},
			"top": schema.Int64Attribute{
				Optional: true,
				Description: "The most deployments to list. When unset, every deployment that matches is listed " +
					"(the data source follows the service's continuation tokens).",
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"deployments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The deployments, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                        computedInt("The ID of the deployment."),
						"attempt":                   computedInt("The deployment attempt number."),
						"release_id":                computedInt("The ID of the release."),
						"release_name":              computedString("The name of the release."),
						"release_definition_id":     computedInt("The ID of the release definition."),
						"release_definition_name":   computedString("The name of the release definition."),
						"definition_environment_id": computedInt("The ID of the stage in the release definition."),
						"release_environment_id":    computedInt("The ID of the stage in the release."),
						"release_environment_name":  computedString("The name of the stage."),
						"deployment_status":         computedString("The status of the deployment."),
						"operation_status":          computedString("The operation status of the deployment."),
						"reason":                    computedString("Why the deployment was started."),
						"requested_by":              computedString("The display name of the identity that requested the deployment."),
						"requested_for":             computedString("The display name of the identity the deployment was requested for."),
						"queued_on":                 computedString("When the deployment was queued (RFC 3339)."),
						"started_on":                computedString("When the deployment started (RFC 3339)."),
						"completed_on":              computedString("When the deployment completed (RFC 3339)."),
						"last_modified_on":          computedString("When the deployment was last modified (RFC 3339)."),
						"scheduled_deployment_time": computedString("When the deployment is scheduled (RFC 3339)."),
					},
				},
			},
		},
	}
}

func (d *releaseDeploymentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseTrackingConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseDeploymentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		releaseTrackingNotConfigured(&resp.Diagnostics, "betterado_release_deployments")
		return
	}
	var model releaseDeploymentsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	args := releaseDeploymentsArgs(&model)
	items := make([]releaseDeploymentItem, 0)
	for page := 0; ; page++ {
		if page == releaseDeploymentsMaxPages {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing deployments (project: %s): the service still had more after %d pages; narrow the listing with a filter or set top", projectID, releaseDeploymentsMaxPages))
			return
		}
		result, err := d.client.ReleaseClient.GetDeployments(d.client.Ctx, args)
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing deployments (project: %s): %+v", projectID, err))
			return
		}
		if result == nil {
			break
		}
		for i := range result.Value {
			items = append(items, flattenReleaseDeployment(&result.Value[i]))
		}
		if !model.Top.IsNull() || result.ContinuationToken == "" {
			break
		}
		next, err := strconv.Atoi(result.ContinuationToken)
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing deployments (project: %s): the continuation token %q is not a number", projectID, result.ContinuationToken))
			return
		}
		args.ContinuationToken = &next
	}

	model.Deployments = items
	model.ID = types.StringValue("release-deployments-" + projectID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// releaseDeploymentsArgs maps the configured filters to the SDK's arguments; an unset filter is left out.
func releaseDeploymentsArgs(model *releaseDeploymentsDataModel) releaseapi.GetDeploymentsArgs {
	projectID := model.ProjectID.ValueString()
	args := releaseapi.GetDeploymentsArgs{Project: &projectID}
	if !model.ReleaseDefinitionID.IsNull() {
		v := int(model.ReleaseDefinitionID.ValueInt64())
		args.DefinitionId = &v
	}
	if !model.DefinitionEnvironmentID.IsNull() {
		v := int(model.DefinitionEnvironmentID.ValueInt64())
		args.DefinitionEnvironmentId = &v
	}
	if !model.CreatedBy.IsNull() {
		v := model.CreatedBy.ValueString()
		args.CreatedBy = &v
	}
	if !model.CreatedFor.IsNull() {
		v := model.CreatedFor.ValueString()
		args.CreatedFor = &v
	}
	if !model.DeploymentStatus.IsNull() {
		v := releaseapi.DeploymentStatus(model.DeploymentStatus.ValueString())
		args.DeploymentStatus = &v
	}
	if !model.OperationStatus.IsNull() {
		v := releaseapi.DeploymentOperationStatus(model.OperationStatus.ValueString())
		args.OperationStatus = &v
	}
	if !model.LatestAttemptsOnly.IsNull() {
		v := model.LatestAttemptsOnly.ValueBool()
		args.LatestAttemptsOnly = &v
	}
	if !model.QueryOrder.IsNull() {
		v := releaseapi.ReleaseQueryOrder(model.QueryOrder.ValueString())
		args.QueryOrder = &v
	}
	if !model.SourceBranch.IsNull() {
		v := model.SourceBranch.ValueString()
		args.SourceBranch = &v
	}
	if !model.Top.IsNull() {
		v := int(model.Top.ValueInt64())
		args.Top = &v
	}
	return args
}

func flattenReleaseDeployment(deployment *releaseapi.Deployment) releaseDeploymentItem {
	item := releaseDeploymentItem{
		ID:                      releaseTrackingInt(deployment.Id),
		Attempt:                 releaseTrackingInt(deployment.Attempt),
		ReleaseID:               types.Int64Null(),
		ReleaseName:             types.StringNull(),
		ReleaseDefinitionID:     types.Int64Null(),
		ReleaseDefinitionName:   types.StringNull(),
		DefinitionEnvironmentID: releaseTrackingInt(deployment.DefinitionEnvironmentId),
		ReleaseEnvironmentID:    types.Int64Null(),
		ReleaseEnvironmentName:  types.StringNull(),
		DeploymentStatus:        releaseTrackingEnum(deployment.DeploymentStatus),
		OperationStatus:         releaseTrackingEnum(deployment.OperationStatus),
		Reason:                  releaseTrackingEnum(deployment.Reason),
		RequestedBy:             releaseTrackingIdentity(deployment.RequestedBy),
		RequestedFor:            releaseTrackingIdentity(deployment.RequestedFor),
		QueuedOn:                releaseTrackingTime(deployment.QueuedOn),
		StartedOn:               releaseTrackingTime(deployment.StartedOn),
		CompletedOn:             releaseTrackingTime(deployment.CompletedOn),
		LastModifiedOn:          releaseTrackingTime(deployment.LastModifiedOn),
		ScheduledDeploymentTime: releaseTrackingTime(deployment.ScheduledDeploymentTime),
	}
	if deployment.Release != nil {
		item.ReleaseID = releaseTrackingInt(deployment.Release.Id)
		item.ReleaseName = releaseTrackingString(deployment.Release.Name)
	}
	if deployment.ReleaseDefinition != nil {
		item.ReleaseDefinitionID = releaseTrackingInt(deployment.ReleaseDefinition.Id)
		item.ReleaseDefinitionName = releaseTrackingString(deployment.ReleaseDefinition.Name)
	}
	if deployment.ReleaseEnvironment != nil {
		item.ReleaseEnvironmentID = releaseTrackingInt(deployment.ReleaseEnvironment.Id)
		item.ReleaseEnvironmentName = releaseTrackingString(deployment.ReleaseEnvironment.Name)
	}
	return item
}
