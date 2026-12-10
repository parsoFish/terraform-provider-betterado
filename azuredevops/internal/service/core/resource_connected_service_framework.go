package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ConnectedServiceResource)(nil)
	_ resource.ResourceWithConfigure   = (*ConnectedServiceResource)(nil)
	_ resource.ResourceWithImportState = (*ConnectedServiceResource)(nil)
)

// The service lists and reads a connected service only after a short delay
// following the create, and keeps serving it for a while after the delete.
// The zero values are the retry package's defaults; vars so tests run fast.
var (
	connectedServicePollTimeout  time.Duration
	connectedServicePollInterval time.Duration
)

// ConnectedServiceResource is the terraform-plugin-framework implementation of
// betterado_connected_service.
type ConnectedServiceResource struct {
	client *client.AggregatedClient
}

// NewConnectedServiceResource returns a new resource.Resource.
func NewConnectedServiceResource() resource.Resource {
	return &ConnectedServiceResource{}
}

type connectedServiceModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	Name           types.String `tfsdk:"name"`
	Kind           types.String `tfsdk:"kind"`
	FriendlyName   types.String `tfsdk:"friendly_name"`
	Description    types.String `tfsdk:"description"`
	ServiceURI     types.String `tfsdk:"service_uri"`
	CredentialsXML types.String `tfsdk:"credentials_xml"`
}

func (r *ConnectedServiceResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_connected_service"
}

func (r *ConnectedServiceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "Manages a legacy connected service of an Azure DevOps project. The service has no update route (every change replaces the connected service) and no delete route (destroying only removes it from the Terraform state; it is removed with its project).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<name>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project.",
				Validators:    []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: replace,
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The name (id) of the connected service.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: replace,
			},
			"kind": schema.StringAttribute{
				Required:      true,
				Description:   "The kind of the connected service: `custom`, `azureSubscription`, `chef` or `generic`.",
				Validators:    []validator.String{stringvalidator.OneOf(connectedServiceKinds()...)},
				PlanModifiers: replace,
			},
			"friendly_name": schema.StringAttribute{
				Optional:      true,
				Description:   "The friendly name of the connected service.",
				PlanModifiers: replace,
			},
			"description": schema.StringAttribute{
				Optional:      true,
				Description:   "The description of the connected service.",
				PlanModifiers: replace,
			},
			"service_uri": schema.StringAttribute{
				Optional:      true,
				Description:   "The URI of the service the connection points to, such as `https://windows.azure.com`.",
				PlanModifiers: replace,
			},
			"credentials_xml": schema.StringAttribute{
				Optional:      true,
				Sensitive:     true,
				Description:   "The credentials of the connection as XML. The service never returns them: they are kept from the configuration.",
				PlanModifiers: replace,
			},
		},
	}
}

