package release

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// Ensure interface compliance.
var (
	_ datasource.DataSourceWithConfigure        = &releaseDefinitionEnvironmentsDataSource{}
	_ datasource.DataSourceWithConfigValidators = &releaseDefinitionEnvironmentsDataSource{}
)

// releaseDefinitionEnvironmentsGUID matches a GUID.
var releaseDefinitionEnvironmentsGUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// releaseDefinitionEnvironmentsDataSource is the data source for
// betterado_release_definition_environments.
type releaseDefinitionEnvironmentsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDefinitionEnvironmentsDataSource returns the
// betterado_release_definition_environments data source.
func NewReleaseDefinitionEnvironmentsDataSource() datasource.DataSource {
	return &releaseDefinitionEnvironmentsDataSource{}
}

type releaseDefinitionEnvironmentsItemModel struct {
	DefinitionEnvironmentID   types.Int64  `tfsdk:"definition_environment_id"`
	DefinitionEnvironmentName types.String `tfsdk:"definition_environment_name"`
	ReleaseDefinitionID       types.Int64  `tfsdk:"release_definition_id"`
	ReleaseDefinitionName     types.String `tfsdk:"release_definition_name"`
}

type releaseDefinitionEnvironmentsDataModel struct {
	ID              types.String                             `tfsdk:"id"`
	ProjectID       types.String                             `tfsdk:"project_id"`
	TaskGroupID     types.String                             `tfsdk:"task_group_id"`
	PropertyFilters []string                                 `tfsdk:"property_filters"`
	Environments    []releaseDefinitionEnvironmentsItemModel `tfsdk:"environments"`
}

func (d *releaseDefinitionEnvironmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition_environments"
}

func (d *releaseDefinitionEnvironmentsDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.AtLeastOneOf(path.MatchRoot("task_group_id"), path.MatchRoot("property_filters")),
	}
}

func (d *releaseDefinitionEnvironmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the release definition environments (stages) that use a task group, or that carry given " +
			"properties: the where-used view of a task group. At least one of task_group_id and property_filters is required, " +
			"as the service refuses the listing without a filter.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"task_group_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID (a GUID) of a task group; lists the environments that use it.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"property_filters": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Property names the environments must carry.",
				Validators:  []validator.List{listvalidator.SizeAtLeast(1), listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"environments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The matching environments.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"definition_environment_id":   schema.Int64Attribute{Computed: true, Description: "The ID of the environment in its release definition."},
						"definition_environment_name": schema.StringAttribute{Computed: true, Description: "The name of the environment (stage)."},
						"release_definition_id":       schema.Int64Attribute{Computed: true, Description: "The ID of the release definition the environment belongs to."},
						"release_definition_name":     schema.StringAttribute{Computed: true, Description: "The name of the release definition."},
					},
				},
			},
		},
	}
}

func (d *releaseDefinitionEnvironmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseReadsConfigureClient(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseDefinitionEnvironmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseReadsClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition_environments data source Read: provider client not configured")
		return
	}

	var model releaseDefinitionEnvironmentsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	args := releasereads.GetDefinitionEnvironmentsArgs{Project: &projectID}
	if !model.TaskGroupID.IsNull() {
		id, err := uuid.Parse(model.TaskGroupID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("task_group_id"), "Invalid GUID", fmt.Sprintf("%q is not a GUID: %s", model.TaskGroupID.ValueString(), err))
			return
		}
		args.TaskGroupID = &id
	}
	if len(model.PropertyFilters) > 0 {
		filters := model.PropertyFilters
		args.PropertyFilters = &filters
	}
	if args.TaskGroupID == nil && args.PropertyFilters == nil {
		resp.Diagnostics.AddError("Missing filter", "one of task_group_id and property_filters is required: the service refuses the listing without a filter")
		return
	}

	envs, err := d.client.ReleaseReadsClient.GetDefinitionEnvironments(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing release definition environments (project: %s): %+v", projectID, err))
		return
	}

	model.ID = releaseReadsStringValue(releaseDefinitionEnvironmentsID(projectID, model))
	model.Environments = flattenReleaseDefinitionEnvironments(envs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// releaseDefinitionEnvironmentsID is stable for the same arguments.
func releaseDefinitionEnvironmentsID(projectID string, model releaseDefinitionEnvironmentsDataModel) string {
	id := projectID
	if !model.TaskGroupID.IsNull() {
		id += "/taskgroup/" + model.TaskGroupID.ValueString()
	}
	for _, f := range model.PropertyFilters {
		id += "/property/" + f
	}
	return id
}

func flattenReleaseDefinitionEnvironments(in *[]releaseapi.DefinitionEnvironmentReference) []releaseDefinitionEnvironmentsItemModel {
	out := make([]releaseDefinitionEnvironmentsItemModel, 0)
	if in == nil {
		return out
	}
	for _, e := range *in {
		out = append(out, releaseDefinitionEnvironmentsItemModel{
			DefinitionEnvironmentID:   releaseReadsInt64(e.DefinitionEnvironmentId),
			DefinitionEnvironmentName: releaseReadsStringPtr(e.DefinitionEnvironmentName),
			ReleaseDefinitionID:       releaseReadsInt64(e.ReleaseDefinitionId),
			ReleaseDefinitionName:     releaseReadsStringPtr(e.ReleaseDefinitionName),
		})
	}
	return out
}
