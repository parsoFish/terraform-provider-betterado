package taskagent

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*EnvironmentsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*EnvironmentsDataSource)(nil)
)

const (
	// environmentsPageSize is the page size asked of the environments list.
	environmentsPageSize = 200
	// environmentsMaxPages bounds the paging loop so a service that never stops returning a token cannot hang a plan.
	environmentsMaxPages = 1000
)

// EnvironmentsDataSource is the terraform-plugin-framework data source for
// betterado_environments.
type EnvironmentsDataSource struct {
	client *client.AggregatedClient
}

// NewEnvironmentsDataSource returns a new framework data source for betterado_environments.
func NewEnvironmentsDataSource() datasource.DataSource {
	return &EnvironmentsDataSource{}
}

// environmentsDataModel is the tfsdk model for the betterado_environments data source.
type environmentsDataModel struct {
	ID           types.String            `tfsdk:"id"`
	ProjectID    types.String            `tfsdk:"project_id"`
	Name         types.String            `tfsdk:"name"`
	Environments []environmentsItemModel `tfsdk:"environments"`
}

// environmentsItemModel is one environment of the list.
type environmentsItemModel struct {
	ID             types.Int64  `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	CreatedBy      types.String `tfsdk:"created_by"`
	CreatedOn      types.String `tfsdk:"created_on"`
	LastModifiedBy types.String `tfsdk:"last_modified_by"`
	LastModifiedOn types.String `tfsdk:"last_modified_on"`
}

func (d *EnvironmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environments"
}

func (d *EnvironmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the pipeline environments of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source (the project id, followed by the name filter when one is set).",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the environments the service matches to this name.",
				Validators:  []validator.String{environmentNonBlankValidator()},
			},
			"environments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The environments of the project, ordered by id.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the environment.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the environment.",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "The description of the environment.",
						},
						"created_by": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the identity that created the environment.",
						},
						"created_on": schema.StringAttribute{
							Computed:    true,
							Description: "The creation time of the environment (RFC 3339, UTC).",
						},
						"last_modified_by": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the identity that last modified the environment.",
						},
						"last_modified_on": schema.StringAttribute{
							Computed:    true,
							Description: "The last modification time of the environment (RFC 3339, UTC).",
						},
					},
				},
			},
		},
	}
}

func (d *EnvironmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *EnvironmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model environmentsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	id := projectID
	var name *string
	if !model.Name.IsNull() && !model.Name.IsUnknown() {
		name = converter.String(model.Name.ValueString())
		id = fmt.Sprintf("%s/%s", projectID, *name)
	}

	envs, err := d.listAll(ctx, projectID, name)
	if err != nil {
		resp.Diagnostics.AddError("Error reading environments",
			fmt.Sprintf("listing the environments of project %s: %+v", projectID, err))
		return
	}

	model.ID = types.StringValue(id)
	model.Environments = flattenEnvironmentsList(envs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listAll follows the continuation token until the service has returned every page.
func (d *EnvironmentsDataSource) listAll(ctx context.Context, projectID string, name *string) ([]taskagent.EnvironmentInstance, error) {
	var all []taskagent.EnvironmentInstance
	var token *string
	for page := 0; page < environmentsMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		response, err := d.client.TaskAgentClient.GetEnvironments(d.client.Ctx, taskagent.GetEnvironmentsArgs{
			Project:           &projectID,
			Name:              name,
			ContinuationToken: token,
			Top:               converter.Int(environmentsPageSize),
		})
		if err != nil {
			return nil, err
		}
		if response == nil {
			return nil, fmt.Errorf("the service returned no environment list")
		}
		all = append(all, response.Value...)
		if response.ContinuationToken == "" {
			return all, nil
		}
		if token != nil && *token == response.ContinuationToken {
			return nil, fmt.Errorf("the service returned the continuation token %q twice", response.ContinuationToken)
		}
		token = converter.String(response.ContinuationToken)
	}
	return nil, fmt.Errorf("more than %d pages of environments", environmentsMaxPages)
}

// flattenEnvironmentsList converts the API environments, ordered by id so the list is stable between reads.
func flattenEnvironmentsList(envs []taskagent.EnvironmentInstance) []environmentsItemModel {
	items := make([]environmentsItemModel, 0, len(envs))
	for _, env := range envs {
		items = append(items, environmentsItemModel{
			ID:             int64Ptr(env.Id),
			Name:           stringPtr(env.Name),
			Description:    types.StringValue(converter.ToString(env.Description, "")),
			CreatedBy:      flattenEnvironmentIdentity(env.CreatedBy),
			CreatedOn:      flattenEnvironmentTime(env.CreatedOn),
			LastModifiedBy: flattenEnvironmentIdentity(env.LastModifiedBy),
			LastModifiedOn: flattenEnvironmentTime(env.LastModifiedOn),
		})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].ID.ValueInt64() < items[j].ID.ValueInt64() })
	return items
}
