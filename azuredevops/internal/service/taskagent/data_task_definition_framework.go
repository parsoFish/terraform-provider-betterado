package taskagent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentorgextras"
)

var (
	_ datasource.DataSource              = (*taskDefinitionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*taskDefinitionDataSource)(nil)
)

// taskDefinitionDataSource is the data source for betterado_task_definition.
type taskDefinitionDataSource struct {
	client *client.AggregatedClient
}

// NewTaskDefinitionDataSource returns the data source for betterado_task_definition.
func NewTaskDefinitionDataSource() datasource.DataSource {
	return &taskDefinitionDataSource{}
}

type taskDefinitionDataModel struct {
	taskDefinitionCoreModel
	PackageType            types.String                 `tfsdk:"package_type"`
	PackageLocation        types.String                 `tfsdk:"package_location"`
	SourceLocation         types.String                 `tfsdk:"source_location"`
	ContributionIdentifier types.String                 `tfsdk:"contribution_identifier"`
	ContributionVersion    types.String                 `tfsdk:"contribution_version"`
	HostType               types.String                 `tfsdk:"host_type"`
	ShowEnvironmentVars    types.Bool                   `tfsdk:"show_environment_variables"`
	Satisfies              types.List                   `tfsdk:"satisfies"`
	Demands                types.List                   `tfsdk:"demands"`
	ExecutionHandlers      types.List                   `tfsdk:"execution_handlers"`
	Inputs                 []taskDefinitionInputModel   `tfsdk:"inputs"`
	Groups                 []taskDefinitionGroupModel   `tfsdk:"groups"`
	OutputVariables        []taskDefinitionOutputsModel `tfsdk:"output_variables"`
}

type taskDefinitionInputModel struct {
	Name         types.String `tfsdk:"name"`
	Label        types.String `tfsdk:"label"`
	Type         types.String `tfsdk:"type"`
	DefaultValue types.String `tfsdk:"default_value"`
	Required     types.Bool   `tfsdk:"required"`
	HelpMarkdown types.String `tfsdk:"help_markdown"`
	GroupName    types.String `tfsdk:"group_name"`
	VisibleRule  types.String `tfsdk:"visible_rule"`
	Options      types.Map    `tfsdk:"options"`
	Properties   types.Map    `tfsdk:"properties"`
	Aliases      types.List   `tfsdk:"aliases"`
}

type taskDefinitionGroupModel struct {
	Name        types.String `tfsdk:"name"`
	DisplayName types.String `tfsdk:"display_name"`
	IsExpanded  types.Bool   `tfsdk:"is_expanded"`
	VisibleRule types.String `tfsdk:"visible_rule"`
}

type taskDefinitionOutputsModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
}

func (d *taskDefinitionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_definition"
}

