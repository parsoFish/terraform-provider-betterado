package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*ServiceEndpointPythonUploadResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointPythonUploadResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointPythonUploadResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointPythonUploadResource)(nil)
)

const (
	// serviceEndpointPythonUploadType is the endpoint type of a Python package
	// upload connection.
	serviceEndpointPythonUploadType = "externalPythonUploadFeed"
	// serviceEndpointPythonUploadNameKey is the data entry that holds the
	// repository name twine uploads to.
	serviceEndpointPythonUploadNameKey = "EndpointName"
	// serviceEndpointPythonUploadMaxNameLength is the longest repository name
	// the service accepts.
	serviceEndpointPythonUploadMaxNameLength = 50
)

// ServiceEndpointPythonUploadResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_python_upload.
type ServiceEndpointPythonUploadResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointPythonUploadResource returns a new resource.Resource.
func NewServiceEndpointPythonUploadResource() resource.Resource {
	return &ServiceEndpointPythonUploadResource{}
}

type serviceEndpointPythonUploadModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	RepositoryName      types.String `tfsdk:"repository_name"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
	PersonalAccessToken types.String `tfsdk:"personal_access_token"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (m serviceEndpointPythonUploadModel) common() sePythonFeedCommon {
	return sePythonFeedCommon{
		ID: m.ID, ProjectID: m.ProjectID, ServiceEndpointName: m.ServiceEndpointName,
		Description: m.Description, URL: m.URL, Username: m.Username, Password: m.Password,
		PersonalAccessToken: m.PersonalAccessToken, Authorization: m.Authorization,
	}
}

// withCommon returns the model with the shared fields replaced.
func (m serviceEndpointPythonUploadModel) withCommon(c sePythonFeedCommon) serviceEndpointPythonUploadModel {
	m.ID, m.ProjectID, m.ServiceEndpointName = c.ID, c.ProjectID, c.ServiceEndpointName
	m.Description, m.URL, m.Username, m.Password = c.Description, c.URL, c.Username, c.Password
	m.PersonalAccessToken, m.Authorization = c.PersonalAccessToken, c.Authorization
	return m
}

// endpoint converts the model to the provider-side shape.
func (m serviceEndpointPythonUploadModel) endpoint() seFeedRepoEndpoint {
	return sePythonFeedRepoEndpoint(serviceEndpointPythonUploadType, m.common(),
		map[string]string{serviceEndpointPythonUploadNameKey: m.RepositoryName.ValueString()})
}

func (r *ServiceEndpointPythonUploadResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_python_upload"
}

func (r *ServiceEndpointPythonUploadResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := sePythonFeedSchemaAttributes("The upload URL of the Python feed, `https://upload.pypi.org/legacy` for pypi.org.")
	attrs["repository_name"] = schema.StringAttribute{
		Required:    true,
		Description: "The unique repository name used for `twine upload`, at most 50 characters without spaces.",
		Validators: []validator.String{
			stringvalidator.LengthBetween(1, serviceEndpointPythonUploadMaxNameLength),
			stringvalidator.RegexMatches(sePythonFeedRepositoryNamePattern, "must not contain whitespace"),
		},
	}
	resp.Schema = schema.Schema{
		Description: "Manages a Python package upload Service Connection (a Python feed pipelines publish packages to) within Azure DevOps.",
		Attributes:  attrs,
	}
}

func (r *ServiceEndpointPythonUploadResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return sePythonFeedConfigValidators()
}

func (r *ServiceEndpointPythonUploadResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ServiceEndpointPythonUploadResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointPythonUploadModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, scheme, err := seFeedRepoCreate(ctx, r.client, plan.ProjectID.ValueString(), plan.endpoint())
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}

	plan.ID = types.StringValue(id)
	plan.Authorization = seFeedRepoAuthMap(ctx, scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointPythonUploadResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointPythonUploadModel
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

	state = state.withCommon(sePythonFeedApplyRead(ctx, state.common(), ep))
	state.RepositoryName = seFeedRepoReadData(ep, serviceEndpointPythonUploadNameKey)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>"
// (the project may be given by name). The password and the token are never
// returned by the API, so they are null after an import.
func (r *ServiceEndpointPythonUploadResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

func (r *ServiceEndpointPythonUploadResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointPythonUploadModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scheme, err := seFeedRepoUpdate(ctx, r.client, plan.ProjectID.ValueString(), state.ID.ValueString(), plan.endpoint())
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}

	plan.ID = state.ID
	plan.Authorization = seFeedRepoAuthMap(ctx, scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointPythonUploadResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointPythonUploadModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := seFeedRepoDelete(ctx, r.client, state.ProjectID.ValueString(), state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}
