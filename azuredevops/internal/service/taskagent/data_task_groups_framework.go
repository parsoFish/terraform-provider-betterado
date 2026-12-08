package taskagent

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = (*taskGroupsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*taskGroupsDataSource)(nil)
)

// taskGroupsDataSource is the data source for betterado_task_groups.
type taskGroupsDataSource struct {
	client *client.AggregatedClient
}

// NewTaskGroupsDataSource returns the data source for betterado_task_groups.
func NewTaskGroupsDataSource() datasource.DataSource {
	return &taskGroupsDataSource{}
}

type taskGroupsDataModel struct {
	ID             types.String         `tfsdk:"id"`
	ProjectID      types.String         `tfsdk:"project_id"`
	TaskIDFilter   types.String         `tfsdk:"task_id_filter"`
	IncludeDeleted types.Bool           `tfsdk:"include_deleted"`
	Expanded       types.Bool           `tfsdk:"expanded"`
	QueryOrder     types.String         `tfsdk:"query_order"`
	Top            types.Int64          `tfsdk:"top"`
	IDs            types.Set            `tfsdk:"ids"`
	Names          types.Set            `tfsdk:"names"`
	TaskGroups     []taskGroupsRowModel `tfsdk:"task_groups"`
}

type taskGroupsRowModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	FriendlyName       types.String `tfsdk:"friendly_name"`
	Description        types.String `tfsdk:"description"`
	Category           types.String `tfsdk:"category"`
	Author             types.String `tfsdk:"author"`
	DefinitionType     types.String `tfsdk:"definition_type"`
	IconURL            types.String `tfsdk:"icon_url"`
	InstanceNameFormat types.String `tfsdk:"instance_name_format"`
	Comment            types.String `tfsdk:"comment"`
	Version            types.String `tfsdk:"version"`
	Revision           types.Int64  `tfsdk:"revision"`
	Deleted            types.Bool   `tfsdk:"deleted"`
	ParentDefinitionID types.String `tfsdk:"parent_definition_id"`
	CreatedOn          types.String `tfsdk:"created_on"`
	ModifiedOn         types.String `tfsdk:"modified_on"`
	TaskCount          types.Int64  `tfsdk:"task_count"`
	RunsOn             types.List   `tfsdk:"runs_on"`
}

func (d *taskGroupsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_groups"
}

func (d *taskGroupsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidRule := validate.UUIDStringCanonical()
	top := path.MatchRoot("top")
	resp.Schema = schema.Schema{
		Description: "Lists the task groups of a project, optionally filtered. " +
			"`ids` and `names` keep only the task groups that match every filter that is set; they cannot be combined with `top`, which the service applies before them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The id of the data source: the project id."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"task_id_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Lists only the task groups that contain the task with this id.",
				Validators:  []validator.String{uuidRule},
			},
			"include_deleted": schema.BoolAttribute{Optional: true, Description: "Lists deleted task groups instead of live ones."},
			"expanded":        schema.BoolAttribute{Optional: true, Description: "Recursively expands the task groups nested in a task group."},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "The order of the list: `createdOnAscending` or `createdOnDescending`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(taskagent.TaskGroupQueryOrderValues.CreatedOnAscending),
					string(taskagent.TaskGroupQueryOrderValues.CreatedOnDescending),
				)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of task groups to return.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"ids": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "Keeps only the task groups with one of these ids (UUIDs).",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(uuidRule),
					setvalidator.SizeAtLeast(1),
					setvalidator.ConflictsWith(top),
				},
			},
			"names": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "Keeps only the task groups with one of these names.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
					setvalidator.SizeAtLeast(1),
					setvalidator.ConflictsWith(top),
				},
			},
			"task_groups": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The task groups.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                   schema.StringAttribute{Computed: true, Description: "The id (UUID) of the task group."},
					"name":                 schema.StringAttribute{Computed: true, Description: "The name of the task group."},
					"friendly_name":        schema.StringAttribute{Computed: true, Description: "The friendly name of the task group."},
					"description":          schema.StringAttribute{Computed: true, Description: "The description of the task group."},
					"category":             schema.StringAttribute{Computed: true, Description: "The category of the task group."},
					"author":               schema.StringAttribute{Computed: true, Description: "The author of the task group."},
					"definition_type":      schema.StringAttribute{Computed: true, Description: "The definition type of the task group."},
					"icon_url":             schema.StringAttribute{Computed: true, Description: "The icon URL of the task group."},
					"instance_name_format": schema.StringAttribute{Computed: true, Description: "The format of the name of a step that runs the task group."},
					"comment":              schema.StringAttribute{Computed: true, Description: "The comment of the latest revision."},
					"version":              schema.StringAttribute{Computed: true, Description: "The version of the task group as `major.minor.patch`."},
					"revision":             schema.Int64Attribute{Computed: true, Description: "The revision of the task group."},
					"deleted":              schema.BoolAttribute{Computed: true, Description: "Whether the task group is deleted."},
					"parent_definition_id": schema.StringAttribute{Computed: true, Description: "The id of the parent task group of a draft."},
					"created_on":           schema.StringAttribute{Computed: true, Description: "When the task group was created, in RFC 3339."},
					"modified_on":          schema.StringAttribute{Computed: true, Description: "When the task group was last modified, in RFC 3339."},
					"task_count":           schema.Int64Attribute{Computed: true, Description: "The number of tasks in the task group."},
					"runs_on":              schema.ListAttribute{ElementType: types.StringType, Computed: true, Description: "The kinds of agent the task group runs on."},
				}},
			},
		},
	}
}