func (r *ConnectedServiceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ConnectedServiceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan connectedServiceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, name := plan.ProjectID.ValueString(), plan.Name.ValueString()
	_, err := r.client.CoreClient.CreateConnectedService(r.client.Ctx, core.CreateConnectedServiceArgs{
		ProjectId:                    converter.String(projectID),
		ConnectedServiceCreationData: expandConnectedService(plan),
	})
	if err != nil {
		resp.Diagnostics.AddError("creating connected service", fmt.Sprintf("Error creating connected service %q: %v", name, err))
		return
	}

	// The create answers with the service; the read that follows may not show it
	// yet, so wait for it before the state is trusted.
	details, err := r.waitForService(ctx, projectID, name)
	if err != nil {
		resp.Diagnostics.AddError("creating connected service", err.Error())
		return
	}

	state := flattenConnectedService(plan, details)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ConnectedServiceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state connectedServiceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	details, err := r.client.CoreClient.GetConnectedServiceDetails(r.client.Ctx, core.GetConnectedServiceDetailsArgs{
		ProjectId: converter.String(state.ProjectID.ValueString()),
		Name:      converter.String(state.Name.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading connected service", err.Error())
		return
	}
	next := flattenConnectedService(state, details)
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

// Update is never reached: every configurable attribute forces replacement.
func (r *ConnectedServiceResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("updating connected service", "a connected service cannot be updated in place; this is a provider bug")
}

// Delete only removes the service from state: the service serves no DELETE for
// a connected service (it answers "does not support http method 'DELETE'"), so a
// created connected service stays in its project until the project is deleted.
func (r *ConnectedServiceResource) Delete(_ context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state connectedServiceModel
	resp.Diagnostics.Append(req.State.Get(context.Background(), &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.AddWarning(
		"connected service left in the project",
		fmt.Sprintf("Azure DevOps has no route to delete a connected service: %q was removed from the Terraform state only and remains in project %s until the project is deleted.",
			state.Name.ValueString(), state.ProjectID.ValueString()),
	)
}

// ImportState imports by `<project_id>/<name>`.
func (r *ConnectedServiceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, name, ok := strings.Cut(req.ID, "/")
	if !ok || projectID == "" || name == "" {
		resp.Diagnostics.AddError("importing connected service", fmt.Sprintf("the import id must be `<project_id>/<name>`, got %q", req.ID))
		return
	}
	details, err := r.client.CoreClient.GetConnectedServiceDetails(r.client.Ctx, core.GetConnectedServiceDetailsArgs{
		ProjectId: converter.String(projectID),
		Name:      converter.String(name),
	})
	if err != nil {
		resp.Diagnostics.AddError("importing connected service", fmt.Sprintf("Error reading connected service %q: %v", req.ID, err))
		return
	}
	state := flattenConnectedService(connectedServiceModel{
		ProjectID:      types.StringValue(projectID),
		Name:           types.StringValue(name),
		CredentialsXML: types.StringNull(),
	}, details)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// waitForService polls the read until it serves the service, bounded.
func (r *ConnectedServiceResource) waitForService(ctx context.Context, projectID, name string) (*core.WebApiConnectedServiceDetails, error) {
	details, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("connected service %q to be served", name),
		Timeout:   connectedServicePollTimeout,
		Interval:  connectedServicePollInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*core.WebApiConnectedServiceDetails, bool, error) {
		details, err := r.client.CoreClient.GetConnectedServiceDetails(ctx, core.GetConnectedServiceDetailsArgs{
			ProjectId: converter.String(projectID),
			Name:      converter.String(name),
		})
		return details, err == nil, err
	})
	return details, retry.Describe(err, func(timeout *retry.TimeoutError) string {
		return fmt.Sprintf("connected service %q was created but is not served after %s: %v", name, timeout.Timeout, timeout.LastError)
	})
}

func expandConnectedService(m connectedServiceModel) *core.WebApiConnectedServiceDetails {
	kind := m.Kind.ValueString()
	meta := &core.WebApiConnectedService{
		Id:           converter.String(m.Name.ValueString()),
		Kind:         &kind,
		FriendlyName: stringPtrOrNil(m.FriendlyName),
		Description:  stringPtrOrNil(m.Description),
		ServiceUri:   stringPtrOrNil(m.ServiceURI),
	}
	return &core.WebApiConnectedServiceDetails{
		Id:                       converter.String(m.Name.ValueString()),
		ConnectedServiceMetaData: meta,
		CredentialsXml:           stringPtrOrNil(m.CredentialsXML),
	}
}

func stringPtrOrNil(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// flattenConnectedService builds the state from the service's details. The
// service never returns the credentials, so they are kept from prior.
func flattenConnectedService(prior connectedServiceModel, details *core.WebApiConnectedServiceDetails) connectedServiceModel {
	next := prior
	next.ID = types.StringValue(prior.ProjectID.ValueString() + "/" + prior.Name.ValueString())
	if details == nil || details.ConnectedServiceMetaData == nil {
		return next
	}
	meta := details.ConnectedServiceMetaData
	if meta.Kind != nil {
		next.Kind = types.StringValue(*meta.Kind)
	}
	next.FriendlyName = optionalStringFromAPI(prior.FriendlyName, meta.FriendlyName)
	next.Description = optionalStringFromAPI(prior.Description, meta.Description)
	next.ServiceURI = optionalStringFromAPI(prior.ServiceURI, meta.ServiceUri)
	return next
}

// optionalStringFromAPI maps an optional string the service may return as empty
// or omit: an unset attribute stays null when the service has nothing for it.
func optionalStringFromAPI(prior types.String, api *string) types.String {
	if api == nil || *api == "" {
		if prior.IsNull() || prior.IsUnknown() {
			return types.StringNull()
		}
		return prior
	}
	return types.StringValue(*api)
}
