package taskagent

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*EnvironmentResourceKubernetes)(nil)
	_ resource.ResourceWithConfigure   = (*EnvironmentResourceKubernetes)(nil)
	_ resource.ResourceWithImportState = (*EnvironmentResourceKubernetes)(nil)
)

// requiresReplaceSetModifier forces replacement when a Set attribute changes.
type requiresReplaceSetModifier struct{}

func requiresReplaceSet() planmodifier.Set { return requiresReplaceSetModifier{} }
func (requiresReplaceSetModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (requiresReplaceSetModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (requiresReplaceSetModifier) PlanModifySet(_ context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// EnvironmentResourceKubernetes is the terraform-plugin-framework implementation of
// betterado_environment_resource_kubernetes.
type EnvironmentResourceKubernetes struct {
	client *client.AggregatedClient
}

// NewEnvironmentResourceKubernetesResource returns a new resource.Resource for
// betterado_environment_resource_kubernetes.
func NewEnvironmentResourceKubernetesResource() resource.Resource {
	return &EnvironmentResourceKubernetes{}
}

// environmentResourceKubernetesModel is the Terraform state model.
type environmentResourceKubernetesModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	EnvironmentID     types.Int64  `tfsdk:"environment_id"`
	ServiceEndpointID types.String `tfsdk:"service_endpoint_id"`
	Name              types.String `tfsdk:"name"`
	Namespace         types.String `tfsdk:"namespace"`
	ClusterName       types.String `tfsdk:"cluster_name"`
	Tags              types.Set    `tfsdk:"tags"`
	Type              types.String `tfsdk:"type"`
	CreatedBy         types.String `tfsdk:"created_by"`
	CreatedOn         types.String `tfsdk:"created_on"`
	LastModifiedBy    types.String `tfsdk:"last_modified_by"`
	LastModifiedOn    types.String `tfsdk:"last_modified_on"`
}

func (r *EnvironmentResourceKubernetes) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_environment_resource_kubernetes"
}

func (r *EnvironmentResourceKubernetes) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Kubernetes resource within an Azure DevOps Environment.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators:  []validator.String{environmentResourceKubernetesUUIDValidator("project_id")},
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"environment_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the environment.",
				PlanModifiers: []planmodifier.Int64{
					requiresReplaceInt64(),
				},
			},
			"service_endpoint_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the service endpoint (Kubernetes service connection).",
				Validators:  []validator.String{environmentResourceKubernetesUUIDValidator("service_endpoint_id")},
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the Kubernetes resource.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"namespace": schema.StringAttribute{
				Required:    true,
				Description: "The Kubernetes namespace.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"cluster_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     defaultString(""),
				Description: "The Kubernetes cluster name.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"tags": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Description: "Tags to assign to the Kubernetes resource.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
				PlanModifiers: []planmodifier.Set{
					requiresReplaceSet(),
				},
			},
			"type": schema.StringAttribute{
				Computed:      true,
				Description:   "The environment resource type returned by the service (kubernetes).",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the identity that created the Kubernetes resource.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "The creation time of the Kubernetes resource (RFC 3339, UTC).",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"last_modified_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the identity that last modified the Kubernetes resource.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"last_modified_on": schema.StringAttribute{
				Computed:      true,
				Description:   "The last modification time of the Kubernetes resource (RFC 3339, UTC).",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
		},
	}
}

func (r *EnvironmentResourceKubernetes) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.client = agg
}