func (d *taskGroupsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := orgExtrasClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *taskGroupsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model taskGroupsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	groups, err := d.list(ctx, project, model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the task groups", fmt.Sprintf("listing the task groups of project %q: %v", project, err))
		return
	}

	rows, diags := flattenTaskGroupsRows(ctx, groups)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(project)
	model.TaskGroups = rows
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// list reads the task groups of the project and keeps those that match ids and
// names. The task group query route (POST taskgroupsquery) is not used: its
// request body is undocumented and the service answers every body that was
// tried with an empty result.
func (d *taskGroupsDataSource) list(ctx context.Context, project string, model taskGroupsDataModel) ([]taskagent.TaskGroup, error) {
	args := taskagent.GetTaskGroupsArgs{Project: &project}
	if !model.TaskIDFilter.IsNull() {
		id, err := uuid.Parse(model.TaskIDFilter.ValueString())
		if err != nil {
			return nil, fmt.Errorf("task_id_filter: %w", err)
		}
		args.TaskIdFilter = &id
	}
	if !model.IncludeDeleted.IsNull() {
		v := model.IncludeDeleted.ValueBool()
		args.Deleted = &v
	}
	if !model.Expanded.IsNull() {
		v := model.Expanded.ValueBool()
		args.Expanded = &v
	}
	if !model.QueryOrder.IsNull() {
		v := taskagent.TaskGroupQueryOrder(model.QueryOrder.ValueString())
		args.QueryOrder = &v
	}
	if !model.Top.IsNull() {
		v := int(model.Top.ValueInt64())
		args.Top = &v
	}
	groups, err := d.client.TaskAgentClient.GetTaskGroups(ctx, args)
	if err != nil {
		return nil, err
	}
	if groups == nil {
		return nil, nil
	}
	return taskGroupsFilter(*groups, model.IDs, model.Names)
}

// taskGroupsFilter keeps the task groups whose id is in ids (when ids is set)
// and whose name is in names (when names is set). Ids compare without case.
func taskGroupsFilter(groups []taskagent.TaskGroup, ids, names types.Set) ([]taskagent.TaskGroup, error) {
	if len(ids.Elements()) == 0 && len(names.Elements()) == 0 {
		return groups, nil
	}
	wantID := map[uuid.UUID]bool{}
	for _, e := range ids.Elements() {
		parsed, err := uuid.Parse(e.(types.String).ValueString())
		if err != nil {
			return nil, fmt.Errorf("ids: %w", err)
		}
		wantID[parsed] = true
	}
	wantName := map[string]bool{}
	for _, e := range names.Elements() {
		wantName[e.(types.String).ValueString()] = true
	}

	kept := make([]taskagent.TaskGroup, 0, len(groups))
	for _, g := range groups {
		if len(wantID) > 0 && (g.Id == nil || !wantID[*g.Id]) {
			continue
		}
		if len(wantName) > 0 && (g.Name == nil || !wantName[*g.Name]) {
			continue
		}
		kept = append(kept, g)
	}
	return kept, nil
}

func flattenTaskGroupsRows(ctx context.Context, groups []taskagent.TaskGroup) ([]taskGroupsRowModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	rows := make([]taskGroupsRowModel, 0, len(groups))
	for _, g := range groups {
		runsOn, d := taskDefinitionStringList(ctx, g.RunsOn)
		diags.Append(d...)
		row := taskGroupsRowModel{
			ID:                 orgExtrasUUID(g.Id),
			Name:               orgExtrasString(g.Name),
			FriendlyName:       orgExtrasString(g.FriendlyName),
			Description:        orgExtrasString(g.Description),
			Category:           orgExtrasString(g.Category),
			Author:             orgExtrasString(g.Author),
			DefinitionType:     orgExtrasString(g.DefinitionType),
			IconURL:            orgExtrasString(g.IconUrl),
			InstanceNameFormat: orgExtrasString(g.InstanceNameFormat),
			Comment:            orgExtrasString(g.Comment),
			Version:            types.StringNull(),
			Revision:           orgExtrasInt64(g.Revision),
			Deleted:            orgExtrasBool(g.Deleted),
			ParentDefinitionID: orgExtrasUUID(g.ParentDefinitionId),
			CreatedOn:          types.StringNull(),
			ModifiedOn:         types.StringNull(),
			TaskCount:          types.Int64Null(),
			RunsOn:             runsOn,
		}
		if g.Version != nil {
			row.Version = types.StringValue(taskDefinitionVersionString(g.Version))
		}
		if g.CreatedOn != nil {
			row.CreatedOn = types.StringValue(g.CreatedOn.Time.UTC().Format(time.RFC3339))
		}
		if g.ModifiedOn != nil {
			row.ModifiedOn = types.StringValue(g.ModifiedOn.Time.UTC().Format(time.RFC3339))
		}
		if g.Tasks != nil {
			row.TaskCount = types.Int64Value(int64(len(*g.Tasks)))
		}
		rows = append(rows, row)
	}
	return rows, diags
}
