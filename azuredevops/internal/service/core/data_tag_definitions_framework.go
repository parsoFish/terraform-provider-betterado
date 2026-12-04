package core

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TagDefinitionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TagDefinitionsDataSource)(nil)
)

// TagDefinitionsDataSource is the terraform-plugin-framework implementation of
// data.betterado_tag_definitions.
type TagDefinitionsDataSource struct {
	client *client.AggregatedClient
}

// NewTagDefinitionsDataSource returns a new datasource.DataSource for data.betterado_tag_definitions.
func NewTagDefinitionsDataSource() datasource.DataSource {
	return &TagDefinitionsDataSource{}
}

type tagDefinitionsDataModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	IncludeInactive types.Bool   `tfsdk:"include_inactive"`
	Tags            types.List   `tfsdk:"tags"`
}

type tagDefinitionItemModel struct {
	ID     types.String `tfsdk:"id"`
	Name   types.String `tfsdk:"name"`
	Active types.Bool   `tfsdk:"active"`
}

var tagDefinitionItemAttrTypes = map[string]attr.Type{
	"id":     types.StringType,
	"name":   types.StringType,
	"active": types.BoolType,
}

func (d *TagDefinitionsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_tag_definitions"
}

func (d *TagDefinitionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the tag definitions of the Tagging service in the scope of a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project whose tag definitions are listed.",
				Validators:  []validator.String{stringvalidator.RegexMatches(tagDefinitionUUIDPattern, "must be a valid UUID")},
			},
			"include_inactive": schema.BoolAttribute{
				Optional:    true,
				Description: "Also list the inactive tag definitions. Defaults to `false`.",
			},
			"tags": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The tag definitions of the project.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":     schema.StringAttribute{Computed: true, Description: "The id of the tag definition."},
						"name":   schema.StringAttribute{Computed: true, Description: "The name of the tag definition."},
						"active": schema.BoolAttribute{Computed: true, Description: "Whether the tag definition is active."},
					},
				},
			},
		},
	}
}

func (d *TagDefinitionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TagDefinitionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model tagDefinitionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope, err := uuid.Parse(model.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project_id", err.Error())
		return
	}

	tags, err := d.client.TaggingClient.ListTags(ctx, scope, model.IncludeInactive.ValueBool())
	if err != nil {
		resp.Diagnostics.AddError("listing tag definitions", err.Error())
		return
	}

	items := make([]tagDefinitionItemModel, 0, len(tags))
	for _, tag := range tags {
		item := tagDefinitionItemModel{
			ID:     types.StringNull(),
			Name:   types.StringPointerValue(tag.Name),
			Active: types.BoolPointerValue(tag.Active),
		}
		if tag.Id != nil {
			item.ID = types.StringValue(tag.Id.String())
		}
		items = append(items, item)
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: tagDefinitionItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(scope.String())
	model.Tags = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
