package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildDefinitionRevisionsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildDefinitionRevisionsDataSource{}
)

// BuildDefinitionRevisionsDataSource is the framework data source for betterado_build_definition_revisions.
// It reads the change history of a build definition.
type BuildDefinitionRevisionsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildDefinitionRevisionsDataSource returns a new framework datasource.DataSource for betterado_build_definition_revisions.
func NewBuildDefinitionRevisionsDataSource() datasource.DataSource {
	return &BuildDefinitionRevisionsDataSource{}
}

type buildDefinitionRevisionsDataSourceModel struct {
	ID           types.String                  `tfsdk:"id"`
	ProjectID    types.String                  `tfsdk:"project_id"`
	DefinitionID types.Int64                   `tfsdk:"definition_id"`
	Revisions    []buildDefinitionRevisionsRow `tfsdk:"revisions"`
}

type buildDefinitionRevisionsRow struct {
	Revision        types.Int64  `tfsdk:"revision"`
	Name            types.String `tfsdk:"name"`
	ChangeType      types.String `tfsdk:"change_type"`
	ChangedDate     types.String `tfsdk:"changed_date"`
	ChangedByID     types.String `tfsdk:"changed_by_id"`
	ChangedByName   types.String `tfsdk:"changed_by_display_name"`
	ChangedByUnique types.String `tfsdk:"changed_by_unique_name"`
	Comment         types.String `tfsdk:"comment"`
	DefinitionURL   types.String `tfsdk:"definition_url"`
}

func (d *BuildDefinitionRevisionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_definition_revisions"
}

func (d *BuildDefinitionRevisionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the revision history of a build definition: who changed it, when, how and with which comment.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<definition_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the definition belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"definition_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the build definition.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"revisions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The revisions of the definition, in the order the service returns them (oldest first).",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"revision":                schema.Int64Attribute{Computed: true, Description: "The revision number."},
						"name":                    schema.StringAttribute{Computed: true, Description: "The name of the definition at this revision."},
						"change_type":             schema.StringAttribute{Computed: true, Description: "The type of change: `add`, `update` or `delete`."},
						"changed_date":            schema.StringAttribute{Computed: true, Description: "When the definition was changed (RFC 3339)."},
						"changed_by_id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity that changed the definition."},
						"changed_by_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity that changed the definition."},
						"changed_by_unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in address) of the identity that changed the definition."},
						"comment":                 schema.StringAttribute{Computed: true, Description: "The comment that came with the change."},
						"definition_url":          schema.StringAttribute{Computed: true, Description: "A link to the definition at this revision."},
					},
				},
			},
		},
	}
}

func (d *BuildDefinitionRevisionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_definition_revisions: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildDefinitionRevisionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definition_revisions Read: provider client not configured")
		return
	}
	var model buildDefinitionRevisionsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	list, err := d.client.BuildClient.GetDefinitionRevisions(ctx, build.GetDefinitionRevisionsArgs{
		Project:      converter.String(model.ProjectID.ValueString()),
		DefinitionId: converter.Int(int(model.DefinitionID.ValueInt64())),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading build definition revisions", err.Error())
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%d", model.ProjectID.ValueString(), model.DefinitionID.ValueInt64()))
	model.Revisions = buildDefinitionRevisionsFlatten(list)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildDefinitionRevisionsFlatten maps the API revisions to schema rows. The result is never nil so
// a definition with no history reads as an empty list.
func buildDefinitionRevisionsFlatten(list *[]build.BuildDefinitionRevision) []buildDefinitionRevisionsRow {
	rows := []buildDefinitionRevisionsRow{}
	if list == nil {
		return rows
	}
	for _, rev := range *list {
		row := buildDefinitionRevisionsRow{
			Revision:        build04Int64(rev.Revision),
			Name:            types.StringPointerValue(rev.Name),
			ChangeType:      build04StringOf(rev.ChangeType),
			ChangedDate:     build04Time(rev.ChangedDate),
			ChangedByID:     types.StringNull(),
			ChangedByName:   types.StringNull(),
			ChangedByUnique: types.StringNull(),
			Comment:         types.StringPointerValue(rev.Comment),
			DefinitionURL:   types.StringPointerValue(rev.DefinitionUrl),
		}
		if rev.ChangedBy != nil {
			row.ChangedByID = types.StringPointerValue(rev.ChangedBy.Id)
			row.ChangedByName = types.StringPointerValue(rev.ChangedBy.DisplayName)
			row.ChangedByUnique = types.StringPointerValue(rev.ChangedBy.UniqueName)
		}
		rows = append(rows, row)
	}
	return rows
}
