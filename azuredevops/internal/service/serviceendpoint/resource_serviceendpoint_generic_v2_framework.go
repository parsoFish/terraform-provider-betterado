// betterado_serviceendpoint_generic_v2 is its own type and is not built on the typed endpoint base (typed_*.go).
// The base is a specification of one endpoint kind: a fixed endpoint type, the shared attributes service_endpoint_name
// and authorization, and a mapping from the kind's attributes to the endpoint's data and authorization parameters.
// This type has none of that: the endpoint type, the scheme and both parameter maps are the user's own
// (type, authorization_scheme, authorization_parameters, parameters), the name attribute is called name, and it
// manages the projects an endpoint is shared with through several calls and a wait. Its diagnostics follow the same
// wording as the base.

package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*ServiceEndpointGenericV2Resource)(nil)
	_ resource.ResourceWithConfigure      = (*ServiceEndpointGenericV2Resource)(nil)
	_ resource.ResourceWithImportState    = (*ServiceEndpointGenericV2Resource)(nil)
	_ resource.ResourceWithValidateConfig = (*ServiceEndpointGenericV2Resource)(nil)
)

// ── local plan modifiers ──────────────────────────────────────────────────────

type seGenericV2RequiresReplaceModifier struct{}

func seGenericV2RequiresReplace() planmodifier.String { return seGenericV2RequiresReplaceModifier{} }

func (m seGenericV2RequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seGenericV2RequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seGenericV2RequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type seGenericV2UseStateForUnknownModifier struct{}

func seGenericV2UseStateForUnknown() planmodifier.String {
	return seGenericV2UseStateForUnknownModifier{}
}

func (m seGenericV2UseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seGenericV2UseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seGenericV2UseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── local defaults ────────────────────────────────────────────────────────────

type seGenericV2StringDefault struct{ value string }

func seGenericV2DefaultString(v string) defaults.String { return seGenericV2StringDefault{v} }

func (d seGenericV2StringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seGenericV2StringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seGenericV2StringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Resource struct ───────────────────────────────────────────────────────────

// ServiceEndpointGenericV2Resource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_generic_v2.
type ServiceEndpointGenericV2Resource struct {
	client *client.AggregatedClient
	// sharingTimeout and sharingInterval bound the wait for the service to report
	// a sharing change; zero selects the defaults.
	sharingTimeout, sharingInterval time.Duration
}

// NewServiceEndpointGenericV2Resource returns a new resource.Resource.
func NewServiceEndpointGenericV2Resource() resource.Resource {
	return &ServiceEndpointGenericV2Resource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGenericV2Resource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_generic_v2"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGenericV2Resource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Generic (v2) Service Connection within Azure DevOps, supporting arbitrary endpoint types and authorization schemes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{
					seGenericV2UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					seGenericV2RequiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDString(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the service endpoint.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seGenericV2DefaultString("Managed by Terraform"),
				Description: "The Service Endpoint description.",
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The type of the service endpoint (e.g. 'generic', 'github', etc.).",
				PlanModifiers: []planmodifier.String{
					seGenericV2RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"server_url": schema.StringAttribute{
				Required: true,
				Description: "The server URL of the service connection. It must start with a URL scheme: " +
					"`https://` for most types, other types use schemes such as `ssh://`, `svn://` or `tcp:`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						seGenericV2ServerURLPattern,
						"must be a URL beginning with a scheme, such as https://, ssh://, svn:// or tcp:",
					),
				},
			},
			"authorization_scheme": schema.StringAttribute{
				Required:    true,
				Description: "The authorization scheme used for the service connection.",
				PlanModifiers: []planmodifier.String{
					seGenericV2RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"authorization_parameters": schema.MapAttribute{
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				ElementType: types.StringType,
				Description: "A map of authorization parameters for the service connection. The service never returns secret " +
					"values (passwords, tokens): those keep the value in configuration. Every other parameter is refreshed " +
					"from the service, so a change made outside Terraform shows as a difference.",
			},
			"parameters": schema.MapAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "A map of endpoint-specific data parameters. The data source exposes the same map as `data` and as `parameters`.",
			},
			"shared_project_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "The IDs of other projects the service connection is shared with. The project in `project_id` owns " +
					"the connection and is not listed here.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(validate.UUIDStringCanonical()),
				},
			},
			"is_ready": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service connection is ready for use.",
			},
			"is_shared": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service connection is shared with other projects.",
			},
			"owner": schema.StringAttribute{
				Computed:    true,
				Description: "The owner of the service connection, `library` for a connection managed here.",
				PlanModifiers: []planmodifier.String{
					seGenericV2UseStateForUnknown(),
				},
			},
			"created_by": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that created the service connection.",
				PlanModifiers: []planmodifier.Object{
					seGenericV2UseStateForUnknownObject(),
				},
				Attributes: map[string]schema.Attribute{
					"id":           schema.StringAttribute{Computed: true, Description: "The identity ID."},
					"display_name": schema.StringAttribute{Computed: true, Description: "The display name."},
					"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name, usually the sign-in address."},
					"descriptor":   schema.StringAttribute{Computed: true, Description: "The identity descriptor."},
				},
			},
		},
	}
}

