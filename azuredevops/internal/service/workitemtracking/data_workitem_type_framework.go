package workitemtracking

// data_workitem_type_framework.go — terraform-plugin-framework implementation
// of the betterado_workitem_type data source: one work item type of a project
// with its fields, states and transitions. The process level definition is
// betterado_workitemtrackingprocess_workitemtype.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &WorkItemTypeDataSource{}
	_ datasource.DataSourceWithConfigure = &WorkItemTypeDataSource{}
)

// WorkItemTypeDataSource is the data source for betterado_workitem_type.
type WorkItemTypeDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeDataSource returns the project work item type data source.
func NewWorkItemTypeDataSource() datasource.DataSource {
	return &WorkItemTypeDataSource{}
}

type workItemTypeModel struct {
	ID            types.String                  `tfsdk:"id"`
	ProjectID     types.String                  `tfsdk:"project_id"`
	Name          types.String                  `tfsdk:"name"`
	ReferenceName types.String                  `tfsdk:"reference_name"`
	Description   types.String                  `tfsdk:"description"`
	Color         types.String                  `tfsdk:"color"`
	IconID        types.String                  `tfsdk:"icon_id"`
	IconURL       types.String                  `tfsdk:"icon_url"`
	IsDisabled    types.Bool                    `tfsdk:"is_disabled"`
	URL           types.String                  `tfsdk:"url"`
	Fields        []workItemTypeFieldModel      `tfsdk:"fields"`
	States        []workItemTypeStateModel      `tfsdk:"states"`
	Transitions   []workItemTypeTransitionModel `tfsdk:"transitions"`
}

type workItemTypeFieldModel struct {
	Name           types.String `tfsdk:"name"`
	ReferenceName  types.String `tfsdk:"reference_name"`
	URL            types.String `tfsdk:"url"`
	AlwaysRequired types.Bool   `tfsdk:"always_required"`
	HelpText       types.String `tfsdk:"help_text"`
	DefaultValue   types.String `tfsdk:"default_value"`
	AllowedValues  types.List   `tfsdk:"allowed_values"`
}

type workItemTypeStateModel struct {
	Name     types.String `tfsdk:"name"`
	Color    types.String `tfsdk:"color"`
	Category types.String `tfsdk:"category"`
}

type workItemTypeTransitionModel struct {
	From    types.String `tfsdk:"from"`
	To      types.String `tfsdk:"to"`
	Actions types.List   `tfsdk:"actions"`
}

func (d *WorkItemTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_type"
}

func (d *WorkItemTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a work item type of a project: its appearance, fields, states and state transitions.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<project_id>/<name>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace")},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the work item type, for example `Task`.",
				Validators:  []validator.String{stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace")},
			},
			"reference_name": schema.StringAttribute{
				Computed:    true,
				Description: "The reference name of the work item type, for example `Microsoft.VSTS.WorkItemTypes.Task`.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the work item type.",
			},
			"color": schema.StringAttribute{
				Computed:    true,
				Description: "The color of the work item type as a six digit hexadecimal code.",
			},
			"icon_id": schema.StringAttribute{
				Computed:    true,
				Description: "The identifier of the icon of the work item type, for example `icon_clipboard`.",
			},
			"icon_url": schema.StringAttribute{
				Computed:    true,
				Description: "The REST URL of the icon of the work item type.",
			},
			"is_disabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the work item type is disabled.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The REST URL of the work item type.",
			},
			"fields": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The fields of the work item type, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The friendly name of the field.",
						},
						"reference_name": schema.StringAttribute{
							Computed:    true,
							Description: "The reference name of the field.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "The REST URL of the field.",
						},
						"always_required": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the field always needs a value.",
						},
						"help_text": schema.StringAttribute{
							Computed:    true,
							Description: "The help text of the field.",
						},
						"default_value": schema.StringAttribute{
							Computed:    true,
							Description: "The default value of the field.",
						},
						"allowed_values": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The values the field accepts, when the type restricts them.",
						},
					},
				},
			},
			"states": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The states of the work item type, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the state.",
						},
						"color": schema.StringAttribute{
							Computed:    true,
							Description: "The color of the state as a hexadecimal code.",
						},
						"category": schema.StringAttribute{
							Computed:    true,
							Description: "The category of the state (Proposed, InProgress, Resolved, Completed or Removed).",
						},
					},
				},
			},
			"transitions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The state transitions of the work item type, ordered by source state.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"from": schema.StringAttribute{
							Computed:    true,
							Description: "The state the transition leaves.",
						},
						"to": schema.StringAttribute{
							Computed:    true,
							Description: "The state the transition enters.",
						},
						"actions": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The actions needed to make the transition.",
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemTypeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witCatalogClient(req, resp)
}

