package taskagent

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = &TaskGroupDataSource{}
	_ datasource.DataSourceWithConfigValidators = &TaskGroupDataSource{}
)

// TaskGroupDataSource is the terraform-plugin-framework data source for
// betterado_task_group.
type TaskGroupDataSource struct {
	client *client.AggregatedClient
}

// NewTaskGroupDataSource returns a new framework data source for betterado_task_group.
func NewTaskGroupDataSource() datasource.DataSource {
	return &TaskGroupDataSource{}
}

// taskGroupDataModel is the tfsdk model for the data source.
// It reuses the nested models already defined in resource_task_group_framework.go
// (versionModel, inputModel, taskStepModel).
type taskGroupDataModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Name               types.String `tfsdk:"name"`
	FriendlyName       types.String `tfsdk:"friendly_name"`
	Description        types.String `tfsdk:"description"`
	Category           types.String `tfsdk:"category"`
	Author             types.String `tfsdk:"author"`
	IconURL            types.String `tfsdk:"icon_url"`
	InstanceNameFormat types.String `tfsdk:"instance_name_format"`
	RunsOn             types.List   `tfsdk:"runs_on"`
	Revision           types.Int64  `tfsdk:"revision"`
	DefinitionType     types.String `tfsdk:"definition_type"`
	Version            types.List   `tfsdk:"version"`
	Input              types.List   `tfsdk:"input"`
	Task               types.List   `tfsdk:"task"`

	Comment                types.String `tfsdk:"comment"`
	CreatedBy              types.String `tfsdk:"created_by"`
	CreatedOn              types.String `tfsdk:"created_on"`
	ModifiedBy             types.String `tfsdk:"modified_by"`
	ModifiedOn             types.String `tfsdk:"modified_on"`
	Deleted                types.Bool   `tfsdk:"deleted"`
	Deprecated             types.Bool   `tfsdk:"deprecated"`
	Disabled               types.Bool   `tfsdk:"disabled"`
	ContentsUploaded       types.Bool   `tfsdk:"contents_uploaded"`
	ContributionIdentifier types.String `tfsdk:"contribution_identifier"`
	ContributionVersion    types.String `tfsdk:"contribution_version"`
	HelpMarkdown           types.String `tfsdk:"help_markdown"`
	HelpURL                types.String `tfsdk:"help_url"`
	HostType               types.String `tfsdk:"host_type"`
	MinimumAgentVersion    types.String `tfsdk:"minimum_agent_version"`
	AgentExecution         types.String `tfsdk:"agent_execution"`
	Execution              types.String `tfsdk:"execution"`
	Demands                types.String `tfsdk:"demands"`
	Groups                 types.String `tfsdk:"groups"`
	DataSourceBindings     types.String `tfsdk:"data_source_bindings"`
	OutputVariables        types.String `tfsdk:"output_variables"`
	Owner                  types.String `tfsdk:"owner"`
	PackageLocation        types.String `tfsdk:"package_location"`
	PackageType            types.String `tfsdk:"package_type"`
	ParentDefinitionID     types.String `tfsdk:"parent_definition_id"`
	PostJobExecution       types.String `tfsdk:"post_job_execution"`
	PreJobExecution        types.String `tfsdk:"pre_job_execution"`
	Preview                types.Bool   `tfsdk:"preview"`
	ReleaseNotes           types.String `tfsdk:"release_notes"`
	Restrictions           types.String `tfsdk:"restrictions"`
	Satisfies              types.List   `tfsdk:"satisfies"`
	ServerOwned            types.Bool   `tfsdk:"server_owned"`
	ShowEnvironmentVars    types.Bool   `tfsdk:"show_environment_variables"`
	SourceDefinitions      types.String `tfsdk:"source_definitions"`
	SourceLocation         types.String `tfsdk:"source_location"`
	Visibility             types.List   `tfsdk:"visibility"`
}

// ConfigValidators requires exactly one of id and name: they are two ways to name one task group.
func (d *TaskGroupDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *TaskGroupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_group"
}

