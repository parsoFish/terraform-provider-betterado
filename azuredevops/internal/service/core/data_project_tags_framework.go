package core

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectTagsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectTagsDataSource)(nil)
)

// ProjectTagsDataSource is the terraform-plugin-framework implementation of
// the betterado_project_tags data source.
type ProjectTagsDataSource struct {
	client *client.AggregatedClient
}

// NewProjectTagsDataSource returns a new datasource.DataSource.
func NewProjectTagsDataSource() datasource.DataSource {
	return &ProjectTagsDataSource{}
}

// projectTagsDataSourceModel is the Terraform state model for the betterado_project_tags data source.
type projectTagsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Tags      types.Set    `tfsdk:"tags"`
}

func (d *ProjectTagsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_tags"
}

func (d *ProjectTagsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the tags of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The UUID of the project.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
						"must be a valid UUID",
					),
				},
			},
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tag names set on the project.",
			},
		},
	}
}

func (d *ProjectTagsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProjectTagsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectTagsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, err := uuid.Parse(model.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project_id", err.Error())
		return
	}

	props, err := d.client.CoreClient.GetProjectProperties(d.client.Ctx, adocore.GetProjectPropertiesArgs{
		ProjectId: &projectID,
		Keys:      &[]string{projectTagsKeyPrefix + "*"},
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("project not found", fmt.Sprintf("project %s does not exist", projectID))
			return
		}
		resp.Diagnostics.AddError("reading project tags", err.Error())
		return
	}

	tags, diags := types.SetValueFrom(ctx, types.StringType, projectTagsFromProperties(props))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID.String())
	model.Tags = tags
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
