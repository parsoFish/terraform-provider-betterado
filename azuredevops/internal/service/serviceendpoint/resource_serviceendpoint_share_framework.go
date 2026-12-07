package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*ServiceEndpointShareResource)(nil)
	_ resource.ResourceWithConfigure      = (*ServiceEndpointShareResource)(nil)
	_ resource.ResourceWithImportState    = (*ServiceEndpointShareResource)(nil)
	_ resource.ResourceWithValidateConfig = (*ServiceEndpointShareResource)(nil)
)

const (
	// serviceEndpointShareDefaultTimeout bounds the wait for a share to show
	// up on a read after the service accepted it: reads lag writes.
	serviceEndpointShareDefaultTimeout = 2 * time.Minute
	// serviceEndpointShareDefaultInterval is the pause between those reads.
	serviceEndpointShareDefaultInterval = 2 * time.Second
	// serviceEndpointShareImportParts is the number of segments of an import ID.
	serviceEndpointShareImportParts = 3
)

var serviceEndpointShareUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ServiceEndpointShareResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_share: one service connection shared into one
// further project. Destroying it removes the connection from that project only.
type ServiceEndpointShareResource struct {
	client *client.AggregatedClient
	// timeout and interval override the defaults when non-zero (tests).
	timeout  time.Duration
	interval time.Duration
}

// NewServiceEndpointShareResource returns a new resource.Resource.
func NewServiceEndpointShareResource() resource.Resource {
	return &ServiceEndpointShareResource{}
}

type serviceEndpointShareModel struct {
	ID                types.String `tfsdk:"id"`
	ServiceEndpointID types.String `tfsdk:"service_endpoint_id"`
	ProjectID         types.String `tfsdk:"project_id"`
	SharedProjectID   types.String `tfsdk:"shared_project_id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
}

func (r *ServiceEndpointShareResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_share"
}

func serviceEndpointShareUUIDValidator() validator.String {
	return stringvalidator.RegexMatches(serviceEndpointShareUUIDPattern, "must be a UUID")
}

func (r *ServiceEndpointShareResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Shares an existing service connection (of any type) into another project. Destroying the resource removes the connection from the shared project only; the connection itself is untouched. Every attribute forces a new share.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the share, `<service_endpoint_id>/<shared_project_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"service_endpoint_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the service connection to share.",
				PlanModifiers: replace,
				Validators:    []validator.String{serviceEndpointShareUUIDValidator()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the service connection belongs to.",
				PlanModifiers: replace,
				Validators:    []validator.String{serviceEndpointShareUUIDValidator()},
			},
			"shared_project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project to share the service connection into.",
				PlanModifiers: replace,
				Validators:    []validator.String{serviceEndpointShareUUIDValidator()},
			},
			"name": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The name of the service connection in the shared project. Defaults to its name in `project_id`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The description of the service connection in the shared project. Defaults to its description in `project_id`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

// ValidateConfig rejects sharing a connection into the project it belongs to.
func (r *ServiceEndpointShareResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var project, shared types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &project)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("shared_project_id"), &shared)...)
	if resp.Diagnostics.HasError() || project.IsUnknown() || shared.IsUnknown() || project.IsNull() || shared.IsNull() {
		return
	}
	if strings.EqualFold(project.ValueString(), shared.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("shared_project_id"), "Invalid shared project",
			"shared_project_id must differ from project_id: a service connection already belongs to its own project.")
	}
}

func (r *ServiceEndpointShareResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func serviceEndpointShareID(endpointID, sharedProjectID string) string {
	return strings.ToLower(endpointID) + "/" + strings.ToLower(sharedProjectID)
}

// seShareParse parses the three IDs a share is made of.
func seShareParse(m serviceEndpointShareModel) (endpoint, project, shared uuid.UUID, err error) {
	for _, f := range []struct {
		name  string
		value string
		out   *uuid.UUID
	}{
		{"service_endpoint_id", m.ServiceEndpointID.ValueString(), &endpoint},
		{"project_id", m.ProjectID.ValueString(), &project},
		{"shared_project_id", m.SharedProjectID.ValueString(), &shared},
	} {
		parsed, parseErr := uuid.Parse(f.value)
		if parseErr != nil {
			return uuid.Nil, uuid.Nil, uuid.Nil, fmt.Errorf("%s %q is not a UUID: %w", f.name, f.value, parseErr)
		}
		*f.out = parsed
	}
	return endpoint, project, shared, nil
}

// seShareReference returns the reference of the shared project among those of
// the endpoint, nil when the endpoint is not shared into it.
func seShareReference(ep *serviceendpoint.ServiceEndpoint, shared uuid.UUID) *serviceendpoint.ServiceEndpointProjectReference {
	if ep == nil || ep.ServiceEndpointProjectReferences == nil {
		return nil
	}
	for i, ref := range *ep.ServiceEndpointProjectReferences {
		if ref.ProjectReference != nil && ref.ProjectReference.Id != nil && *ref.ProjectReference.Id == shared {
			return &(*ep.ServiceEndpointProjectReferences)[i]
		}
	}
	return nil
}

// seShareGet reads the endpoint through the project it belongs to. A nil
// endpoint with a nil error means it is gone.
func (r *ServiceEndpointShareResource) seShareGet(ctx context.Context, project, endpoint uuid.UUID) (*serviceendpoint.ServiceEndpoint, error) {
	projectRef := project.String()
	ep, err := r.client.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpoint,
		Project:    &projectRef,
	})
	if err != nil {
		if seFeedRepoNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading service endpoint %s: %w", endpoint, err)
	}
	if ep == nil || ep.Id == nil {
		return nil, nil
	}
	return ep, nil
}