func (d *WorkItemTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_type data source Read: provider client not configured")
		return
	}

	var model workItemTypeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := strings.TrimSpace(model.ProjectID.ValueString())
	typeName := strings.TrimSpace(model.Name.ValueString())
	workItemType, err := d.client.WorkItemTrackingClient.GetWorkItemType(d.client.Ctx,
		workitemtracking.GetWorkItemTypeArgs{Project: &project, Type: &typeName})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading work item type %q of project %q: %+v", typeName, project, err))
		return
	}
	if workItemType == nil {
		resp.Diagnostics.AddError("Work item type not found", fmt.Sprintf("the service returned no work item type %q in project %q", typeName, project))
		return
	}

	flat, diags := workItemTypeFlatten(project, typeName, *workItemType)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &flat)...)
}

// workItemTypeFlatten maps the API work item type to the schema model.
func workItemTypeFlatten(project, typeName string, in workitemtracking.WorkItemType) (workItemTypeModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := workItemTypeModel{
		ID:            types.StringValue(project + "/" + typeName),
		ProjectID:     types.StringValue(project),
		Name:          types.StringValue(typeName),
		ReferenceName: witCatalogString(in.ReferenceName),
		Description:   witCatalogString(in.Description),
		Color:         witCatalogString(in.Color),
		IconID:        types.StringNull(),
		IconURL:       types.StringNull(),
		IsDisabled:    witCatalogBool(in.IsDisabled),
		URL:           witCatalogString(in.Url),
		Fields:        []workItemTypeFieldModel{},
		States:        []workItemTypeStateModel{},
		Transitions:   []workItemTypeTransitionModel{},
	}
	if in.Icon != nil {
		out.IconID = witCatalogString(in.Icon.Id)
		out.IconURL = witCatalogString(in.Icon.Url)
	}

	fields := in.Fields
	if fields == nil {
		fields = in.FieldInstances
	}
	if fields != nil {
		for _, field := range *fields {
			allowed, d := workItemTypeStringList(field.AllowedValues)
			diags.Append(d...)
			out.Fields = append(out.Fields, workItemTypeFieldModel{
				Name:           witCatalogString(field.Name),
				ReferenceName:  witCatalogString(field.ReferenceName),
				URL:            witCatalogString(field.Url),
				AlwaysRequired: witCatalogBool(field.AlwaysRequired),
				HelpText:       witCatalogString(field.HelpText),
				DefaultValue:   witCatalogString(field.DefaultValue),
				AllowedValues:  allowed,
			})
		}
	}

	if in.States != nil {
		for _, state := range *in.States {
			out.States = append(out.States, workItemTypeStateModel{
				Name:     witCatalogString(state.Name),
				Color:    witCatalogString(state.Color),
				Category: witCatalogString(state.Category),
			})
		}
	}

	if in.Transitions != nil {
		// A map has no order; sort by source state so the plan is stable.
		sources := make([]string, 0, len(*in.Transitions))
		for from := range *in.Transitions {
			sources = append(sources, from)
		}
		sort.Strings(sources)
		for _, from := range sources {
			for _, transition := range (*in.Transitions)[from] {
				actions, d := workItemTypeStringList(transition.Actions)
				diags.Append(d...)
				out.Transitions = append(out.Transitions, workItemTypeTransitionModel{
					From:    types.StringValue(from),
					To:      witCatalogString(transition.To),
					Actions: actions,
				})
			}
		}
	}
	return out, diags
}

// workItemTypeStringList maps an API string slice to a list value: an empty
// list when the service returned none.
func workItemTypeStringList(in *[]string) (types.List, diag.Diagnostics) {
	values := []attr.Value{}
	if in != nil {
		for _, s := range *in {
			values = append(values, types.StringValue(s))
		}
	}
	return types.ListValue(types.StringType, values)
}
