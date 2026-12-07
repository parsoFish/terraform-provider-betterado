package taskagent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
)

const taskDefinitionsDataSourceID = "task-definitions"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TaskDefinitionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TaskDefinitionsDataSource)(nil)
)

// TaskDefinitionsDataSource is the terraform-plugin-framework data source for betterado_task_definitions.
type TaskDefinitionsDataSource struct {
	client *client.AggregatedClient
}

// NewTaskDefinitionsDataSource returns a new framework data source for betterado_task_definitions.
func NewTaskDefinitionsDataSource() datasource.DataSource {
	return &TaskDefinitionsDataSource{}
}

// taskDefinitionsDataModel is the state model of betterado_task_definitions.
type taskDefinitionsDataModel struct {
	ID              types.String               `tfsdk:"id"`
	Name            types.String               `tfsdk:"name"`
	Visibility      []types.String             `tfsdk:"visibility"`
	ScopeLocal      types.Bool                 `tfsdk:"scope_local"`
	TaskDefinitions []taskDefinitionsItemModel `tfsdk:"task_definitions"`
}

// taskDefinitionsItemModel is one task definition of the catalogue. The inputs, groups and
// execution blocks of a definition are not part of it: the list is the index, one task is read in full
// by its own data source.
type taskDefinitionsItemModel struct {
	ID                     types.String   `tfsdk:"id"`
	Name                   types.String   `tfsdk:"name"`
	FriendlyName           types.String   `tfsdk:"friendly_name"`
	Description            types.String   `tfsdk:"description"`
	Category               types.String   `tfsdk:"category"`
	Author                 types.String   `tfsdk:"author"`
	Version                types.String   `tfsdk:"version"`
	DefinitionType         types.String   `tfsdk:"definition_type"`
	MinimumAgentVersion    types.String   `tfsdk:"minimum_agent_version"`
	ContributionIdentifier types.String   `tfsdk:"contribution_identifier"`
	Preview                types.Bool     `tfsdk:"preview"`
	Deprecated             types.Bool     `tfsdk:"deprecated"`
	Disabled               types.Bool     `tfsdk:"disabled"`
	ServerOwned            types.Bool     `tfsdk:"server_owned"`
	Visibility             []types.String `tfsdk:"visibility"`
	RunsOn                 []types.String `tfsdk:"runs_on"`
}

func (d *TaskDefinitionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_definitions"
}

func (d *TaskDefinitionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the task definitions (the pipeline task catalogue) of an Azure DevOps organisation. A task that exists in several versions is listed once per version.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Keeps the task definitions with this name (compared without regard to case).",
				Validators:  []validator.String{variableGroupNonBlankValidator()},
			},
			"visibility": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Keeps the task definitions visible in any of these hubs, for example `Build` or `Release`. A task that declares no visibility shows in every hub and is always kept.",
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.ValueStringsAre(variableGroupNonBlankValidator()),
				},
			},
			"scope_local": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to list only the task definitions local to the organisation. The service lists every task when unset or false.",
			},
			"task_definitions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The task definitions, sorted by name, id and version.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                      schema.StringAttribute{Computed: true, Description: "The ID of the task definition."},
						"name":                    schema.StringAttribute{Computed: true, Description: "The name of the task, as used in a pipeline."},
						"friendly_name":           schema.StringAttribute{Computed: true, Description: "The friendly name of the task."},
						"description":             schema.StringAttribute{Computed: true, Description: "The description of the task."},
						"category":                schema.StringAttribute{Computed: true, Description: "The category of the task, for example `Build` or `Deploy`."},
						"author":                  schema.StringAttribute{Computed: true, Description: "The author of the task."},
						"version":                 schema.StringAttribute{Computed: true, Description: "The version of the task as `major.minor.patch`, with `-test` appended for a test version."},
						"definition_type":         schema.StringAttribute{Computed: true, Description: "The definition type, `task` for an ordinary task."},
						"minimum_agent_version":   schema.StringAttribute{Computed: true, Description: "The oldest agent version that can run the task."},
						"contribution_identifier": schema.StringAttribute{Computed: true, Description: "The extension contribution the task comes from, empty for a built-in task."},
						"preview":                 schema.BoolAttribute{Computed: true, Description: "Whether the task is a preview."},
						"deprecated":              schema.BoolAttribute{Computed: true, Description: "Whether the task is deprecated."},
						"disabled":                schema.BoolAttribute{Computed: true, Description: "Whether the task is disabled."},
						"server_owned":            schema.BoolAttribute{Computed: true, Description: "Whether the task is owned by the service."},
						"visibility":              schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The hubs the task is visible in."},
						"runs_on":                 schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The kinds of target the task runs on, for example `Agent` or `Server`."},
					},
				},
			},
		},
	}
}

