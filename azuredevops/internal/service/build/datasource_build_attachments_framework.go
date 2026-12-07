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
	_ datasource.DataSource              = &BuildAttachmentsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildAttachmentsDataSource{}
)

// BuildAttachmentsDataSource is the framework data source for betterado_build_attachments. It
// reads the attachments of one type that a run's tasks added to its timeline.
type BuildAttachmentsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildAttachmentsDataSource returns a new framework datasource.DataSource for betterado_build_attachments.
func NewBuildAttachmentsDataSource() datasource.DataSource {
	return &BuildAttachmentsDataSource{}
}

type buildAttachmentsDataSourceModel struct {
	ID          types.String         `tfsdk:"id"`
	ProjectID   types.String         `tfsdk:"project_id"`
	BuildID     types.Int64          `tfsdk:"build_id"`
	Type        types.String         `tfsdk:"type"`
	Attachments []buildAttachmentRow `tfsdk:"attachments"`
}

type buildAttachmentRow struct {
	Name types.String `tfsdk:"name"`
	URL  types.String `tfsdk:"url"`
}

func (d *BuildAttachmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_attachments"
}

func (d *BuildAttachmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the attachments of one type that the tasks of a run (a build) added to it. " +
			"The attachment types are chosen by the tasks that upload them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<build_id>/<type>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the run belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the run.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The type of the attachments to read, for example `Distributedtask.Core.Summary`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"attachments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The attachments of that type, empty when there are none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{Computed: true, Description: "The name of the attachment."},
						"url":  schema.StringAttribute{Computed: true, Description: "The URL of the attachment's content."},
					},
				},
			},
		},
	}
}

func (d *BuildAttachmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_attachments: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildAttachmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_attachments Read: provider client not configured")
		return
	}
	var model buildAttachmentsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	list, err := d.client.BuildClient.GetAttachments(ctx, build.GetAttachmentsArgs{
		Project: converter.String(model.ProjectID.ValueString()),
		BuildId: converter.Int(int(model.BuildID.ValueInt64())),
		Type:    converter.String(model.Type.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading build attachments", err.Error())
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%d/%s", model.ProjectID.ValueString(), model.BuildID.ValueInt64(), model.Type.ValueString()))
	model.Attachments = buildAttachmentsFlatten(list)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildAttachmentsFlatten maps the API attachments to schema rows. The result is never nil so an
// empty list reads as an empty list.
func buildAttachmentsFlatten(list *[]build.Attachment) []buildAttachmentRow {
	rows := []buildAttachmentRow{}
	if list == nil {
		return rows
	}
	for _, a := range *list {
		rows = append(rows, buildAttachmentRow{Name: types.StringPointerValue(a.Name), URL: build04LinkHref(a.Links, "self")})
	}
	return rows
}