func (d *taskDefinitionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true, Description: "The id of the data source: `<task id>/<version>`."},
		"task_id": schema.StringAttribute{
			Required:    true,
			Description: "The id (UUID) of the task.",
			Validators: []validator.String{
				validate.UUIDStringCanonical(),
			},
		},
		"version": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The version of the task as `major.minor.patch`. The highest version is read when unset.",
			Validators: []validator.String{
				stringvalidator.RegexMatches(regexp.MustCompile(taskDefinitionVersionPattern), "must be major.minor.patch, for example 1.0.0"),
			},
		},
		"package_type":            schema.StringAttribute{Computed: true, Description: "The package type of the task."},
		"package_location":        schema.StringAttribute{Computed: true, Description: "The location of the package of the task."},
		"source_location":         schema.StringAttribute{Computed: true, Description: "The source location of the task."},
		"contribution_identifier": schema.StringAttribute{Computed: true, Description: "The identifier of the extension contribution that provides the task."},
		"contribution_version":    schema.StringAttribute{Computed: true, Description: "The version of the extension contribution that provides the task."},
		"host_type":               schema.StringAttribute{Computed: true, Description: "The host type of the task."},
		"show_environment_variables": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the task shows its environment variables.",
		},
		"satisfies":          schema.ListAttribute{ElementType: types.StringType, Computed: true, Description: "The demands the task satisfies."},
		"demands":            schema.ListAttribute{ElementType: types.StringType, Computed: true, Description: "The demands of the task. An entry that is not a plain string is rendered as JSON."},
		"execution_handlers": schema.ListAttribute{ElementType: types.StringType, Computed: true, Description: "The execution handlers of the task, for example `Node16` or `PowerShell3`."},
		"inputs": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The inputs of the task.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"name":          schema.StringAttribute{Computed: true, Description: "The name of the input."},
				"label":         schema.StringAttribute{Computed: true, Description: "The label of the input."},
				"type":          schema.StringAttribute{Computed: true, Description: "The type of the input."},
				"default_value": schema.StringAttribute{Computed: true, Description: "The default value of the input."},
				"required":      schema.BoolAttribute{Computed: true, Description: "Whether the input is required."},
				"help_markdown": schema.StringAttribute{Computed: true, Description: "The help text of the input, in markdown."},
				"group_name":    schema.StringAttribute{Computed: true, Description: "The name of the group the input belongs to."},
				"visible_rule":  schema.StringAttribute{Computed: true, Description: "The rule that decides whether the input is visible."},
				"options":       schema.MapAttribute{ElementType: types.StringType, Computed: true, Description: "The options of a pick list input."},
				"properties":    schema.MapAttribute{ElementType: types.StringType, Computed: true, Description: "The properties of the input."},
				"aliases":       schema.ListAttribute{ElementType: types.StringType, Computed: true, Description: "The aliases of the input."},
			}},
		},
		"groups": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The input groups of the task.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"name":         schema.StringAttribute{Computed: true, Description: "The name of the group."},
				"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the group."},
				"is_expanded":  schema.BoolAttribute{Computed: true, Description: "Whether the group is expanded by default."},
				"visible_rule": schema.StringAttribute{Computed: true, Description: "The rule that decides whether the group is visible."},
			}},
		},
		"output_variables": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The output variables of the task.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"name":        schema.StringAttribute{Computed: true, Description: "The name of the output variable."},
				"description": schema.StringAttribute{Computed: true, Description: "The description of the output variable."},
			}},
		},
	}
	for name, description := range taskDefinitionCoreStrings {
		attrs[name] = schema.StringAttribute{Computed: true, Description: description}
	}
	for name, description := range taskDefinitionCoreBools {
		attrs[name] = schema.BoolAttribute{Computed: true, Description: description}
	}
	for name, description := range taskDefinitionCoreLists {
		attrs[name] = schema.ListAttribute{ElementType: types.StringType, Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads a task definition (a pipeline task) of the organisation: its id, name, version, inputs and the agents it runs on.",
		Attributes:  attrs,
	}
}

func (d *taskDefinitionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *taskDefinitionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg taskDefinitionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	taskID, err := uuid.Parse(cfg.TaskID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid task_id", fmt.Sprintf("task_id %q is not a UUID: %v", cfg.TaskID.ValueString(), err))
		return
	}

	def, err := d.find(ctx, taskID, cfg.Version)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the task definition", err.Error())
		return
	}

	model, diags := taskDefinitionDataFromAPI(ctx, taskID, def)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// find reads the requested version of the task, or the highest one.
func (d *taskDefinitionDataSource) find(ctx context.Context, taskID uuid.UUID, version types.String) (*taskagent.TaskDefinition, error) {
	api := d.client.TaskAgentOrgExtrasClient
	if !version.IsNull() && !version.IsUnknown() {
		def, err := api.GetTaskDefinition(ctx, taskID, version.ValueString())
		if err != nil {
			return nil, fmt.Errorf("reading version %s of task %s: %w", version.ValueString(), taskID, err)
		}
		return def, nil
	}
	defs, err := api.ListTaskDefinitions(ctx, taskID)
	if err != nil {
		if taskagentorgextras.IsNotFound(err) {
			return nil, fmt.Errorf("task %s does not exist: %w", taskID, err)
		}
		return nil, fmt.Errorf("listing the versions of task %s: %w", taskID, err)
	}
	latest, ok := taskDefinitionLatest(defs)
	if !ok {
		return nil, errors.New("task " + taskID.String() + " has no version")
	}
	return &latest, nil
}

