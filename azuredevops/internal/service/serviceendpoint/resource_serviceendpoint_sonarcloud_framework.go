package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServiceEndpointSonarCloudResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointSonarCloudResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointSonarCloudResource)(nil)
)

const (
	// serviceEndpointSonarCloudType is the Azure DevOps endpoint type of a
	// SonarCloud service connection, contributed by the SonarCloud marketplace
	// extension.
	serviceEndpointSonarCloudType = "sonarcloud"
	// serviceEndpointSonarCloudURL is the fixed address of the SonarCloud service.
	serviceEndpointSonarCloudURL = "https://sonarcloud.io"
	// serviceEndpointSonarCloudScheme is the authorization scheme of the connection.
	serviceEndpointSonarCloudScheme = "Token"
	// serviceEndpointSonarCloudDefaultDescription is the description applied when none is configured.
	serviceEndpointSonarCloudDefaultDescription = "Managed by Terraform"
	// serviceEndpointSonarCloudMaxDescription is the longest description the service accepts.
	serviceEndpointSonarCloudMaxDescription = 1024
)

var (
	serviceEndpointSonarCloudUUIDPattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	serviceEndpointSonarCloudNonBlankPattern = regexp.MustCompile(`\S`)
)

// ServiceEndpointSonarCloudResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_sonarcloud.
type ServiceEndpointSonarCloudResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointSonarCloudResource returns a new resource.Resource.
func NewServiceEndpointSonarCloudResource() resource.Resource {
	return &ServiceEndpointSonarCloudResource{}
}

type serviceEndpointSonarCloudModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	Token               types.String `tfsdk:"token"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointSonarCloudResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_sonarcloud"
}

func (r *ServiceEndpointSonarCloudResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a SonarCloud Service Connection within Azure DevOps. The connection type is contributed by the SonarCloud marketplace extension, which must be installed in the organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceEndpointSonarCloudUUIDPattern, "must be a UUID"),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceEndpointSonarCloudNonBlankPattern, "must not be empty or only whitespace"),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(serviceEndpointSonarCloudDefaultDescription),
				Description: "The Service Endpoint description.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(serviceEndpointSonarCloudMaxDescription),
				},
			},
			"token": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "Authentication Token generated through SonarCloud (go to My Account > Security > Generate Tokens). The service never returns it, so an imported connection shows it as a change on the first plan.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceEndpointSonarCloudNonBlankPattern, "must not be empty or only whitespace"),
				},
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme and parameters.",
			},
		},
	}
}

func (r *ServiceEndpointSonarCloudResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// seSonarCloudBuildEndpoint builds the API object for a plan. id is nil on create.
func seSonarCloudBuildEndpoint(plan *serviceEndpointSonarCloudModel, projectID uuid.UUID, id *uuid.UUID) *serviceendpoint.ServiceEndpoint {
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()
	return &serviceendpoint.ServiceEndpoint{
		Id:          id,
		Name:        converter.String(name),
		Owner:       converter.String("library"),
		Description: converter.String(description),
		Type:        converter.String(serviceEndpointSonarCloudType),
		Url:         converter.String(serviceEndpointSonarCloudURL),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Parameters: &map[string]string{"apitoken": plan.Token.ValueString()},
			Scheme:     converter.String(serviceEndpointSonarCloudScheme),
		},
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(name),
				Description:      converter.String(description),
			},
		},
	}
}

func seSonarCloudAuthMap(ctx context.Context, scheme string) types.Map {
	m, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"scheme": scheme})
	return m
}

func (r *ServiceEndpointSonarCloudResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointSonarCloudModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("project_id"), "Invalid project ID", err.Error())
		return
	}

	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: seSonarCloudBuildEndpoint(&plan, projectID, nil),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating SonarCloud service endpoint", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating SonarCloud service endpoint", "The service returned no endpoint.")
		return
	}

	// State is built from the plan and the ID the write returned: no read is issued
	// after the write, so a stale read cannot contradict what was applied.
	plan.ID = types.StringValue(created.Id.String())
	plan.Authorization = seSonarCloudAuthMap(ctx, serviceEndpointSonarCloudScheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointSonarCloudResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointSonarCloudModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID in state", err.Error())
		return
	}
	projectID := state.ProjectID.ValueString()

	ep, err := r.client.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID,
		Project:    &projectID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading SonarCloud service endpoint", err.Error())
		return
	}
	if ep == nil || ep.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	if ep.Name != nil {
		state.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		state.Description = types.StringValue(*ep.Description)
	}
	// The token is never returned by the service; the value in state is kept.
	scheme := ""
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		scheme = *ep.Authorization.Scheme
	}
	state.Authorization = seSonarCloudAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The service never returns the token, so it stays null in the imported state:
// the first plan after import shows it as a change until the configuration's value is applied.
func (r *ServiceEndpointSonarCloudResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

func (r *ServiceEndpointSonarCloudResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointSonarCloudModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID in state", err.Error())
		return
	}
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("project_id"), "Invalid project ID", err.Error())
		return
	}

	if _, err := r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   seSonarCloudBuildEndpoint(&plan, projectID, &endpointID),
		EndpointId: &endpointID,
	}); err != nil {
		resp.Diagnostics.AddError("Error updating SonarCloud service endpoint", err.Error())
		return
	}

	// State is built from the plan: no read is issued after the write.
	plan.ID = state.ID
	plan.Authorization = seSonarCloudAuthMap(ctx, serviceEndpointSonarCloudScheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointSonarCloudResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointSonarCloudModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID in state", err.Error())
		return
	}
	projectIDs := []string{state.ProjectID.ValueString()}

	if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting SonarCloud service endpoint", err.Error())
	}
}
