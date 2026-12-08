package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*ServiceEndpointMavenResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointMavenResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointMavenResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointMavenResource)(nil)
)

type seMavenRequiresReplaceModifier struct{}

func seMavenRequiresReplace() planmodifier.String { return seMavenRequiresReplaceModifier{} }
func (m seMavenRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seMavenRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seMavenRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type seMavenUseStateForUnknownModifier struct{}

func seMavenUseStateForUnknown() planmodifier.String { return seMavenUseStateForUnknownModifier{} }
func (m seMavenUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seMavenUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seMavenUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type seMavenStringDefault struct{ value string }

func seMavenDefaultString(v string) defaults.String { return seMavenStringDefault{v} }
func (d seMavenStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seMavenStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seMavenStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Resource struct ───────────────────────────────────────────────────────────

// ServiceEndpointMavenResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_maven.
type ServiceEndpointMavenResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointMavenResource returns a new resource.Resource.
func NewServiceEndpointMavenResource() resource.Resource {
	return &ServiceEndpointMavenResource{}
}

func (r *ServiceEndpointMavenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_maven"
}

func (r *ServiceEndpointMavenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Maven Service Connection within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{
					seMavenUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					seMavenRequiresReplace(),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seMavenDefaultString("Managed by Terraform"),
				Description: "The Service Endpoint description.",
			},
			"url": schema.StringAttribute{
				Required:    true,
				Description: "Url for the Maven Repository.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Maven repository.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme and parameters.",
			},
		},
		Blocks: map[string]schema.Block{
			"authentication_token": schema.ListNestedBlock{
				Description: "Token authentication block.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"token": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The Maven access token.",
						},
					},
				},
			},
			"authentication_basic": schema.ListNestedBlock{
				Description: "Username/password authentication block.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"username": schema.StringAttribute{
							Required:    true,
							Description: "The Maven user name.",
						},
						"password": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The Maven password.",
						},
					},
				},
			},
		},
	}
}

func (r *ServiceEndpointMavenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

type serviceEndpointMavenModel struct {
	ID                  types.String        `tfsdk:"id"`
	ProjectID           types.String        `tfsdk:"project_id"`
	ServiceEndpointName types.String        `tfsdk:"service_endpoint_name"`
	Description         types.String        `tfsdk:"description"`
	URL                 types.String        `tfsdk:"url"`
	RepositoryID        types.String        `tfsdk:"repository_id"`
	Authorization       types.Map           `tfsdk:"authorization"`
	AuthenticationToken []seMavenTokenModel `tfsdk:"authentication_token"`
	AuthenticationBasic []seMavenBasicModel `tfsdk:"authentication_basic"`
}

type seMavenTokenModel struct {
	Token types.String `tfsdk:"token"`
}

type seMavenBasicModel struct {
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
}

func (r *ServiceEndpointMavenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointMavenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, projectIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("project_id"), plan.ProjectID.ValueString())
	if !projectIDParsed {
		return
	}

	endpoint, scheme, err := seMavenBuildEndpoint(plan)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}

	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()

	endpoint.ServiceEndpointProjectReferences = &[]serviceendpoint.ServiceEndpointProjectReference{
		{
			ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
			Name:             converter.String(name),
			Description:      converter.String(description),
		},
	}

	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: endpoint,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}

	plan.ID = types.StringValue(created.Id.String())
	plan.Authorization = seMavenBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointMavenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointMavenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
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
	if ep.Data != nil {
		if v, ok := (*ep.Data)["RepositoryId"]; ok {
			state.RepositoryID = types.StringValue(v)
		}
	}

	scheme := ""
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		scheme = *ep.Authorization.Scheme
	}
	state.Authorization = seMavenBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The token and password are never returned by the API, so the authentication blocks
// stay empty after import and the first plan shows them as an in-place change.
func (r *ServiceEndpointMavenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

// ConfigValidators rejects a configuration that does not carry exactly one authentication block.
func (r *ServiceEndpointMavenResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{seMavenExactlyOneAuthBlock{}}
}

// seMavenExactlyOneAuthBlock requires exactly one authentication_token or authentication_basic
// block, in total. Absent nested blocks are empty lists, so the count is by elements rather than
// by null-ness (which is why resourcevalidator.ExactlyOneOf does not fit).
type seMavenExactlyOneAuthBlock struct{}

func (v seMavenExactlyOneAuthBlock) Description(_ context.Context) string {
	return "exactly one of authentication_token or authentication_basic must be set, once"
}

func (v seMavenExactlyOneAuthBlock) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v seMavenExactlyOneAuthBlock) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var token, basic types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("authentication_token"), &token)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("authentication_basic"), &basic)...)
	if resp.Diagnostics.HasError() || token.IsUnknown() || basic.IsUnknown() {
		return
	}
	if n := len(token.Elements()) + len(basic.Elements()); n != 1 {
		resp.Diagnostics.AddError(
			"Invalid authentication configuration",
			fmt.Sprintf("Exactly one authentication_token or authentication_basic block must be set, got %d.", n),
		)
	}
}

func (r *ServiceEndpointMavenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointMavenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, projectIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("project_id"), plan.ProjectID.ValueString())
	if !projectIDParsed {
		return
	}
	var state serviceEndpointMavenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()

	endpoint, scheme, err := seMavenBuildEndpoint(plan)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}

	endpoint.Id = &endpointID
	endpoint.ServiceEndpointProjectReferences = &[]serviceendpoint.ServiceEndpointProjectReference{
		{
			ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
			Name:             converter.String(name),
			Description:      converter.String(description),
		},
	}

	_, err = r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   endpoint,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}

	plan.ID = state.ID
	plan.Authorization = seMavenBuildAuthMap(ctx, scheme)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointMavenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointMavenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}
	projectID := state.ProjectID.ValueString()
	projectIDs := []string{projectID}

	if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func seMavenBuildEndpoint(plan serviceEndpointMavenModel) (*serviceendpoint.ServiceEndpoint, string, error) {
	ep := &serviceendpoint.ServiceEndpoint{
		Name:        converter.String(plan.ServiceEndpointName.ValueString()),
		Owner:       converter.String("library"),
		Description: converter.String(plan.Description.ValueString()),
		Type:        converter.String("externalmavenrepository"),
		Url:         converter.String(plan.URL.ValueString()),
		Data: &map[string]string{
			"RepositoryId": plan.RepositoryID.ValueString(),
		},
	}

	if len(plan.AuthenticationToken) > 0 {
		ep.Authorization = &serviceendpoint.EndpointAuthorization{
			Parameters: &map[string]string{
				"apitoken": plan.AuthenticationToken[0].Token.ValueString(),
			},
			Scheme: converter.String("Token"),
		}
		return ep, "Token", nil
	}

	if len(plan.AuthenticationBasic) > 0 {
		ep.Authorization = &serviceendpoint.EndpointAuthorization{
			Parameters: &map[string]string{
				"username": plan.AuthenticationBasic[0].Username.ValueString(),
				"password": plan.AuthenticationBasic[0].Password.ValueString(),
			},
			Scheme: converter.String("UsernamePassword"),
		}
		return ep, "UsernamePassword", nil
	}

	return nil, "", fmt.Errorf("one of authentication_token or authentication_basic must be specified")
}

func seMavenBuildAuthMap(ctx context.Context, scheme string) types.Map {
	elems := map[string]string{"scheme": scheme}
	m, _ := types.MapValueFrom(ctx, types.StringType, elems)
	return m
}
