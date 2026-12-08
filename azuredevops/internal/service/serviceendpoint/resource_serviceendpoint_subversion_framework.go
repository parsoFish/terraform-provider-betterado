package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServiceEndpointSubversionResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointSubversionResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointSubversionResource)(nil)
)

const (
	// serviceEndpointSubversionType is the endpoint type of a Subversion connection.
	serviceEndpointSubversionType = "subversion"
	// Data entries of a Subversion endpoint.
	serviceEndpointSubversionAcceptKey = "acceptUntrustedCerts"
	serviceEndpointSubversionRealmKey  = "realmName"
)

// ServiceEndpointSubversionResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_subversion.
type ServiceEndpointSubversionResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointSubversionResource returns a new resource.Resource.
func NewServiceEndpointSubversionResource() resource.Resource {
	return &ServiceEndpointSubversionResource{}
}

type serviceEndpointSubversionModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	AcceptUntrustedCert types.Bool   `tfsdk:"accept_untrusted_certs"`
	RealmName           types.String `tfsdk:"realm_name"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

// endpoint converts the model to the provider-side shape.
func (m serviceEndpointSubversionModel) endpoint() seFeedRepoEndpoint {
	return seFeedRepoEndpoint{
		Type:        serviceEndpointSubversionType,
		Name:        m.ServiceEndpointName.ValueString(),
		Description: m.Description.ValueString(),
		URL:         m.URL.ValueString(),
		Data: map[string]string{
			serviceEndpointSubversionAcceptKey: strconv.FormatBool(m.AcceptUntrustedCert.ValueBool()),
			serviceEndpointSubversionRealmKey:  m.RealmName.ValueString(),
		},
		Scheme: seFeedRepoSchemeUsernamePassword,
		AuthParams: map[string]string{
			"username": m.Username.ValueString(),
			"password": m.Password.ValueString(),
		},
	}
}

func (r *ServiceEndpointSubversionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_subversion"
}

func (r *ServiceEndpointSubversionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Subversion Service Connection within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{validate.UUIDString()},
				Description:   "The ID of the project.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(seFeedRepoDefaultDescription),
				Description: "The Service Endpoint description. Defaults to `Managed by Terraform`.",
			},
			"url": schema.StringAttribute{
				Required:    true,
				Description: "The Subversion repository URL, for instance `https://svnserver/repo` or `svn://svnserver:3690/repositories/myrepo`. For an additional connection used for Subversion externals, the scheme, host and port only.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"accept_untrusted_certs": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Accept self-signed SSL server certificates without installing them (the `--trust-server-cert` option of `svn`). Defaults to `false`.",
			},
			"realm_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The realm name, the authentication namespace the Subversion repository uses to pick an identity database. Required by the service when the connection is an additional one for Subversion externals.",
			},
			"username": schema.StringAttribute{
				Required:    true,
				Description: "The username to connect with.",
			},
			"password": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The password to connect with. The API never returns it, so it is null after an import.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The authorization scheme the service recorded (`UsernamePassword`).",
			},
		},
	}
}

func (r *ServiceEndpointSubversionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ServiceEndpointSubversionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointSubversionModel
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

func (r *ServiceEndpointSubversionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointSubversionModel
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

	state = seSubversionApplyRead(ctx, state, ep)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// seSubversionApplyRead copies what the API returns onto the state. The
// password is never returned and stays as it is in state.
func seSubversionApplyRead(ctx context.Context, state serviceEndpointSubversionModel, ep *serviceendpoint.ServiceEndpoint) serviceEndpointSubversionModel {
	if ep.Name != nil {
		state.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		state.Description = types.StringValue(*ep.Description)
	}
	if ep.Url != nil {
		state.URL = types.StringValue(*ep.Url)
	}
	state.AcceptUntrustedCert = types.BoolValue(strings.EqualFold(seFeedRepoReadData(ep, serviceEndpointSubversionAcceptKey).ValueString(), "true"))
	state.RealmName = types.StringValue(seFeedRepoReadData(ep, serviceEndpointSubversionRealmKey).ValueString())
	state.Username = seFeedRepoReadParam(ep, "username")
	state.Authorization = seFeedRepoAuthMap(ctx, seFeedRepoReadScheme(ep))
	return state
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>"
// (the project may be given by name). The password is never returned by the
// API, so it is null after an import.
func (r *ServiceEndpointSubversionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

func (r *ServiceEndpointSubversionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointSubversionModel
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

func (r *ServiceEndpointSubversionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointSubversionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := seFeedRepoDelete(ctx, r.client, state.ProjectID.ValueString(), state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}