func (d *TaskDefinitionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *TaskDefinitionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model taskDefinitionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := &taskagentlibrary.ListTaskDefinitionsArgs{}
	if len(model.Visibility) > 0 {
		hubs := make([]string, 0, len(model.Visibility))
		for _, hub := range model.Visibility {
			hubs = append(hubs, hub.ValueString())
		}
		args.Visibility = &hubs
	}
	if !model.ScopeLocal.IsNull() {
		args.ScopeLocal = converter.Bool(model.ScopeLocal.ValueBool())
	}
	definitions, err := d.client.TaskAgentLibraryClient.ListTaskDefinitions(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading task definitions", fmt.Sprintf("listing the task definitions: %v", err))
		return
	}

	var listed []taskagent.TaskDefinition
	if definitions != nil {
		listed = *definitions
	}
	model.ID = types.StringValue(taskDefinitionsDataSourceID)
	model.TaskDefinitions = flattenTaskDefinitionsList(listed, model.Name.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenTaskDefinitionsList converts the API definitions into list items, keeping those named name
// (when it is set) and skipping a definition without an id. The result is sorted by name, id and
// version so the order does not depend on the service.
func flattenTaskDefinitionsList(definitions []taskagent.TaskDefinition, name string) []taskDefinitionsItemModel {
	items := make([]taskDefinitionsItemModel, 0, len(definitions))
	for i := range definitions {
		definition := &definitions[i]
		if definition.Id == nil {
			continue
		}
		if name != "" && !strings.EqualFold(converter.ToString(definition.Name, ""), name) {
			continue
		}
		items = append(items, taskDefinitionsItemModel{
			ID:                     types.StringValue(definition.Id.String()),
			Name:                   types.StringValue(converter.ToString(definition.Name, "")),
			FriendlyName:           types.StringValue(converter.ToString(definition.FriendlyName, "")),
			Description:            types.StringValue(converter.ToString(definition.Description, "")),
			Category:               types.StringValue(converter.ToString(definition.Category, "")),
			Author:                 types.StringValue(converter.ToString(definition.Author, "")),
			Version:                types.StringValue(taskDefinitionVersion(definition.Version)),
			DefinitionType:         types.StringValue(converter.ToString(definition.DefinitionType, "")),
			MinimumAgentVersion:    types.StringValue(converter.ToString(definition.MinimumAgentVersion, "")),
			ContributionIdentifier: types.StringValue(converter.ToString(definition.ContributionIdentifier, "")),
			Preview:                types.BoolValue(converter.ToBool(definition.Preview, false)),
			Deprecated:             types.BoolValue(converter.ToBool(definition.Deprecated, false)),
			Disabled:               types.BoolValue(converter.ToBool(definition.Disabled, false)),
			ServerOwned:            types.BoolValue(converter.ToBool(definition.ServerOwned, false)),
			Visibility:             taskDefinitionsStrings(definition.Visibility),
			RunsOn:                 taskDefinitionsStrings(definition.RunsOn),
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		ni, nj := strings.ToLower(items[i].Name.ValueString()), strings.ToLower(items[j].Name.ValueString())
		if ni != nj {
			return ni < nj
		}
		if items[i].ID.ValueString() != items[j].ID.ValueString() {
			return items[i].ID.ValueString() < items[j].ID.ValueString()
		}
		return items[i].Version.ValueString() < items[j].Version.ValueString()
	})
	return items
}

// taskDefinitionVersion renders a task version as major.minor.patch, with -test for a test version.
func taskDefinitionVersion(version *taskagent.TaskVersion) string {
	if version == nil {
		return ""
	}
	rendered := fmt.Sprintf("%d.%d.%d", converter.ToInt(version.Major, 0), converter.ToInt(version.Minor, 0), converter.ToInt(version.Patch, 0))
	if converter.ToBool(version.IsTest, false) {
		rendered += "-test"
	}
	return rendered
}

func taskDefinitionsStrings(values *[]string) []types.String {
	out := []types.String{}
	if values == nil {
		return out
	}
	for _, v := range *values {
		out = append(out, types.StringValue(v))
	}
	return out
}
