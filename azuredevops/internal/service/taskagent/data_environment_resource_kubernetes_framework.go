package taskagent

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*EnvironmentResourceKubernetesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*EnvironmentResourceKubernetesDataSource)(nil)
)

// EnvironmentResourceKubernetesDataSource is the data source for
// betterado_environment_resource_kubernetes.
type EnvironmentResourceKubernetesDataSource struct {
	client *client.AggregatedClient
}

// NewEnvironmentResourceKubernetesDataSource returns a new data source for
// betterado_environment_resource_kubernetes.
func NewEnvironmentResourceKubernetesDataSource() datasource.DataSource {
	return &EnvironmentResourceKubernetesDataSource{}
}

// environmentResourceKubernetesDataModel is the Terraform model of the data source.
type environmentResourceKubernetesDataModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	EnvironmentID     types.Int64  `tfsdk:"environment_id"`
	ResourceID        types.Int64  `tfsdk:"resource_id"`
	Name              types.String `tfsdk:"name"`
	Namespace         types.String `tfsdk:"namespace"`
	ClusterName       types.String `tfsdk:"cluster_name"`
	ServiceEndpointID types.String `tfsdk:"service_endpoint_id"`
	Tags              types.Set    `tfsdk:"tags"`
	Type              types.String `tfsdk:"type"`
	CreatedBy         types.String `tfsdk:"created_by"`
	CreatedOn         types.String `tfsdk:"created_on"`
	LastModifiedBy    types.String `tfsdk:"last_modified_by"`
	LastModifiedOn    types.String `tfsdk:"last_modified_on"`
}

func (d *EnvironmentResourceKubernetesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_resource_kubernetes"
}

func (d *EnvironmentResourceKubernetesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to access an existing Kubernetes resource of an Azure DevOps Environment, by resource_id or by name.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("The ID of the Kubernetes resource."),
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators:  []validator.String{environmentResourceKubernetesUUIDValidator("project_id")},
			},
			"environment_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the environment that holds the Kubernetes resource.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"resource_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the Kubernetes resource to look up. Exactly one of resource_id and name must be set.",
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
					int64validator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the Kubernetes resource. Exactly one of resource_id and name must be set.",
				Validators: []validator.String{
					environmentNonBlankValidator(),
					stringvalidator.ExactlyOneOf(path.MatchRoot("resource_id")),
				},
			},
			"namespace":           computedString("The Kubernetes namespace."),
			"cluster_name":        computedString("The Kubernetes cluster name."),
			"service_endpoint_id": computedString("The ID of the service endpoint (Kubernetes service connection)."),
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags of the Kubernetes resource.",
			},
			"type":             computedString("The environment resource type returned by the service (kubernetes)."),
			"created_by":       computedString("The display name of the identity that created the Kubernetes resource."),
			"created_on":       computedString("The creation time of the Kubernetes resource (RFC 3339, UTC)."),
			"last_modified_by": computedString("The display name of the identity that last modified the Kubernetes resource."),
			"last_modified_on": computedString("The last modification time of the Kubernetes resource (RFC 3339, UTC)."),
		},
	}
}

func (d *EnvironmentResourceKubernetesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *EnvironmentResourceKubernetesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model environmentResourceKubernetesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	environmentID := int(model.EnvironmentID.ValueInt64())

	var resourceID int
	if !model.ResourceID.IsNull() && !model.ResourceID.IsUnknown() {
		resourceID = int(model.ResourceID.ValueInt64())
	} else {
		id, err := d.findResourceIDByName(ctx, projectID, environmentID, model.Name.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Kubernetes environment resource not found", err.Error())
			return
		}
		resourceID = id
	}

	fetched, err := d.client.TaskAgentClient.GetKubernetesResource(ctx, taskagent.GetKubernetesResourceArgs{
		Project:       &projectID,
		EnvironmentId: &environmentID,
		ResourceId:    &resourceID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Kubernetes environment resource not found",
				fmt.Sprintf("no Kubernetes resource %d in environment %d of project %s", resourceID, environmentID, projectID))
			return
		}
		resp.Diagnostics.AddError("Error reading Kubernetes environment resource",
			fmt.Sprintf("reading Kubernetes resource %d in environment %d of project %s: %+v", resourceID, environmentID, projectID, err))
		return
	}
	if fetched == nil {
		resp.Diagnostics.AddError("Error reading Kubernetes environment resource",
			fmt.Sprintf("the service returned no body for Kubernetes resource %d", resourceID))
		return
	}

	shared := environmentResourceKubernetesModel{
		ID:            types.StringValue(strconv.Itoa(resourceID)),
		ProjectID:     model.ProjectID,
		EnvironmentID: model.EnvironmentID,
		Name:          model.Name,
	}
	resp.Diagnostics.Append(applyEnvironmentResourceKubernetes(ctx, &shared, fetched)...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = shared.ID
	model.ResourceID = types.Int64Value(int64(resourceID))
	model.EnvironmentID = shared.EnvironmentID
	model.Name = shared.Name
	model.Namespace = shared.Namespace
	model.ClusterName = shared.ClusterName
	model.ServiceEndpointID = shared.ServiceEndpointID
	model.Tags = shared.Tags
	model.Type = shared.Type
	model.CreatedBy = shared.CreatedBy
	model.CreatedOn = shared.CreatedOn
	model.LastModifiedBy = shared.LastModifiedBy
	model.LastModifiedOn = shared.LastModifiedOn

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// findResourceIDByName looks a Kubernetes resource up by name among the resource references of
// the environment. The name must match exactly one Kubernetes resource.
func (d *EnvironmentResourceKubernetesDataSource) findResourceIDByName(ctx context.Context, projectID string, environmentID int, name string) (int, error) {
	env, err := d.client.TaskAgentClient.GetEnvironmentById(ctx, taskagent.GetEnvironmentByIdArgs{
		EnvironmentId: &environmentID,
		Project:       &projectID,
		Expands:       &environmentExpandResources,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return 0, fmt.Errorf("environment %d not found in project %s", environmentID, projectID)
		}
		return 0, fmt.Errorf("reading environment %d in project %s: %w", environmentID, projectID, err)
	}

	kubernetes := taskagent.EnvironmentResourceTypeValues.Kubernetes
	var matches []int
	if env != nil && env.Resources != nil {
		for _, ref := range *env.Resources {
			if ref.Id == nil || ref.Name == nil || ref.Type == nil {
				continue
			}
			if *ref.Type == kubernetes && *ref.Name == name {
				matches = append(matches, *ref.Id)
			}
		}
	}
	switch len(matches) {
	case 0:
		return 0, fmt.Errorf("no Kubernetes resource named %q in environment %d of project %s", name, environmentID, projectID)
	case 1:
		return matches[0], nil
	default:
		return 0, fmt.Errorf("%d Kubernetes resources named %q in environment %d of project %s; look it up by resource_id",
			len(matches), name, environmentID, projectID)
	}
}
