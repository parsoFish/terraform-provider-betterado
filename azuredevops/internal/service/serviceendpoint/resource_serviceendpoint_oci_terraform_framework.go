package serviceendpoint

import (
	"context"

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
	_ resource.Resource                = (*ServiceEndpointOCITerraformResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointOCITerraformResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointOCITerraformResource)(nil)
)

const (
	// serviceEndpointOCITerraformType is the endpoint type of an OCI for Terraform service connection.
	serviceEndpointOCITerraformType = "OracleCloudInfrastructureServiceEndpoint"
	// serviceEndpointOCITerraformScheme is the authorization scheme OCI connections use (none: the credentials are endpoint data).
	serviceEndpointOCITerraformScheme = "None"
	// serviceEndpointOCITerraformFixedURL is the fixed server URL the type declares.
	serviceEndpointOCITerraformFixedURL = "https://www.oracle.com/cloud/sign-in.html"
)

// ServiceEndpointOCITerraformResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_oci_terraform.
type ServiceEndpointOCITerraformResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointOCITerraformResource returns a new resource.Resource.
func NewServiceEndpointOCITerraformResource() resource.Resource {
	return &ServiceEndpointOCITerraformResource{}
}

type serviceEndpointOCITerraformModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	User                types.String `tfsdk:"user"`
	Tenancy             types.String `tfsdk:"tenancy"`
	Region              types.String `tfsdk:"region"`
	Fingerprint         types.String `tfsdk:"fingerprint"`
	PrivateKey          types.String `tfsdk:"private_key"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointOCITerraformResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_oci_terraform"
}

func (r *ServiceEndpointOCITerraformResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an OCI for Terraform (Oracle Cloud Infrastructure) Service Connection within Azure DevOps. The endpoint type is contributed by a marketplace extension that must be installed in the organisation.",
		Attributes: se28Merge(se28ResourceBase(), map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Computed:      true,
				Description:   "The server URL. The endpoint type declares a fixed value, which the service assigns.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"user": schema.StringAttribute{
				Required:    true,
				Description: "The OCID of the OCI user.",
				Validators:  se28NonEmpty(),
			},
			"tenancy": schema.StringAttribute{
				Required:    true,
				Description: "The OCID of the OCI tenancy.",
				Validators:  se28NonEmpty(),
			},
			"region": schema.StringAttribute{
				Required:    true,
				Description: "The OCI region, for example `us-ashburn-1`.",
				Validators:  se28NonEmpty(),
			},
			"fingerprint": schema.StringAttribute{
				Required:    true,
				Description: "The fingerprint of the OCI API signing key.",
				Validators:  se28NonEmpty(),
			},
			"private_key": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The OCI API signing private key. The service never returns it.",
				Validators:  se28NonEmpty(),
			},
		}),
	}
}

func (r *ServiceEndpointOCITerraformResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := se28ConfigureResource(req, resp); c != nil {
		r.client = c
	}
}

// expand builds the wire shape from a plan.
func (m serviceEndpointOCITerraformModel) expand() (se28Endpoint, error) {
	projectID, err := se28ParseProjectID(m.ProjectID)
	if err != nil {
		return se28Endpoint{}, err
	}
	return se28Endpoint{
		ProjectID:   projectID,
		Type:        serviceEndpointOCITerraformType,
		Scheme:      serviceEndpointOCITerraformScheme,
		Name:        m.ServiceEndpointName.ValueString(),
		Description: m.Description.ValueString(),
		URL:         serviceEndpointOCITerraformFixedURL,
		Data: map[string]string{
			"user":        m.User.ValueString(),
			"tenancy":     m.Tenancy.ValueString(),
			"region":      m.Region.ValueString(),
			"fingerprint": m.Fingerprint.ValueString(),
			"privatekey":  m.PrivateKey.ValueString(),
		},
	}, nil
}

func (r *ServiceEndpointOCITerraformResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointOCITerraformModel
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
	plan.URL = types.StringValue(serviceEndpointOCITerraformFixedURL)
	plan.Authorization = se28AuthMap(ctx, e.Scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointOCITerraformResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointOCITerraformModel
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
	user, returned := se28ReadData(ep, "user")
	state.User = se28KeepOrRead(state.User, user, returned)
	tenancy, returned := se28ReadData(ep, "tenancy")
	state.Tenancy = se28KeepOrRead(state.Tenancy, tenancy, returned)
	region, returned := se28ReadData(ep, "region")
	state.Region = se28KeepOrRead(state.Region, region, returned)
	fingerprint, returned := se28ReadData(ep, "fingerprint")
	state.Fingerprint = se28KeepOrRead(state.Fingerprint, fingerprint, returned)
	// private_key is never returned: the state value stays.
	state.Authorization = se28AuthMap(ctx, se28SchemeOf(ep))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServiceEndpointOCITerraformResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointOCITerraformModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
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
	plan.URL = types.StringValue(serviceEndpointOCITerraformFixedURL)
	plan.Authorization = se28AuthMap(ctx, e.Scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointOCITerraformResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointOCITerraformModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := se28Delete(ctx, r.client, state.ID, state.ProjectID); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>"
// (the project may be given by name). The private key is never returned by the service.
func (r *ServiceEndpointOCITerraformResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
