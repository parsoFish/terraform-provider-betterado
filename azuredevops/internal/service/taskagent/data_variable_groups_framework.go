package taskagent

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*VariableGroupsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*VariableGroupsDataSource)(nil)
)

// VariableGroupsDataSource is the terraform-plugin-framework data source for betterado_variable_groups.
type VariableGroupsDataSource struct {
	client *client.AggregatedClient
}

// NewVariableGroupsDataSource returns a new framework data source for betterado_variable_groups.
func NewVariableGroupsDataSource() datasource.DataSource {
	return &VariableGroupsDataSource{}
}

// variableGroupsDataModel is the state model of betterado_variable_groups.
type variableGroupsDataModel struct {
	ID             types.String              `tfsdk:"id"`
	ProjectID      types.String              `tfsdk:"project_id"`
	Name           types.String              `tfsdk:"name"`
	IDs            []types.Int64             `tfsdk:"ids"`
	ActionFilter   types.String              `tfsdk:"action_filter"`
	QueryOrder     types.String              `tfsdk:"query_order"`
	VariableGroups []variableGroupsItemModel `tfsdk:"variable_groups"`
}

// variableGroupsItemModel is one variable group of the list. Variable values are not part of it:
// the list reports names only, so a secret never reaches a plan through this data source.
type variableGroupsItemModel struct {
	ID            types.Int64    `tfsdk:"id"`
	Name          types.String   `tfsdk:"name"`
	Description   types.String   `tfsdk:"description"`
	Type          types.String   `tfsdk:"type"`
	IsShared      types.Bool     `tfsdk:"is_shared"`
	VariableNames []types.String `tfsdk:"variable_names"`
	CreatedBy     types.String   `tfsdk:"created_by"`
	CreatedOn     types.String   `tfsdk:"created_on"`
	ModifiedBy    types.String   `tfsdk:"modified_by"`
	ModifiedOn    types.String   `tfsdk:"modified_on"`
}

func (d *VariableGroupsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_variable_groups"
}

func (d *VariableGroupsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	byIDs := []path.Expression{path.MatchRoot("ids")}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the variable groups of an Azure DevOps project, optionally narrowed by name, by ids or by what the caller may do with them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source: the project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project whose variable groups are listed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Keeps the variable groups with this name. The service matches the whole name, and a leading or trailing `*` acts as a wildcard. Conflicts with `ids`.",
				Validators: []validator.String{
					variableGroupNonBlankValidator(),
					stringvalidator.ConflictsWith(byIDs...),
				},
			},
			"ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Keeps the variable groups with these numeric ids. Conflicts with `name`, `action_filter` and `query_order`.",
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.ValueInt64sAre(int64validator.AtLeast(1)),
				},
			},
			"action_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Keeps the variable groups the caller may `manage` or `use`; `none` applies no filter. Conflicts with `ids`.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(taskagent.VariableGroupActionFilterValues.None),
						string(taskagent.VariableGroupActionFilterValues.Manage),
						string(taskagent.VariableGroupActionFilterValues.Use),
					),
					stringvalidator.ConflictsWith(byIDs...),
				},
			},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "The order of the list: `idAscending` or `idDescending` (the service default). Conflicts with `ids`.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(taskagent.VariableGroupQueryOrderValues.IdAscending),
						string(taskagent.VariableGroupQueryOrderValues.IdDescending),
					),
					stringvalidator.ConflictsWith(byIDs...),
				},
			},
			"variable_groups": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The variable groups, in the order the service returned them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.Int64Attribute{Computed: true, Description: "The numeric ID of the variable group."},
						"name":        schema.StringAttribute{Computed: true, Description: "The name of the variable group."},
						"description": schema.StringAttribute{Computed: true, Description: "The description of the variable group."},
						"type": schema.StringAttribute{
							Computed:    true,
							Description: "The type of the variable group: `Vsts`, or `AzureKeyVault` for a group backed by a vault.",
						},
						"is_shared": schema.BoolAttribute{Computed: true, Description: "Whether the variable group is shared with other projects."},
						"variable_names": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The names of the variables of the group, sorted. Values are not returned: read one group with the `betterado_variable_group` data source for them.",
						},
						"created_by":  schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the variable group."},
						"created_on":  schema.StringAttribute{Computed: true, Description: "When the variable group was created."},
						"modified_by": schema.StringAttribute{Computed: true, Description: "The display name of the identity that last modified the variable group."},
						"modified_on": schema.StringAttribute{Computed: true, Description: "When the variable group was last modified."},
					},
				},
			},
		},
	}
}

