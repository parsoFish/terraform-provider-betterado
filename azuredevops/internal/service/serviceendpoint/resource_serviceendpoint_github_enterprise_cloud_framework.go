package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServiceEndpointGitHubEnterpriseCloudResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointGitHubEnterpriseCloudResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointGitHubEnterpriseCloudResource)(nil)
)

const (
	// serviceEndpointGitHubEnterpriseCloudType is the endpoint type of a GitHub Enterprise Cloud with data residency service connection.
	serviceEndpointGitHubEnterpriseCloudType = "githubproximapipelines"
	// serviceEndpointGitHubEnterpriseCloudSchemeOAuth2 authorizes through an OAuth configuration.
	serviceEndpointGitHubEnterpriseCloudSchemeOAuth2 = "OAuth2"
	// serviceEndpointGitHubEnterpriseCloudSchemeApp is the scheme of an endpoint
	// authorized through the Azure Pipelines GitHub App installed on a GitHub
	// organisation. The service accepts such an endpoint only with an installation
	// ID and signature minted by the interactive installation handshake, so
	// Terraform reads one (an import) but never creates one.
	serviceEndpointGitHubEnterpriseCloudSchemeApp = "InstallationToken"
)

// ServiceEndpointGitHubEnterpriseCloudResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_github_enterprise_cloud.
type ServiceEndpointGitHubEnterpriseCloudResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointGitHubEnterpriseCloudResource returns a new resource.Resource.
func NewServiceEndpointGitHubEnterpriseCloudResource() resource.Resource {
	return &ServiceEndpointGitHubEnterpriseCloudResource{}
}

type serviceEndpointGitHubEnterpriseCloudModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointName  types.String `tfsdk:"service_endpoint_name"`
	Description          types.String `tfsdk:"description"`
	URL                  types.String `tfsdk:"url"`
	InstallationName     types.String `tfsdk:"installation_name"`
	OAuthConfigurationID types.String `tfsdk:"oauth_configuration_id"`
	Authorization        types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointGitHubEnterpriseCloudResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_github_enterprise_cloud"
}

func (r *ServiceEndpointGitHubEnterpriseCloudResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a GitHub Enterprise Cloud with data residency Service Connection within Azure DevOps, authorized through an OAuth configuration. The OAuth grant itself is completed interactively in Azure DevOps.",
		Attributes: se28Merge(se28ResourceBase(), map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Required:    true,
				Description: "The URL of the GitHub Enterprise Cloud tenant, in the form `https://SUBDOMAIN.ghe.com`.",
				Validators:  se28NonEmpty(),
			},
			"installation_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the GitHub organisation whose Azure Pipelines GitHub App installation authorizes the endpoint. Set only on an endpoint that was authorized through the app in Azure DevOps (for example one that was imported); empty otherwise.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"oauth_configuration_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the OAuth configuration (see `betterado_serviceendpoint_oauth_configuration`) the endpoint authorizes through (scheme OAuth2).",
				Validators:  se28NonEmpty(),
			},
		}),
	}
}

func (r *ServiceEndpointGitHubEnterpriseCloudResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := se28ConfigureResource(req, resp); c != nil {
		r.client = c
	}
}

// expand builds the wire shape from a plan.
func (m serviceEndpointGitHubEnterpriseCloudModel) expand() (se28Endpoint, error) {
	projectID, err := se28ParseProjectID(m.ProjectID)
	if err != nil {
		return se28Endpoint{}, err
	}
	return se28Endpoint{
		ProjectID:   projectID,
		Type:        serviceEndpointGitHubEnterpriseCloudType,
		Scheme:      serviceEndpointGitHubEnterpriseCloudSchemeOAuth2,
		Name:        m.ServiceEndpointName.ValueString(),
		Description: m.Description.ValueString(),
		URL:         m.URL.ValueString(),
		AuthParams: map[string]string{
			"ConfigurationId": m.OAuthConfigurationID.ValueString(),
			"AccessToken":     "",
		},
	}, nil
}

func (r *ServiceEndpointGitHubEnterpriseCloudResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointGitHubEnterpriseCloudModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := plan.expand()
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint", err.Error())
		return
	}
	id, err := se28Create(ctx, r.client, e)
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}
	// State is built from the plan and the write's own response, not from a read.
	plan.ID = id
	plan.InstallationName = types.StringValue("")
	plan.Authorization = se28AuthMap(ctx, e.Scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointGitHubEnterpriseCloudResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointGitHubEnterpriseCloudModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ep, err := se28Read(ctx, r.client, state.ID, state.ProjectID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	if ep == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ServiceEndpointName = se28KeepOrString(state.ServiceEndpointName, ep.Name)
	state.Description = se28KeepOrString(state.Description, ep.Description)
	state.URL = se28KeepOrString(state.URL, ep.Url)
	// installation_name is returned for the app scheme; oauth_configuration_id for both.
	installationName, _ := se28ReadParam(ep, "installationName")
	state.InstallationName = types.StringValue(installationName)
	if id, returned := se28ReadParam(ep, "ConfigurationId"); returned && id != "" {
		state.OAuthConfigurationID = types.StringValue(id)
	}
	state.Authorization = se28AuthMap(ctx, se28SchemeOf(ep))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServiceEndpointGitHubEnterpriseCloudResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointGitHubEnterpriseCloudModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.InstallationName.ValueString() != "" {
		resp.Diagnostics.AddError("Cannot update a GitHub App endpoint",
			fmt.Sprintf("The endpoint is authorized through the GitHub App installation of %q; Terraform can only update an endpoint that authorizes through an OAuth configuration. Change it in Azure DevOps.",
				state.InstallationName.ValueString()))
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}
	e, err := plan.expand()
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint", err.Error())
		return
	}
	if err := se28Update(ctx, r.client, id, e); err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}
	plan.ID = state.ID
	plan.InstallationName = state.InstallationName
	plan.Authorization = se28AuthMap(ctx, e.Scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointGitHubEnterpriseCloudResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointGitHubEnterpriseCloudModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := se28Delete(ctx, r.client, state.ID, state.ProjectID); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>"
// (the project may be given by name).
func (r *ServiceEndpointGitHubEnterpriseCloudResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