func (r *EnvironmentResourceKubernetes) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model environmentResourceKubernetesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceEndpointID, err := uuid.Parse(model.ServiceEndpointID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service_endpoint_id",
			fmt.Sprintf("parse service_endpoint_id as UUID: %+v", err))
		return
	}

	tags, diags := expandStringSetAttr(ctx, model.Tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	environmentID := int(model.EnvironmentID.ValueInt64())

	created, err := r.client.TaskAgentClient.AddKubernetesResourcExistingEndpoint(r.client.Ctx,
		taskagent.AddKubernetesResourceArgsExistingEndpoint{
			CreateParameters: &taskagent.KubernetesResourceCreateParametersExistingEndpoint{
				ClusterName:       converter.String(model.ClusterName.ValueString()),
				Name:              converter.String(model.Name.ValueString()),
				Namespace:         converter.String(model.Namespace.ValueString()),
				Tags:              &tags,
				ServiceEndpointId: &serviceEndpointID,
			},
			Project:       &projectID,
			EnvironmentId: &environmentID,
		})
	if err != nil {
		resp.Diagnostics.AddError("Error creating Kubernetes environment resource",
			fmt.Sprintf("creating Kubernetes resource in Azure DevOps: %+v", err))
		return
	}

	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating Kubernetes environment resource",
			"the service accepted the Kubernetes resource but returned no id")
		return
	}

	// State is built from the create response itself: a read straight after the write can
	// still return a stale or missing object.
	plannedTags, plannedClusterName := model.Tags, model.ClusterName
	model.ID = types.StringValue(strconv.Itoa(*created.Id))
	resp.Diagnostics.Append(applyEnvironmentResourceKubernetes(ctx, &model, created)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Fields the create response leaves out keep the value that was written.
	if created.Tags == nil && !plannedTags.IsNull() && !plannedTags.IsUnknown() {
		model.Tags = plannedTags
	}
	if created.ClusterName == nil {
		model.ClusterName = plannedClusterName
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *EnvironmentResourceKubernetes) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model environmentResourceKubernetesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Update is not used — all attributes are ForceNew/RequiresReplace, so any change destroys and recreates.
func (r *EnvironmentResourceKubernetes) Update(ctx context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update not supported",
		"betterado_environment_resource_kubernetes does not support in-place updates; all attributes require resource replacement.")
}

func (r *EnvironmentResourceKubernetes) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model environmentResourceKubernetesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resourceID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid resource ID",
			fmt.Sprintf("parse resource ID: %+v", err))
		return
	}

	projectID := model.ProjectID.ValueString()
	environmentID := int(model.EnvironmentID.ValueInt64())

	if err := r.client.TaskAgentClient.DeleteKubernetesResource(r.client.Ctx,
		taskagent.DeleteKubernetesResourceArgs{
			Project:       &projectID,
			EnvironmentId: &environmentID,
			ResourceId:    &resourceID,
		}); err != nil {
		resp.Diagnostics.AddError("Error deleting Kubernetes environment resource",
			fmt.Sprintf("deleting Kubernetes resource: %+v", err))
	}
}

// readIntoModel fetches the Kubernetes resource by ID and populates model fields.
// If the resource is not found (404), model.ID is set to null (triggers removal).
func (r *EnvironmentResourceKubernetes) readIntoModel(ctx context.Context, model *environmentResourceKubernetesModel) diag.Diagnostics {
	var diags diag.Diagnostics

	resourceID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid resource ID", fmt.Sprintf("parse resource ID: %+v", err))
		return diags
	}

	projectID := model.ProjectID.ValueString()
	environmentID := int(model.EnvironmentID.ValueInt64())

	fetched, err := r.client.TaskAgentClient.GetKubernetesResource(r.client.Ctx,
		taskagent.GetKubernetesResourceArgs{
			Project:       &projectID,
			EnvironmentId: &environmentID,
			ResourceId:    &resourceID,
		})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			model.ID = types.StringNull()
			return diags
		}
		diags.AddError("Error reading Kubernetes environment resource",
			fmt.Sprintf("looking up Kubernetes resource with ID %d in environment %d project %s: %v",
				resourceID, environmentID, projectID, err))
		return diags
	}

	diags.Append(applyEnvironmentResourceKubernetes(ctx, model, fetched)...)
	return diags
}

