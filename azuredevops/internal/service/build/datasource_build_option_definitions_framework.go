package build

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildOptionDefinitionsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildOptionDefinitionsDataSource{}
)

// buildOptionDefinitionsOrgID is the data source ID when no project is given.
const buildOptionDefinitionsOrgID = "organization"

// BuildOptionDefinitionsDataSource is the framework data source for betterado_build_option_definitions.
// It reads the catalogue of build options (GetBuildOptionDefinitions): the options a build
// definition can switch on through its `option` blocks, with the inputs each one takes.
type BuildOptionDefinitionsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildOptionDefinitionsDataSource returns a new framework datasource.DataSource for betterado_build_option_definitions.
func NewBuildOptionDefinitionsDataSource() datasource.DataSource {
	return &BuildOptionDefinitionsDataSource{}
}

type buildOptionDefinitionsModel struct {
	ID        types.String                      `tfsdk:"id"`
	ProjectID types.String                      `tfsdk:"project_id"`
	Name      types.String                      `tfsdk:"name"`
	Options   []buildOptionDefinitionsOptionRow `tfsdk:"options"`
}

type buildOptionDefinitionsOptionRow struct {
	ID          types.String                     `tfsdk:"id"`
	Name        types.String                     `tfsdk:"name"`
	Description types.String                     `tfsdk:"description"`
	Ordinal     types.Int64                      `tfsdk:"ordinal"`
	Groups      []buildOptionDefinitionsGroupRow `tfsdk:"groups"`
	Inputs      []buildOptionDefinitionsInputRow `tfsdk:"inputs"`
}

type buildOptionDefinitionsGroupRow struct {
	Name        types.String `tfsdk:"name"`
	DisplayName types.String `tfsdk:"display_name"`
	IsExpanded  types.Bool   `tfsdk:"is_expanded"`
}

type buildOptionDefinitionsInputRow struct {
	Name         types.String `tfsdk:"name"`
	Label        types.String `tfsdk:"label"`
	Type         types.String `tfsdk:"type"`
	DefaultValue types.String `tfsdk:"default_value"`
	GroupName    types.String `tfsdk:"group_name"`
	Required     types.Bool   `tfsdk:"required"`
	VisibleRule  types.String `tfsdk:"visible_rule"`
	Options      types.Map    `tfsdk:"options"`
	Help         types.Map    `tfsdk:"help"`
}

func (d *BuildOptionDefinitionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_option_definitions"
}

