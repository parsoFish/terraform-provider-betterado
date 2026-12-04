package core

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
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
	_ datasource.DataSource              = (*ProjectPropertiesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectPropertiesDataSource)(nil)
)

// ProjectPropertiesDataSource is the terraform-plugin-framework implementation of
// the betterado_project_properties data source.
type ProjectPropertiesDataSource struct {
	client *client.AggregatedClient
}

// NewProjectPropertiesDataSource returns a new datasource.DataSource.
func NewProjectPropertiesDataSource() datasource.DataSource {
	return &ProjectPropertiesDataSource{}
}

// projectPropertiesDataSourceModel is the Terraform state model for the betterado_project_properties data source.
type projectPropertiesDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Keys       types.Set    `tfsdk:"keys"`
	Properties types.Map    `tfsdk:"properties"`
}

func (d *ProjectPropertiesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_properties"
}

func (d *ProjectPropertiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the properties of an Azure DevOps project: the process template, " +
			"source-control flags, team count and default team set by the service, project tags and custom properties.",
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
			"keys": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Property names to read; `*` and `?` wildcards are supported. All properties are read when unset.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Map of property name to value. Non-string values are rendered as text.",
			},
		},
	}
}

func (d *ProjectPropertiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProjectPropertiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectPropertiesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, err := uuid.Parse(model.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project_id", err.Error())
		return
	}

	args := adocore.GetProjectPropertiesArgs{ProjectId: &projectID}
	if !model.Keys.IsNull() && !model.Keys.IsUnknown() {
		var keys []string
		resp.Diagnostics.Append(model.Keys.ElementsAs(ctx, &keys, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		args.Keys = &keys
	}

	props, err := d.client.CoreClient.GetProjectProperties(d.client.Ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("project not found", fmt.Sprintf("project %s does not exist", projectID))
			return
		}
		resp.Diagnostics.AddError("reading project properties", err.Error())
		return
	}

	values, diags := types.MapValueFrom(ctx, types.StringType, projectPropertiesToMap(props))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID.String())
	model.Properties = values
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