func taskDefinitionDataFromAPI(ctx context.Context, taskID uuid.UUID, def *taskagent.TaskDefinition) (taskDefinitionDataModel, diag.Diagnostics) {
	core, diags := taskDefinitionCoreFromAPI(ctx, taskID, def)
	m := taskDefinitionDataModel{
		taskDefinitionCoreModel: core,
		PackageType:             orgExtrasString(def.PackageType),
		PackageLocation:         orgExtrasString(def.PackageLocation),
		SourceLocation:          orgExtrasString(def.SourceLocation),
		ContributionIdentifier:  orgExtrasString(def.ContributionIdentifier),
		ContributionVersion:     orgExtrasString(def.ContributionVersion),
		HostType:                orgExtrasString(def.HostType),
		ShowEnvironmentVars:     orgExtrasBool(def.ShowEnvironmentVariables),
		Inputs:                  []taskDefinitionInputModel{},
		Groups:                  []taskDefinitionGroupModel{},
		OutputVariables:         []taskDefinitionOutputsModel{},
	}

	var d diag.Diagnostics
	m.Satisfies, d = taskDefinitionStringList(ctx, def.Satisfies)
	diags.Append(d...)

	demands, err := taskDefinitionStringsOf(def.Demands)
	if err != nil {
		diags.AddError("Error reading the task definition", err.Error())
	}
	if demands == nil {
		demands = []string{}
	}
	m.Demands, d = types.ListValueFrom(ctx, types.StringType, demands)
	diags.Append(d...)

	handlers := taskDefinitionHandlerNames(def)
	m.ExecutionHandlers, d = types.ListValueFrom(ctx, types.StringType, handlers)
	diags.Append(d...)

	if def.Inputs != nil {
		for _, in := range *def.Inputs {
			item, d := taskDefinitionInputFromAPI(ctx, in)
			diags.Append(d...)
			m.Inputs = append(m.Inputs, item)
		}
	}
	if def.Groups != nil {
		for _, g := range *def.Groups {
			m.Groups = append(m.Groups, taskDefinitionGroupModel{
				Name: orgExtrasString(g.Name), DisplayName: orgExtrasString(g.DisplayName),
				IsExpanded: orgExtrasBool(g.IsExpanded), VisibleRule: orgExtrasString(g.VisibleRule),
			})
		}
	}
	if def.OutputVariables != nil {
		for _, o := range *def.OutputVariables {
			m.OutputVariables = append(m.OutputVariables, taskDefinitionOutputsModel{
				Name: orgExtrasString(o.Name), Description: orgExtrasString(o.Description),
			})
		}
	}
	return m, diags
}

func taskDefinitionInputFromAPI(ctx context.Context, in taskagent.TaskInputDefinition) (taskDefinitionInputModel, diag.Diagnostics) {
	var diags, d diag.Diagnostics
	item := taskDefinitionInputModel{
		Name: orgExtrasString(in.Name), Label: orgExtrasString(in.Label), Type: orgExtrasString(in.Type),
		DefaultValue: orgExtrasString(in.DefaultValue), Required: orgExtrasBool(in.Required),
		HelpMarkdown: orgExtrasString(in.HelpMarkDown), GroupName: orgExtrasString(in.GroupName),
		VisibleRule: orgExtrasString(in.VisibleRule),
		Options:     types.MapNull(types.StringType), Properties: types.MapNull(types.StringType),
	}
	if in.Options != nil {
		item.Options, d = types.MapValueFrom(ctx, types.StringType, *in.Options)
		diags.Append(d...)
	}
	if in.Properties != nil {
		item.Properties, d = types.MapValueFrom(ctx, types.StringType, *in.Properties)
		diags.Append(d...)
	}
	item.Aliases, d = taskDefinitionStringList(ctx, in.Aliases)
	diags.Append(d...)
	return item, diags
}

// taskDefinitionHandlerNames lists the execution handlers of every phase of the
// task, sorted and without duplicates.
func taskDefinitionHandlerNames(def *taskagent.TaskDefinition) []string {
	seen := map[string]bool{}
	for _, phase := range []*map[string]interface{}{def.Execution, def.PreJobExecution, def.PostJobExecution} {
		if phase == nil {
			continue
		}
		for name := range *phase {
			seen[name] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
