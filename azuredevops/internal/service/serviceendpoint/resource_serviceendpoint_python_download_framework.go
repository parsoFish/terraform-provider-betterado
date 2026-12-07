package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*ServiceEndpointPythonDownloadResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointPythonDownloadResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointPythonDownloadResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointPythonDownloadResource)(nil)
)

// serviceEndpointPythonDownloadType is the endpoint type of a Python package
// download connection.
const serviceEndpointPythonDownloadType = "externalPythonDownloadFeed"

// ServiceEndpointPythonDownloadResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_python_download.
type ServiceEndpointPythonDownloadResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointPythonDownloadResource returns a new resource.Resource.
func NewServiceEndpointPythonDownloadResource() resource.Resource {
	return &ServiceEndpointPythonDownloadResource{}
}

type serviceEndpointPythonDownloadModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
	PersonalAccessToken types.String `tfsdk:"personal_access_token"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (m serviceEndpointPythonDownloadModel) common() sePythonFeedCommon {
	return sePythonFeedCommon(m)
}

func sePythonDownloadFromCommon(c sePythonFeedCommon) serviceEndpointPythonDownloadModel {
	return serviceEndpointPythonDownloadModel(c)
}

func (r *ServiceEndpointPythonDownloadResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_python_download"
}

func (r *ServiceEndpointPythonDownloadResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Python package download Service Connection (a Python feed pipelines install packages from) within Azure DevOps.",
		Attributes:  sePythonFeedSchemaAttributes("The download URL of the Python feed."),
	}
}

func (r *ServiceEndpointPythonDownloadResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return sePythonFeedConfigValidators()
}

func (r *ServiceEndpointPythonDownloadResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *ServiceEndpointPythonDownloadResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointPythonDownloadModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, scheme, err := seFeedRepoCreate(ctx, r.client, plan.ProjectID.ValueString(),
		sePythonFeedRepoEndpoint(serviceEndpointPythonDownloadType, plan.common(), nil))
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}

	plan.ID = types.StringValue(id)
	plan.Authorization = seFeedRepoAuthMap(ctx, scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointPythonDownloadResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointPythonDownloadModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := seFeedRepoGet(ctx, r.client, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	if ep == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state = sePythonDownloadFromCommon(sePythonFeedApplyRead(ctx, state.common(), ep))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>"
// (the project may be given by name). The password and the token are never
// returned by the API, so they are null after an import.
func (r *ServiceEndpointPythonDownloadResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

func (r *ServiceEndpointPythonDownloadResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointPythonDownloadModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scheme, err := seFeedRepoUpdate(ctx, r.client, plan.ProjectID.ValueString(), state.ID.ValueString(),
		sePythonFeedRepoEndpoint(serviceEndpointPythonDownloadType, plan.common(), nil))
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}

	plan.ID = state.ID
	plan.Authorization = seFeedRepoAuthMap(ctx, scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointPythonDownloadResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointPythonDownloadModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := seFeedRepoDelete(ctx, r.client, state.ProjectID.ValueString(), state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}
