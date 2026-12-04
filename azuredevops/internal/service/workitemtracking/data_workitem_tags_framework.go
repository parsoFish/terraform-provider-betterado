package workitemtracking

// data_workitem_tags_framework.go — terraform-plugin-framework implementation
// of the betterado_workitem_tags data source: the tags defined in a project.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &WorkItemTagsDataSource{}
	_ datasource.DataSourceWithConfigure = &WorkItemTagsDataSource{}
)

// WorkItemTagsDataSource is the data source for betterado_workitem_tags.
type WorkItemTagsDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTagsDataSource returns the work item tags data source.
func NewWorkItemTagsDataSource() datasource.DataSource {
	return &WorkItemTagsDataSource{}
}

type workItemTagsModel struct {
	ID        types.String           `tfsdk:"id"`
	ProjectID types.String           `tfsdk:"project_id"`
	Tags      []workItemTagsTagModel `tfsdk:"tags"`
}

type workItemTagsTagModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	LastUpdated types.String `tfsdk:"last_updated"`
	URL         types.String `tfsdk:"url"`
}

func (d *WorkItemTagsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_tags"
}

func (d *WorkItemTagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the work item tags defined in a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, the project ID.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace")},
			},
			"tags": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The tags of the project, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the tag.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the tag.",
						},
						"last_updated": schema.StringAttribute{
							Computed:    true,
							Description: "When the tag was last used or updated, as an RFC 3339 timestamp.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "The REST URL of the tag.",
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemTagsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witCatalogClient(req, resp)
}

func (d *WorkItemTagsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_tags data source Read: provider client not configured")
		return
	}

	var model workItemTagsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := strings.TrimSpace(model.ProjectID.ValueString())
	tags, err := d.client.WorkItemTrackingClient.GetTags(d.client.Ctx, workitemtracking.GetTagsArgs{Project: &project})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing work item tags of project %q: %+v", project, err))
		return
	}

	model.ID = types.StringValue(project)
	model.Tags = []workItemTagsTagModel{}
	if tags != nil {
		for _, tag := range *tags {
			flat := workItemTagsTagModel{
				ID:          types.StringNull(),
				Name:        witCatalogString(tag.Name),
				LastUpdated: types.StringNull(),
				URL:         witCatalogString(tag.Url),
			}
			if tag.Id != nil {
				flat.ID = types.StringValue(tag.Id.String())
			}
			if tag.LastUpdated != nil {
				flat.LastUpdated = types.StringValue(tag.LastUpdated.Time.UTC().Format(time.RFC3339Nano))
			}
			model.Tags = append(model.Tags, flat)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
