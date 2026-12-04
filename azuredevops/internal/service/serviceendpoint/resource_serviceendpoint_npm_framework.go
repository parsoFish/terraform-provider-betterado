package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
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
	_ resource.Resource                     = (*ServiceEndpointNpmResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointNpmResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointNpmResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointNpmResource)(nil)
)

const (
	// serviceEndpointNpmType is the service endpoint type the npm service
	// connection is stored as.
	serviceEndpointNpmType = "externalnpmregistry"

	serviceEndpointNpmSchemeToken    = "Token"
	serviceEndpointNpmSchemeBasic    = "UsernamePassword"
	serviceEndpointNpmDefaultDesc    = "Managed by Terraform"
	serviceEndpointNpmMaxDescription = 1024
)

var (
	serviceEndpointNpmURLRegexp      = regexp.MustCompile(`^https?://[^\s/]+\S*$`)
	serviceEndpointNpmNonBlankRegexp = regexp.MustCompile(`\S`)
	serviceEndpointNpmUUIDRegexp     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// ServiceEndpointNpmResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_npm.
type ServiceEndpointNpmResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointNpmResource returns a new resource.Resource.
func NewServiceEndpointNpmResource() resource.Resource {
	return &ServiceEndpointNpmResource{}
}

type serviceEndpointNpmModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	AccessToken         types.String `tfsdk:"access_token"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointNpmResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_npm"
}

func (r *ServiceEndpointNpmResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an npm Service Connection within Azure DevOps. Authenticate with either an access token (`access_token`) or a user name and password (`username` and `password`), not both.",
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
					stringvalidator.RegexMatches(
						serviceEndpointNpmUUIDRegexp,
						"must be a valid project ID (a UUID)",
					),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
				Validators:  []validator.String{stringvalidator.RegexMatches(serviceEndpointNpmNonBlankRegexp, "must not be blank")},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(serviceEndpointNpmDefaultDesc),
				Description: "The Service Endpoint description.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(serviceEndpointNpmMaxDescription)},
			},
			"url": schema.StringAttribute{
				Required:    true,
				Description: "Url for the npm registry.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceEndpointNpmURLRegexp, "must be an http or https URL"),
				},
			},
			"access_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The access token for the npm registry (Token scheme). Conflicts with username and password.",
				Validators:  []validator.String{stringvalidator.RegexMatches(serviceEndpointNpmNonBlankRegexp, "must not be blank")},
			},
			"username": schema.StringAttribute{
				Optional:    true,
				Description: "The user name for the npm registry (UsernamePassword scheme). Requires password.",
				Validators:  []validator.String{stringvalidator.RegexMatches(serviceEndpointNpmNonBlankRegexp, "must not be blank")},
			},
			"password": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The password for the npm registry (UsernamePassword scheme). Requires username.",
				Validators:  []validator.String{stringvalidator.RegexMatches(serviceEndpointNpmNonBlankRegexp, "must not be blank")},
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme.",
			},
		},
	}
}

// ConfigValidators requires exactly one authentication method: an access token,
// or a user name together with a password.
func (r *ServiceEndpointNpmResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(path.MatchRoot("access_token"), path.MatchRoot("username")),
		resourcevalidator.RequiredTogether(path.MatchRoot("username"), path.MatchRoot("password")),
	}
}

func (r *ServiceEndpointNpmResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ServiceEndpointNpmResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointNpmModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint, scheme, err := serviceEndpointNpmBuild(plan, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}

	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: endpoint,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating service endpoint", "the service returned no ID for the new service endpoint")
		return
	}

	// State comes from the write's own response, never from a read issued
	// straight after it: the service is eventually consistent.
	state := serviceEndpointNpmStateFromWrite(ctx, plan, created, scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServiceEndpointNpmResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointNpmModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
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
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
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
	if ep.Url != nil {
		state.URL = types.StringValue(*ep.Url)
	}
	// The user name is not confidential and is returned; the token and the
	// password never are, so state keeps what was configured.
	if ep.Authorization != nil && ep.Authorization.Parameters != nil {
		if v, ok := (*ep.Authorization.Parameters)["username"]; ok && v != "" {
			state.Username = types.StringValue(v)
		}
	}
	state.Authorization = serviceEndpointAuthMap(ctx, ep)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The access token and password are never returned by the API, so they stay null
// after import and the first plan shows them as an in-place change.
func (r *ServiceEndpointNpmResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

func (r *ServiceEndpointNpmResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, prior serviceEndpointNpmModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
		return
	}

	endpoint, scheme, err := serviceEndpointNpmBuild(plan, &endpointID)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}

	updated, err := r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   endpoint,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}
	written := serviceendpoint.ServiceEndpoint{}
	if updated != nil {
		written = *updated
	}
	written.Id = &endpointID

	state := serviceEndpointNpmStateFromWrite(ctx, plan, &written, scheme)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServiceEndpointNpmResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointNpmModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint ID", err.Error())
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
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// serviceEndpointNpmBuild expands the plan into the API object and returns the
// authorization scheme it uses. id is nil on create.
func serviceEndpointNpmBuild(plan serviceEndpointNpmModel, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, string, error) {
	projectID, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		return nil, "", fmt.Errorf("project_id %q is not a UUID: %w", plan.ProjectID.ValueString(), err)
	}
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()

	var auth *serviceendpoint.EndpointAuthorization
	var scheme string
	switch {
	case !plan.AccessToken.IsNull() && plan.AccessToken.ValueString() != "":
		scheme = serviceEndpointNpmSchemeToken
		auth = &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(scheme),
			Parameters: &map[string]string{"apitoken": plan.AccessToken.ValueString()},
		}
	case !plan.Username.IsNull() && plan.Username.ValueString() != "":
		scheme = serviceEndpointNpmSchemeBasic
		auth = &serviceendpoint.EndpointAuthorization{
			Scheme: converter.String(scheme),
			Parameters: &map[string]string{
				"username": plan.Username.ValueString(),
				"password": plan.Password.ValueString(),
			},
		}
	default:
		return nil, "", fmt.Errorf("one of access_token or username and password must be set")
	}

	return &serviceendpoint.ServiceEndpoint{
		Id:            id,
		Name:          converter.String(name),
		Owner:         converter.String("library"),
		Description:   converter.String(description),
		Type:          converter.String(serviceEndpointNpmType),
		Url:           converter.String(plan.URL.ValueString()),
		Authorization: auth,
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(name),
				Description:      converter.String(description),
			},
		},
	}, scheme, nil
}

// serviceEndpointNpmStateFromWrite builds the post-write state from the plan and
// the write's response (the response wins where it carries a value). The
// secrets are never in a response, so they come from the plan.
func serviceEndpointNpmStateFromWrite(ctx context.Context, plan serviceEndpointNpmModel, written *serviceendpoint.ServiceEndpoint, scheme string) serviceEndpointNpmModel {
	state := plan
	if written.Id != nil {
		state.ID = types.StringValue(written.Id.String())
	}
	if written.Name != nil {
		state.ServiceEndpointName = types.StringValue(*written.Name)
	}
	if written.Description != nil {
		state.Description = types.StringValue(*written.Description)
	}
	if written.Url != nil {
		state.URL = types.StringValue(*written.Url)
	}
	authMap, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"scheme": scheme})
	state.Authorization = authMap
	return state
}