func (d *BuildOptionDefinitionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the catalogue of build options: the optional behaviours a build definition can enable " +
			"through an `option` block, with the inputs each one takes. Use it to find the `definition_id` of an option.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID when `project_id` is set, otherwise `organization`.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of a project. The catalogue is the same in every project; set it to read through a project's route.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Restricts the result to the option with exactly this name. A name no option carries is an error.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"options": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The build options, in the service's order.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.StringAttribute{Computed: true, Description: "The ID of the option: the `definition_id` of an `option` block."},
						"name":        schema.StringAttribute{Computed: true, Description: "The name of the option."},
						"description": schema.StringAttribute{Computed: true, Description: "What the option does."},
						"ordinal":     schema.Int64Attribute{Computed: true, Description: "The relative order in which the option is applied."},
						"groups": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The input groups of the option.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"name":         schema.StringAttribute{Computed: true, Description: "The internal name of the group."},
									"display_name": schema.StringAttribute{Computed: true, Description: "The name of the group in the web UI."},
									"is_expanded":  schema.BoolAttribute{Computed: true, Description: "Whether the group starts expanded in the web UI."},
								},
							},
						},
						"inputs": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The inputs of the option, the keys of an `option` block's `inputs`.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"name":          schema.StringAttribute{Computed: true, Description: "The name of the input."},
									"label":         schema.StringAttribute{Computed: true, Description: "The label of the input in the web UI."},
									"type":          schema.StringAttribute{Computed: true, Description: "The type of the input value, for example `boolean` or `pickList`."},
									"default_value": schema.StringAttribute{Computed: true, Description: "The default value."},
									"group_name":    schema.StringAttribute{Computed: true, Description: "The name of the group the input belongs to."},
									"required":      schema.BoolAttribute{Computed: true, Description: "Whether the input must have a value."},
									"visible_rule":  schema.StringAttribute{Computed: true, Description: "The rule that decides whether the input is shown in the web UI."},
									"options":       schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The values a pick-list input offers."},
									"help":          schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Help text of the input."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *BuildOptionDefinitionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := build05Client(req.ProviderData, "betterado_build_option_definitions")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *BuildOptionDefinitionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_option_definitions Read: provider client not configured")
		return
	}
	var model buildOptionDefinitionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := build.GetBuildOptionDefinitionsArgs{}
	id := buildOptionDefinitionsOrgID
	if project := model.ProjectID.ValueString(); project != "" {
		args.Project = converter.String(project)
		id = project
	}
	list, err := d.client.BuildClient.GetBuildOptionDefinitions(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build option definitions", err.Error())
		return
	}
	var options []build.BuildOptionDefinition
	if list != nil {
		options = *list
	}

	if name := model.Name.ValueString(); name != "" {
		var matched []build.BuildOptionDefinition
		for _, o := range options {
			if o.Name != nil && *o.Name == name {
				matched = append(matched, o)
			}
		}
		if len(matched) == 0 {
			resp.Diagnostics.AddError("Build option not found", "No build option is named "+name+".")
			return
		}
		options = matched
		id += "/" + name
	}

	rows, diags := buildOptionDefinitionsFlatten(options)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Options = rows
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildOptionDefinitionsFlatten maps the options to schema rows; it never returns a nil slice, so
// an empty catalogue reads as an empty list.
func buildOptionDefinitionsFlatten(options []build.BuildOptionDefinition) ([]buildOptionDefinitionsOptionRow, diag.Diagnostics) {
	var diags diag.Diagnostics
	rows := make([]buildOptionDefinitionsOptionRow, 0, len(options))
	for _, o := range options {
		row := buildOptionDefinitionsOptionRow{
			ID:          types.StringNull(),
			Name:        types.StringPointerValue(o.Name),
			Description: types.StringPointerValue(o.Description),
			Ordinal:     build05Int64(o.Ordinal),
			Groups:      []buildOptionDefinitionsGroupRow{},
			Inputs:      []buildOptionDefinitionsInputRow{},
		}
		if o.Id != nil {
			row.ID = types.StringValue(o.Id.String())
		}
		if o.Groups != nil {
			for _, g := range *o.Groups {
				row.Groups = append(row.Groups, buildOptionDefinitionsGroupRow{
					Name:        types.StringPointerValue(g.Name),
					DisplayName: types.StringPointerValue(g.DisplayName),
					IsExpanded:  types.BoolPointerValue(g.IsExpanded),
				})
			}
		}
		if o.Inputs != nil {
			for _, in := range *o.Inputs {
				inRow := buildOptionDefinitionsInputRow{
					Name:         types.StringPointerValue(in.Name),
					Label:        types.StringPointerValue(in.Label),
					Type:         types.StringNull(),
					DefaultValue: types.StringPointerValue(in.DefaultValue),
					GroupName:    types.StringPointerValue(in.GroupName),
					Required:     types.BoolPointerValue(in.Required),
					VisibleRule:  types.StringPointerValue(in.VisibleRule),
				}
				if in.Type != nil {
					inRow.Type = types.StringValue(string(*in.Type))
				}
				var d diag.Diagnostics
				inRow.Options, d = build05StringMap(in.Options)
				diags.Append(d...)
				inRow.Help, d = build05StringMap(in.Help)
				diags.Append(d...)
				row.Inputs = append(row.Inputs, inRow)
			}
		}
		rows = append(rows, row)
	}
	return rows, diags
}