func (d *VariableGroupsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *VariableGroupsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model variableGroupsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	groups, err := d.listGroups(ctx, projectID, &model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading variable groups", fmt.Sprintf("listing the variable groups of project %s: %v", projectID, err))
		return
	}

	model.ID = types.StringValue(projectID)
	model.VariableGroups = flattenVariableGroupsList(groups)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listGroups reads the groups through the lookup the configuration chose.
func (d *VariableGroupsDataSource) listGroups(ctx context.Context, projectID string, model *variableGroupsDataModel) ([]taskagent.VariableGroup, error) {
	if len(model.IDs) > 0 {
		ids := make([]int, 0, len(model.IDs))
		for _, id := range model.IDs {
			ids = append(ids, int(id.ValueInt64()))
		}
		groups, err := d.client.TaskAgentClient.GetVariableGroupsById(ctx, taskagent.GetVariableGroupsByIdArgs{
			Project:  &projectID,
			GroupIds: &ids,
		})
		if err != nil {
			return nil, err
		}
		if groups == nil {
			return nil, nil
		}
		return *groups, nil
	}

	args := &taskagentlibrary.ListVariableGroupsArgs{Project: &projectID}
	if !model.Name.IsNull() {
		args.GroupName = converter.String(model.Name.ValueString())
	}
	if !model.ActionFilter.IsNull() {
		filter := taskagent.VariableGroupActionFilter(model.ActionFilter.ValueString())
		args.ActionFilter = &filter
	}
	if !model.QueryOrder.IsNull() {
		order := taskagent.VariableGroupQueryOrder(model.QueryOrder.ValueString())
		args.QueryOrder = &order
	}
	groups, err := d.client.TaskAgentLibraryClient.ListVariableGroups(ctx, args)
	if err != nil {
		return nil, err
	}
	if groups == nil {
		return nil, nil
	}
	return *groups, nil
}

// flattenVariableGroupsList converts the API groups into list items, skipping a group without an id.
func flattenVariableGroupsList(groups []taskagent.VariableGroup) []variableGroupsItemModel {
	items := make([]variableGroupsItemModel, 0, len(groups))
	for i := range groups {
		group := &groups[i]
		if group.Id == nil {
			continue
		}
		meta := flattenVariableGroupMeta(group)
		names := []string{}
		if group.Variables != nil {
			for name := range *group.Variables {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		variableNames := make([]types.String, 0, len(names))
		for _, name := range names {
			variableNames = append(variableNames, types.StringValue(name))
		}
		items = append(items, variableGroupsItemModel{
			ID:            types.Int64Value(int64(*group.Id)),
			Name:          types.StringValue(converter.ToString(group.Name, "")),
			Description:   types.StringValue(converter.ToString(group.Description, "")),
			Type:          types.StringValue(meta.Type),
			IsShared:      types.BoolValue(meta.IsShared),
			VariableNames: variableNames,
			CreatedBy:     types.StringValue(meta.CreatedBy),
			CreatedOn:     types.StringValue(meta.CreatedOn),
			ModifiedBy:    types.StringValue(meta.ModifiedBy),
			ModifiedOn:    types.StringValue(meta.ModifiedOn),
		})
	}
	return items
}