func (d *TaskGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a task group from an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID (UUID) of the task group. Set either id or name.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the task group belongs to.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the task group. Set either id or name; a name is looked up among the project's task groups, drafts excluded.",
				Validators:  []validator.String{taskGroupNotBlank()},
			},
			"friendly_name": schema.StringAttribute{
				Computed:    true,
				Description: "The friendly name of the task group.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the task group.",
			},
			"category": schema.StringAttribute{
				Computed:    true,
				Description: "The category of the task group.",
			},
			"author": schema.StringAttribute{
				Computed:    true,
				Description: "The author of the task group.",
			},
			"icon_url": schema.StringAttribute{
				Computed:    true,
				Description: "The icon URL of the task group.",
			},
			"instance_name_format": schema.StringAttribute{
				Computed:    true,
				Description: "The instance name format of the task group.",
			},
			"runs_on": schema.ListAttribute{
				ElementType: types.StringType,
				Computed:    true,
				Description: "The list of agent specifications on which the task group runs.",
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision number of the task group.",
			},
			"definition_type": schema.StringAttribute{
				Computed:    true,
				Description: "The definition type of the task group.",
			},
			"version": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The version of the task group.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"major":   schema.Int64Attribute{Computed: true},
						"minor":   schema.Int64Attribute{Computed: true},
						"patch":   schema.Int64Attribute{Computed: true},
						"is_test": schema.BoolAttribute{Computed: true},
					},
				},
			},
			"input": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The list of inputs for the task group.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":          schema.StringAttribute{Computed: true},
						"label":         schema.StringAttribute{Computed: true},
						"type":          schema.StringAttribute{Computed: true},
						"default_value": schema.StringAttribute{Computed: true},
						"required":      schema.BoolAttribute{Computed: true},
						"help_markdown": schema.StringAttribute{Computed: true},
						"group_name":    schema.StringAttribute{Computed: true},
						"options": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
						},
						"visible_rule": schema.StringAttribute{Computed: true},
						"properties": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
						},
						"aliases": schema.ListAttribute{
							ElementType: types.StringType,
							Computed:    true,
						},
						"validation": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The validation rule for the input value, null when none is set.",
							Attributes: map[string]schema.Attribute{
								"expression": schema.StringAttribute{Computed: true},
								"message":    schema.StringAttribute{Computed: true},
							},
						},
					},
				},
			},
			"comment": schema.StringAttribute{
				Computed:    true,
				Description: "The comment recorded with the latest revision of the task group; empty when none was recorded.",
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the task group.",
			},
			"created_on": schema.StringAttribute{
				Computed:    true,
				Description: "The RFC 3339 timestamp at which the task group was created.",
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the task group.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "The RFC 3339 timestamp at which the task group was last modified.",
			},
			"deleted": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service marks the task group as soft-deleted.",
			},
			"deprecated": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the task group is flagged as deprecated.",
			},
			"disabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the task group is flagged as disabled.",
			},
			"contents_uploaded": schema.BoolAttribute{
				Computed:    true,
				Description: "The service's contents-uploaded flag; false when the service omits it.",
			},
			"contribution_identifier": schema.StringAttribute{
				Computed:    true,
				Description: "The contribution identifier; empty when the service omits it.",
			},
			"contribution_version": schema.StringAttribute{
				Computed:    true,
				Description: "The contribution version; empty when the service omits it.",
			},
			"help_markdown": schema.StringAttribute{
				Computed:    true,
				Description: "The help text of the task group in markdown; empty when the service omits it.",
			},
			"help_url": schema.StringAttribute{
				Computed:    true,
				Description: "The help URL of the task group; empty when the service omits it.",
			},
			"host_type": schema.StringAttribute{
				Computed:    true,
				Description: "The host type of the task group; empty when the service omits it.",
			},
			"minimum_agent_version": schema.StringAttribute{
				Computed:    true,
				Description: "The minimum agent version the task group needs; empty when the service omits it.",
			},
			"agent_execution": schema.StringAttribute{
				Computed:    true,
				Description: "The agent execution block as a JSON document; empty when the service omits it.",
			},
			"execution": schema.StringAttribute{
				Computed:    true,
				Description: "The execution block as a JSON document; empty when the service omits it.",
			},
			"demands": schema.StringAttribute{
				Computed:    true,
				Description: "The agent demands the service derived from the tasks as a JSON document; empty when the service omits it.",
			},
			"groups": schema.StringAttribute{
				Computed:    true,
				Description: "The input groups as a JSON document; empty when the service omits it.",
			},
			"data_source_bindings": schema.StringAttribute{
				Computed:    true,
				Description: "The data source bindings as a JSON document; empty when the service omits it.",
			},
			"output_variables": schema.StringAttribute{
				Computed:    true,
				Description: "The output variables of the task group as a JSON document; empty when the service omits it.",
			},
			"owner": schema.StringAttribute{
				Computed:    true,
				Description: "The owner of the task group; empty when the service omits it.",
			},
			"package_location": schema.StringAttribute{
				Computed:    true,
				Description: "The package location of the task group; empty when the service omits it.",
			},
			"package_type": schema.StringAttribute{
				Computed:    true,
				Description: "The package type of the task group; empty when the service omits it.",
			},
			"parent_definition_id": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the task group this one is a draft of; empty when it is not a draft.",
			},
			"post_job_execution": schema.StringAttribute{
				Computed:    true,
				Description: "The post-job execution block as a JSON document; empty when the service omits it.",
			},
			"pre_job_execution": schema.StringAttribute{
				Computed:    true,
				Description: "The pre-job execution block as a JSON document; empty when the service omits it.",
			},
			"preview": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the task group is published as a preview; false when the service omits it.",
			},
			"release_notes": schema.StringAttribute{
				Computed:    true,
				Description: "The release notes of the task group; empty when the service omits it.",
			},
			"restrictions": schema.StringAttribute{
				Computed:    true,
				Description: "The task restrictions as a JSON document; empty when the service omits it.",
			},
			"satisfies": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The capabilities the task group satisfies; empty when the service sends none.",
			},
			"server_owned": schema.BoolAttribute{
				Computed:    true,
				Description: "The service's server-owned flag; false when the service omits it.",
			},
			"show_environment_variables": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the task group shows environment variables; false when the service omits it.",
			},
			"source_definitions": schema.StringAttribute{
				Computed:    true,
				Description: "The source definitions as a JSON document; empty when the service omits it.",
			},
			"source_location": schema.StringAttribute{
				Computed:    true,
				Description: "The source location of the task group; empty when the service omits it.",
			},
			"visibility": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Where the task group is visible; empty when the service sends none.",
			},
			"task": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The list of tasks in the task group.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"display_name":                schema.StringAttribute{Computed: true},
						"task_id":                     schema.StringAttribute{Computed: true},
						"task_version":                schema.StringAttribute{Computed: true},
						"task_definition_type":        schema.StringAttribute{Computed: true},
						"enabled":                     schema.BoolAttribute{Computed: true},
						"always_run":                  schema.BoolAttribute{Computed: true},
						"continue_on_error":           schema.BoolAttribute{Computed: true},
						"condition":                   schema.StringAttribute{Computed: true},
						"timeout_in_minutes":          schema.Int64Attribute{Computed: true},
						"retry_count_on_task_failure": schema.Int64Attribute{Computed: true},
						"inputs": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
						},
						"environment": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *TaskGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *TaskGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model taskGroupDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	tgIDStr := model.ID.ValueString()
	if model.ID.IsNull() || model.ID.IsUnknown() {
		found, err := d.idByName(ctx, projectID, model.Name.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error finding the task group by name", err.Error())
			return
		}
		tgIDStr = found
		model.ID = types.StringValue(found)
	}

	tgID, err := uuid.Parse(tgIDStr)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid task group ID",
			fmt.Sprintf("The task group ID %q is not a valid UUID: %s", tgIDStr, err.Error()),
		)
		return
	}

	taskGroups, err := d.client.TaskAgentClient.GetTaskGroups(ctx, taskagent.GetTaskGroupsArgs{
		Project:     &projectID,
		TaskGroupId: &tgID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError(
				"Task group not found",
				fmt.Sprintf("Task group (ID: %s) not found in project %s", tgID, projectID),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading task group",
			fmt.Sprintf("Reading task group (ID: %s): %s", tgID, err.Error()),
		)
		return
	}

	if taskGroups == nil || len(*taskGroups) == 0 {
		resp.Diagnostics.AddError(
			"Task group not found",
			fmt.Sprintf("Task group (ID: %s) not found in project %s", tgID, projectID),
		)
		return
	}

	tg := (*taskGroups)[0]

	// Reuse the resource flatten helper — it populates all fields identically.
	// We bridge from taskGroupDataModel to taskGroupModel for the helper call,
	// then copy back.
	bridge := &taskGroupModel{
		ID:        model.ID,
		ProjectID: model.ProjectID,
	}
	diags := flattenTaskGroupFramework(ctx, bridge, &tg)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Copy the populated fields from bridge into our data model.
	model.ID = bridge.ID
	model.ProjectID = bridge.ProjectID
	model.Name = bridge.Name
	model.FriendlyName = bridge.FriendlyName
	model.Description = bridge.Description
	model.Category = bridge.Category
	model.Author = bridge.Author
	model.IconURL = bridge.IconURL
	model.InstanceNameFormat = bridge.InstanceNameFormat
	model.RunsOn = bridge.RunsOn
	model.Revision = bridge.Revision
	model.DefinitionType = bridge.DefinitionType
	model.Version = bridge.Version
	model.Input = bridge.Input
	model.Task = bridge.Task

	extras, extraDiags := taskGroupExtrasFrom(&tg)
	resp.Diagnostics.Append(extraDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	extras.applyToData(&model)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// idByName returns the id of the one task group of the project that carries the
// name. Drafts share the name of the group they were made from and are left out;
// the versions of one task group share its id and count once.
func (d *TaskGroupDataSource) idByName(ctx context.Context, projectID, name string) (string, error) {
	groups, err := d.client.TaskAgentClient.GetTaskGroups(ctx, taskagent.GetTaskGroupsArgs{Project: &projectID})
	if err != nil {
		return "", fmt.Errorf("listing the task groups of project %s: %w", projectID, err)
	}
	ids := map[string]struct{}{}
	if groups != nil {
		for _, g := range *groups {
			if g.Id == nil || g.Name == nil || *g.Name != name || g.ParentDefinitionId != nil {
				continue
			}
			ids[g.Id.String()] = struct{}{}
		}
	}
	switch len(ids) {
	case 0:
		return "", fmt.Errorf("no task group named %q in project %s", name, projectID)
	case 1:
		for id := range ids {
			return id, nil
		}
	}
	return "", fmt.Errorf("%d task groups are named %q in project %s: use id", len(ids), name, projectID)
}