var seGenericV2ServerURLPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.\-]*:\S`)

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGenericV2Resource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── State model ───────────────────────────────────────────────────────────────

type serviceEndpointGenericV2Model struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	Type                types.String `tfsdk:"type"`
	ServerURL           types.String `tfsdk:"server_url"`
	AuthorizationScheme types.String `tfsdk:"authorization_scheme"`
	AuthorizationParams types.Map    `tfsdk:"authorization_parameters"`
	Parameters          types.Map    `tfsdk:"parameters"`
	SharedProjectIDs    types.Set    `tfsdk:"shared_project_ids"`
	IsReady             types.Bool   `tfsdk:"is_ready"`
	IsShared            types.Bool   `tfsdk:"is_shared"`
	Owner               types.String `tfsdk:"owner"`
	CreatedBy           types.Object `tfsdk:"created_by"`
}

// ── ValidateConfig ────────────────────────────────────────────────────────────

// ValidateConfig rejects the endpoint's own project in shared_project_ids: the
// owning project is implicit, and listing it would never converge.
func (r *ServiceEndpointGenericV2Resource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var projectID types.String
	var shared types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &projectID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("shared_project_ids"), &shared)...)
	if resp.Diagnostics.HasError() || projectID.IsNull() || projectID.IsUnknown() {
		return
	}
	ids, diags := seGenericV2PlannedSharedIDs(ctx, shared)
	resp.Diagnostics.Append(diags...)
	for _, id := range ids {
		if strings.EqualFold(id, projectID.ValueString()) {
			resp.Diagnostics.AddAttributeError(path.Root("shared_project_ids"),
				"Invalid shared_project_ids",
				fmt.Sprintf("project %s owns the service connection (project_id) and must not be listed in shared_project_ids.", id))
		}
	}
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGenericV2Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointGenericV2Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, ok := parseAsAttribute(attrEndpointProj, &resp.Diagnostics, plan.ProjectID.ValueString())
	if !ok {
		return
	}
	shared, diags := seGenericV2PlannedSharedIDs(ctx, plan.SharedProjectIDs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint, err := seGenericV2Envelope(ctx, nil, projectID, shared, plan)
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

	// State is the configured plan plus what the service computed, taken from the
	// write's own response: a read straight after a write can still be stale.
	plan.ID = types.StringValue(created.Id.String())
	seGenericV2ApplyComputed(&plan, created, nil)
	plan.AuthorizationParams = seGenericV2KnownMap(ctx, plan.AuthorizationParams)
	plan.Parameters = seGenericV2KnownMap(ctx, plan.Parameters)

	if len(shared) > 0 {
		confirmed, waitErr := r.awaitSharing(ctx, *created.Id, projectID.String(), shared, created)
		if waitErr != nil {
			// The endpoint exists: keep it in state so the next apply repairs the sharing.
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Error confirming the shared projects of the service endpoint", waitErr.Error())
			return
		}
		seGenericV2ApplyComputed(&plan, confirmed, nil)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGenericV2Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointGenericV2Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, ok := parseAsAttribute(attrEndpointID, &resp.Diagnostics, state.ID.ValueString())
	if !ok {
		return
	}
	stateProject, ok := parseAsAttribute(attrEndpointProj, &resp.Diagnostics, state.ProjectID.ValueString())
	if !ok {
		return
	}
	ep, err := r.readEndpoint(ctx, endpointID, stateProject.String())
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

	resp.Diagnostics.Append(seGenericV2ApplyReadBack(ctx, ep, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGenericV2Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, state serviceEndpointGenericV2Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, ok := parseAsAttribute(attrEndpointID, &resp.Diagnostics, state.ID.ValueString())
	if !ok {
		return
	}
	projectID, ok := parseAsAttribute(attrEndpointProj, &resp.Diagnostics, plan.ProjectID.ValueString())
	if !ok {
		return
	}
	wantShared, diags := seGenericV2PlannedSharedIDs(ctx, plan.SharedProjectIDs)
	resp.Diagnostics.Append(diags...)
	hadShared, diags := seGenericV2PlannedSharedIDs(ctx, state.SharedProjectIDs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The update itself names only the owning project: the service refuses an update that
	// lists further projects. Sharing is changed by the share and delete calls below.
	endpoint, err := seGenericV2Envelope(ctx, &endpointID, projectID, nil, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}
	added := seGenericV2Difference(wantShared, hadShared)
	addedRefs, err := seGenericV2ShareRefs(added, plan.Name.ValueString(), plan.Description.ValueString())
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

	plan.ID = state.ID
	seGenericV2ApplyComputed(&plan, updated, &state)
	plan.AuthorizationParams = seGenericV2KnownMap(ctx, plan.AuthorizationParams)
	plan.Parameters = seGenericV2KnownMap(ctx, plan.Parameters)

	if len(added) > 0 {
		if err := r.client.ServiceEndpointClient.ShareServiceEndpoint(ctx, serviceendpoint.ShareServiceEndpointArgs{
			EndpointId:                &endpointID,
			EndpointProjectReferences: addedRefs,
		}); err != nil {
			plan.SharedProjectIDs = state.SharedProjectIDs
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Error sharing the service endpoint with projects", err.Error())
			return
		}
	}
	if removed := seGenericV2Difference(hadShared, wantShared); len(removed) > 0 {
		if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
			EndpointId: &endpointID,
			ProjectIds: &removed,
		}); err != nil {
			// The endpoint itself was updated: record that, and report the failed unshare.
			plan.SharedProjectIDs = state.SharedProjectIDs
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Error removing the service endpoint from projects", err.Error())
			return
		}
	}
	if len(wantShared) > 0 || len(hadShared) > 0 {
		confirmed, waitErr := r.awaitSharing(ctx, endpointID, projectID.String(), wantShared, updated)
		if waitErr != nil {
			plan.SharedProjectIDs = state.SharedProjectIDs
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Error confirming the shared projects of the service endpoint", waitErr.Error())
			return
		}
		seGenericV2ApplyComputed(&plan, confirmed, &state)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGenericV2Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointGenericV2Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, ok := parseAsAttribute(attrEndpointID, &resp.Diagnostics, state.ID.ValueString())
	if !ok {
		return
	}
	stateProject, ok := parseAsAttribute(attrEndpointProj, &resp.Diagnostics, state.ProjectID.ValueString())
	if !ok {
		return
	}
	shared, diags := seGenericV2PlannedSharedIDs(ctx, state.SharedProjectIDs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The endpoint is removed from its own project and from every project it is shared with.
	projectIDs := append([]string{stateProject.String()}, shared...)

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

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may
// be given by name). Read fills in every other attribute; secrets are never returned by the
// service, so they stay unset in the imported state.
func (r *ServiceEndpointGenericV2Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func (r *ServiceEndpointGenericV2Resource) readEndpoint(ctx context.Context, endpointID uuid.UUID, projectID string) (*serviceendpoint.ServiceEndpoint, error) {
	return r.client.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID,
		Project:    &projectID,
	})
}

func (r *ServiceEndpointGenericV2Resource) awaitSharing(ctx context.Context, endpointID uuid.UUID, project string, want []string, seen *serviceendpoint.ServiceEndpoint) (*serviceendpoint.ServiceEndpoint, error) {
	return seGenericV2AwaitSharing(ctx, r.client, endpointID, project, want, seen, r.sharingTimeout, r.sharingInterval)
}

// seGenericV2Envelope builds the request body of a create (id nil) or an update.
func seGenericV2Envelope(ctx context.Context, id *uuid.UUID, projectID uuid.UUID, shared []string, plan serviceEndpointGenericV2Model) (*serviceendpoint.ServiceEndpoint, error) {
	authParams := seGenericV2MapToStringMap(ctx, plan.AuthorizationParams)
	dataParams := seGenericV2MapToStringMap(ctx, plan.Parameters)
	refs, err := seGenericV2ProjectRefs(projectID, shared, plan.Name.ValueString(), plan.Description.ValueString())
	if err != nil {
		return nil, err
	}
	return &serviceendpoint.ServiceEndpoint{
		Id:          id,
		Name:        converter.String(plan.Name.ValueString()),
		Owner:       converter.String("library"),
		Description: converter.String(plan.Description.ValueString()),
		Type:        converter.String(plan.Type.ValueString()),
		Url:         converter.String(plan.ServerURL.ValueString()),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(plan.AuthorizationScheme.ValueString()),
			Parameters: &authParams,
		},
		Data:                             &dataParams,
		ServiceEndpointProjectReferences: refs,
	}, nil
}

// seGenericV2MapToStringMap converts a types.Map to map[string]string.
func seGenericV2MapToStringMap(ctx context.Context, m types.Map) map[string]string {
	result := make(map[string]string)
	if m.IsNull() || m.IsUnknown() {
		return result
	}
	_ = m.ElementsAs(ctx, &result, false)
	return result
}

// seGenericV2KnownMap turns an unknown or null map into an empty one, so that
// state never holds an unknown value after apply.
func seGenericV2KnownMap(ctx context.Context, m types.Map) types.Map {
	if !m.IsNull() && !m.IsUnknown() {
		return m
	}
	empty, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{})
	return empty
}

// seGenericV2ApplyComputed copies the server-computed envelope fields from a
// write's response into the model. A field the response leaves out keeps the
// value held in prior, when there is one, so an update never loses it.
func seGenericV2ApplyComputed(model *serviceEndpointGenericV2Model, ep *serviceendpoint.ServiceEndpoint, prior *serviceEndpointGenericV2Model) {
	if ep == nil {
		return
	}
	switch {
	case ep.IsReady != nil:
		model.IsReady = types.BoolValue(*ep.IsReady)
	case prior != nil && !prior.IsReady.IsNull():
		model.IsReady = prior.IsReady
	default:
		model.IsReady = types.BoolValue(false)
	}
	model.IsShared = seGenericV2BoolOrFalse(ep.IsShared)
	switch {
	case ep.Owner != nil:
		// The service answers a write with the owner as sent ("library") but a read with
		// "Library": one spelling keeps state stable between the two.
		model.Owner = types.StringValue(strings.ToLower(*ep.Owner))
	case prior != nil && !prior.Owner.IsNull():
		model.Owner = prior.Owner
	default:
		model.Owner = types.StringValue("library")
	}
	switch {
	case ep.CreatedBy != nil:
		model.CreatedBy = seGenericV2CreatedBy(ep.CreatedBy)
	case prior != nil && !prior.CreatedBy.IsNull() && !prior.CreatedBy.IsUnknown():
		model.CreatedBy = prior.CreatedBy
	default:
		model.CreatedBy = types.ObjectNull(seGenericV2CreatedByAttrTypes)
	}
}

// seGenericV2MergeAuthParams refreshes the authorization parameters from the
// service. The service never returns a secret (it leaves the value out or
// returns it empty), so a parameter the service does not report keeps the value
// held in state, while one it reports is taken from the service: a change made
// outside Terraform to a non-secret parameter then shows as a difference.
// With no state (an import) every reported parameter is adopted.
func seGenericV2MergeAuthParams(ctx context.Context, current types.Map, reported *map[string]string) (types.Map, diag.Diagnostics) {
	merged := map[string]string{}
	adoptAll := current.IsNull() || current.IsUnknown()
	if !adoptAll {
		merged = seGenericV2MapToStringMap(ctx, current)
	}
	if reported != nil {
		for k, v := range *reported {
			if v == "" {
				continue
			}
			if _, tracked := merged[k]; tracked || adoptAll {
				merged[k] = v
			}
		}
	}
	return types.MapValueFrom(ctx, types.StringType, merged)
}

// seGenericV2ApplyReadBack refreshes every attribute from a live API response.
func seGenericV2ApplyReadBack(ctx context.Context, ep *serviceendpoint.ServiceEndpoint, model *serviceEndpointGenericV2Model) diag.Diagnostics {
	var all diag.Diagnostics
	if ep == nil {
		return all
	}
	if ep.Name != nil {
		model.Name = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		model.Description = types.StringValue(*ep.Description)
	}
	if ep.Url != nil {
		model.ServerURL = types.StringValue(*ep.Url)
	}
	if ep.Type != nil {
		model.Type = types.StringValue(*ep.Type)
	}
	var reportedAuth *map[string]string
	if ep.Authorization != nil {
		if ep.Authorization.Scheme != nil {
			model.AuthorizationScheme = types.StringValue(*ep.Authorization.Scheme)
		}
		reportedAuth = ep.Authorization.Parameters
	}
	authParams, diags := seGenericV2MergeAuthParams(ctx, model.AuthorizationParams, reportedAuth)
	all.Append(diags...)
	if !diags.HasError() {
		model.AuthorizationParams = authParams
	}

	data := map[string]string{}
	if ep.Data != nil {
		data = *ep.Data
	}
	dataMap, diags := types.MapValueFrom(ctx, types.StringType, data)
	all.Append(diags...)
	if !diags.HasError() {
		model.Parameters = dataMap
	}

	shared, diags := seGenericV2SharedProjectSet(ctx, ep, canonicalProjectID(model.ProjectID.ValueString()), model.SharedProjectIDs)
	all.Append(diags...)
	if !diags.HasError() {
		model.SharedProjectIDs = shared
	}
	seGenericV2ApplyComputed(model, ep, nil)
	return all
}

// canonicalProjectID is a project id in the form the service uses; a value that is not a UUID is returned as it is.
func canonicalProjectID(v string) string {
	if parsed, err := uuid.Parse(v); err == nil {
		return parsed.String()
	}
	return v
}