func (r *ServiceEndpointShareResource) waitSettings() (time.Duration, time.Duration) {
	timeout, interval := r.timeout, r.interval
	if timeout <= 0 {
		timeout = serviceEndpointShareDefaultTimeout
	}
	if interval <= 0 {
		interval = serviceEndpointShareDefaultInterval
	}
	return timeout, interval
}

// seShareWait reads until the endpoint lists the shared project, the context
// ends or the timeout passes: the service answers reads from before a write
// for a while after it.
func (r *ServiceEndpointShareResource) seShareWait(ctx context.Context, project, endpoint, shared uuid.UUID) error {
	timeout, interval := r.waitSettings()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		ep, err := r.seShareGet(ctx, project, endpoint)
		if err != nil {
			return err
		}
		if seShareReference(ep, shared) != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for service endpoint %s to be shared into project %s: %w", endpoint, shared, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("service endpoint %s did not show as shared into project %s within %s of the service accepting the share", endpoint, shared, timeout)
		case <-time.After(interval):
		}
	}
}

func (r *ServiceEndpointShareResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointShareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint, project, shared, err := seShareParse(plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid share", err.Error())
		return
	}

	name, description := plan.Name, plan.Description
	if name.IsUnknown() || name.IsNull() || description.IsUnknown() || description.IsNull() {
		ep, err := r.seShareGet(ctx, project, endpoint)
		if err != nil {
			resp.Diagnostics.AddError("Error reading service endpoint to share", err.Error())
			return
		}
		if ep == nil {
			resp.Diagnostics.AddError("Service endpoint not found",
				fmt.Sprintf("Service endpoint %s does not exist in project %s.", endpoint, project))
			return
		}
		if name.IsUnknown() || name.IsNull() {
			name = types.StringValue(seTypesString(ep.Name).ValueString())
		}
		if description.IsUnknown() || description.IsNull() {
			description = types.StringValue(seTypesString(ep.Description).ValueString())
		}
	}

	err = r.client.ServiceEndpointClient.ShareServiceEndpoint(ctx, serviceendpoint.ShareServiceEndpointArgs{
		EndpointId: &endpoint,
		EndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{{
			ProjectReference: &serviceendpoint.ProjectReference{Id: &shared},
			Name:             converter.String(name.ValueString()),
			Description:      converter.String(description.ValueString()),
		}},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error sharing service endpoint", err.Error())
		return
	}
	if err := r.seShareWait(ctx, project, endpoint, shared); err != nil {
		resp.Diagnostics.AddError("Error confirming the service endpoint share", err.Error())
		return
	}

	plan.Name, plan.Description = name, description
	plan.ID = types.StringValue(serviceEndpointShareID(endpoint.String(), shared.String()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointShareResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointShareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint, project, shared, err := seShareParse(state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid share", err.Error())
		return
	}

	ep, err := r.seShareGet(ctx, project, endpoint)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	ref := seShareReference(ep, shared)
	if ref == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	if ref.Name != nil {
		state.Name = types.StringValue(*ref.Name)
	}
	if ref.Description != nil {
		state.Description = types.StringValue(*ref.Description)
	}
	state.ID = types.StringValue(serviceEndpointShareID(endpoint.String(), shared.String()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// ImportState adopts an existing share by
// "<project_id>/<service_endpoint_id>/<shared_project_id>"; either project may
// be given by name.
func (r *ServiceEndpointShareResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(strings.TrimSpace(req.ID), "/")
	if len(parts) != serviceEndpointShareImportParts || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("unexpected import ID %q, expected <project_id>/<service_endpoint_id>/<shared_project_id>", req.ID))
		return
	}
	endpoint, err := uuid.Parse(parts[1])
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("the service endpoint ID %q in import ID %q is not a UUID", parts[1], req.ID))
		return
	}
	project, err := resolveImportProjectID(ctx, r.client, parts[0])
	if err != nil {
		resp.Diagnostics.AddError("Error resolving project for import", err.Error())
		return
	}
	shared, err := resolveImportProjectID(ctx, r.client, parts[2])
	if err != nil {
		resp.Diagnostics.AddError("Error resolving shared project for import", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), serviceEndpointShareID(endpoint.String(), shared))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_endpoint_id"), endpoint.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("shared_project_id"), shared)...)
}

// Update is never reached: every attribute forces a new share.
func (r *ServiceEndpointShareResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Update not supported", "Every attribute of betterado_serviceendpoint_share forces a new share.")
}

func (r *ServiceEndpointShareResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointShareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpoint, _, shared, err := seShareParse(state)
	if err != nil {
		resp.Diagnostics.AddError("Invalid share", err.Error())
		return
	}

	// Deleting with the shared project's ID removes the endpoint from that
	// project alone.
	projectIDs := []string{shared.String()}
	if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpoint,
		ProjectIds: &projectIDs,
	}); err != nil {
		if seFeedRepoNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error removing the service endpoint from the shared project", err.Error())
	}
}
