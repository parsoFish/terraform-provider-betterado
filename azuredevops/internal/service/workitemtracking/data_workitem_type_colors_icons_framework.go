package workitemtracking

// data_workitem_type_colors_icons_framework.go — terraform-plugin-framework
// implementation of the betterado_workitem_type_colors_icons data source (the
// colours, icons and state colours of every work item type of a project, as
// served by the three bulk lookup routes).

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witcoloricon"
)

var (
	_ datasource.DataSource              = (*WorkItemTypeColorsIconsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTypeColorsIconsDataSource)(nil)
)

// WorkItemTypeColorsIconsDataSource is the data source for betterado_workitem_type_colors_icons.
type WorkItemTypeColorsIconsDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeColorsIconsDataSource returns the work item type colours and icons data source.
func NewWorkItemTypeColorsIconsDataSource() datasource.DataSource {
	return &WorkItemTypeColorsIconsDataSource{}
}

type workItemTypeColorsIconsDSModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectName types.String `tfsdk:"project_name"`
	Icons       types.List   `tfsdk:"colors_and_icons"`
	Colors      types.List   `tfsdk:"type_colors"`
	StateColors types.List   `tfsdk:"state_colors"`
}

type workItemTypeColorIconDSIcon struct {
	WorkItemTypeName types.String `tfsdk:"work_item_type_name"`
	Color            types.String `tfsdk:"color"`
	Icon             types.String `tfsdk:"icon"`
}

type workItemTypeColorIconDSColor struct {
	WorkItemTypeName types.String `tfsdk:"work_item_type_name"`
	PrimaryColor     types.String `tfsdk:"primary_color"`
	SecondaryColor   types.String `tfsdk:"secondary_color"`
}

type workItemTypeColorIconDSStates struct {
	WorkItemTypeName types.String `tfsdk:"work_item_type_name"`
	States           types.List   `tfsdk:"states"`
}

var (
	workItemTypeColorIconDSIconTypes = map[string]attr.Type{
		"work_item_type_name": types.StringType,
		"color":               types.StringType,
		"icon":                types.StringType,
	}
	workItemTypeColorIconDSColorTypes = map[string]attr.Type{
		"work_item_type_name": types.StringType,
		"primary_color":       types.StringType,
		"secondary_color":     types.StringType,
	}
	workItemTypeColorIconDSStatesTypes = map[string]attr.Type{
		"work_item_type_name": types.StringType,
		"states":              types.ListType{ElemType: types.ObjectType{AttrTypes: workItemTypeStateDSItemTypes}},
	}
)

func (d *WorkItemTypeColorsIconsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_type_colors_icons"
}

func (d *WorkItemTypeColorsIconsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the colours, icons and state colours of every work item type of a project in one lookup. The service answers by project name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, the project name as configured.",
			},
			"project_name": witTypeDSRequiredText("The name of the project. The service does not accept the project ID here."),
			"colors_and_icons": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The colour and icon of each work item type.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"work_item_type_name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
						"color":               schema.StringAttribute{Computed: true, Description: "The colour of the work item type as a hexadecimal code."},
						"icon":                schema.StringAttribute{Computed: true, Description: "The identifier of the work item type icon, for example `icon_insect`."},
					},
				},
			},
			"type_colors": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The primary and secondary colour of each work item type.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"work_item_type_name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
						"primary_color":       schema.StringAttribute{Computed: true, Description: "The primary colour as a hexadecimal code."},
						"secondary_color":     schema.StringAttribute{Computed: true, Description: "The secondary colour as a hexadecimal code."},
					},
				},
			},
			"state_colors": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The state colours of each work item type.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"work_item_type_name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
						"states": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The states of the work item type.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"name":     schema.StringAttribute{Computed: true, Description: "The name of the state."},
									"color":    schema.StringAttribute{Computed: true, Description: "The colour of the state as a hexadecimal code."},
									"category": schema.StringAttribute{Computed: true, Description: "The category of the state."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemTypeColorsIconsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witTypeDSConfigure(req, resp)
}

func (d *WorkItemTypeColorsIconsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.WitColorIconClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_type_colors_icons data source Read: provider client not configured")
		return
	}

	var model workItemTypeColorsIconsDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	const name = "betterado_workitem_type_colors_icons"
	project := model.ProjectName.ValueString()
	args := &witcoloricon.ProjectArgs{ProjectName: &project}
	lookup := d.client.WitColorIconClient

	icons, err := lookup.GetWorkItemTypeColorAndIcons(ctx, args)
	if err != nil {
		witTypeDSReadError(&resp.Diagnostics, name, "colours and icons of project "+project, err)
		return
	}
	colors, err := lookup.GetWorkItemTypeColors(ctx, args)
	if err != nil {
		witTypeDSReadError(&resp.Diagnostics, name, "type colours of project "+project, err)
		return
	}
	stateColors, err := lookup.GetWorkItemStateColors(ctx, args)
	if err != nil {
		witTypeDSReadError(&resp.Diagnostics, name, "state colours of project "+project, err)
		return
	}

	iconItems := []workItemTypeColorIconDSIcon{}
	if icons != nil {
		for _, i := range *icons {
			iconItems = append(iconItems, workItemTypeColorIconDSIcon{
				WorkItemTypeName: witTypeDSString(i.WorkItemTypeName),
				Color:            witTypeDSString(i.Color),
				Icon:             witTypeDSString(i.Icon),
			})
		}
	}
	colorItems := []workItemTypeColorIconDSColor{}
	if colors != nil {
		for _, c := range *colors {
			colorItems = append(colorItems, workItemTypeColorIconDSColor{
				WorkItemTypeName: witTypeDSString(c.WorkItemTypeName),
				PrimaryColor:     witTypeDSString(c.PrimaryColor),
				SecondaryColor:   witTypeDSString(c.SecondaryColor),
			})
		}
	}
	stateItems := []workItemTypeColorIconDSStates{}
	if stateColors != nil && stateColors.WorkItemTypeStateColors != nil {
		for _, typeStates := range *stateColors.WorkItemTypeStateColors {
			states := []workItemTypeStateDSItem{}
			if typeStates.StateColors != nil {
				for _, s := range *typeStates.StateColors {
					states = append(states, workItemTypeStateDSItem{
						Name:     witTypeDSString(s.Name),
						Color:    witTypeDSString(s.Color),
						Category: witTypeDSString(s.Category),
					})
				}
			}
			stateList, diags := witTypeDSObjectList(ctx, workItemTypeStateDSItemTypes, states)
			resp.Diagnostics.Append(diags...)
			stateItems = append(stateItems, workItemTypeColorIconDSStates{
				WorkItemTypeName: witTypeDSString(typeStates.WorkItemTypeName),
				States:           stateList,
			})
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	var diags diag.Diagnostics
	model.Icons, diags = witTypeDSObjectList(ctx, workItemTypeColorIconDSIconTypes, iconItems)
	resp.Diagnostics.Append(diags...)
	model.Colors, diags = witTypeDSObjectList(ctx, workItemTypeColorIconDSColorTypes, colorItems)
	resp.Diagnostics.Append(diags...)
	model.StateColors, diags = witTypeDSObjectList(ctx, workItemTypeColorIconDSStatesTypes, stateItems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