// applyEnvironmentResourceKubernetes copies an API Kubernetes resource into the model. Computed
// fields the API did not send become "" so that state never holds an unknown value.
func applyEnvironmentResourceKubernetes(ctx context.Context, model *environmentResourceKubernetesModel, fetched *taskagent.KubernetesResource) diag.Diagnostics {
	var diags diag.Diagnostics

	if fetched.Name != nil {
		model.Name = types.StringValue(*fetched.Name)
	}
	if fetched.Namespace != nil {
		model.Namespace = types.StringValue(*fetched.Namespace)
	}
	model.ClusterName = types.StringValue(converter.ToString(fetched.ClusterName, ""))

	if fetched.ServiceEndpointId != nil {
		model.ServiceEndpointID = types.StringValue(fetched.ServiceEndpointId.String())
	}

	if fetched.EnvironmentReference != nil && fetched.EnvironmentReference.Id != nil {
		model.EnvironmentID = types.Int64Value(int64(*fetched.EnvironmentReference.Id))
	}

	if fetched.Tags != nil {
		tagVals := make([]string, len(*fetched.Tags))
		copy(tagVals, *fetched.Tags)
		tagSet, d := flattenStringSetAttr(ctx, tagVals)
		diags.Append(d...)
		model.Tags = tagSet
	} else {
		model.Tags = types.SetValueMust(types.StringType, []attr.Value{})
	}

	model.Type = types.StringValue("")
	if fetched.Type != nil {
		model.Type = types.StringValue(string(*fetched.Type))
	}
	model.CreatedBy = flattenEnvironmentIdentity(fetched.CreatedBy)
	model.CreatedOn = flattenEnvironmentTime(fetched.CreatedOn)
	model.LastModifiedBy = flattenEnvironmentIdentity(fetched.LastModifiedBy)
	model.LastModifiedOn = flattenEnvironmentTime(fetched.LastModifiedOn)

	return diags
}

// ImportState imports a Kubernetes resource by "<project_id>/<environment_id>/<resource_id>".
func (r *EnvironmentResourceKubernetes) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, environmentID, resourceID, err := parseEnvironmentResourceKubernetesImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("expected <project_id>/<environment_id>/<resource_id>, got %q: %v", req.ID, err))
		return
	}

	model := environmentResourceKubernetesModel{
		ID:            types.StringValue(strconv.Itoa(resourceID)),
		ProjectID:     types.StringValue(projectID),
		EnvironmentID: types.Int64Value(int64(environmentID)),
	}
	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if model.ID.IsNull() {
		resp.Diagnostics.AddError("Kubernetes environment resource not found",
			fmt.Sprintf("no Kubernetes resource %d in environment %d of project %s", resourceID, environmentID, projectID))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// parseEnvironmentResourceKubernetesImportID splits "<project_id>/<environment_id>/<resource_id>".
func parseEnvironmentResourceKubernetesImportID(id string) (string, int, int, error) {
	parts := strings.Split(id, "/")
	if len(parts) != 3 {
		return "", 0, 0, fmt.Errorf("want 3 parts separated by '/', got %d", len(parts))
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		return "", 0, 0, fmt.Errorf("project_id %q is not a UUID", parts[0])
	}
	environmentID, err := strconv.Atoi(parts[1])
	if err != nil || environmentID < 0 {
		return "", 0, 0, fmt.Errorf("environment_id %q is not a non-negative integer", parts[1])
	}
	resourceID, err := strconv.Atoi(parts[2])
	if err != nil || resourceID < 0 {
		return "", 0, 0, fmt.Errorf("resource_id %q is not a non-negative integer", parts[2])
	}
	return parts[0], environmentID, resourceID, nil
}

// environmentResourceKubernetesUUIDPattern matches a canonical UUID.
var environmentResourceKubernetesUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// environmentResourceKubernetesUUIDValidator rejects a value that is not a UUID.
func environmentResourceKubernetesUUIDValidator(attrName string) validator.String {
	return stringvalidator.RegexMatches(environmentResourceKubernetesUUIDPattern, attrName+" must be a UUID")
}

// expandStringSetAttr converts a types.Set of strings to a []string.
func expandStringSetAttr(ctx context.Context, s types.Set) ([]string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if s.IsNull() || s.IsUnknown() {
		return []string{}, diags
	}
	var elems []string
	diags.Append(s.ElementsAs(ctx, &elems, false)...)
	return elems, diags
}

// flattenStringSetAttr converts a []string to a types.Set.
func flattenStringSetAttr(_ context.Context, vals []string) (types.Set, diag.Diagnostics) {
	elems := make([]attr.Value, len(vals))
	for i, v := range vals {
		elems[i] = types.StringValue(v)
	}
	return types.SetValue(types.StringType, elems)
}
