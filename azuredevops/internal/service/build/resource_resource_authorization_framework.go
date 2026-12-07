package build

// resource_resource_authorization_framework.go — terraform-plugin-framework implementation of
// betterado_resource_authorization (deprecated).
//
// The SDKv2 ResourceResourceAuthorization() in resource_resource_authorization.go remains
// in place for state-file compatibility. The mux serves new apply/plan calls through this
// framework resource once it is registered in framework_provider.go Resources().
// The SDKv2 "betterado_resource_authorization" entry in provider.go ResourcesMap is removed
// (commented with a migration note) to avoid "Invalid Provider Server Combination".
//
// This resource is deprecated; use betterado_pipeline_authorization instead.
//
// No build tag on this production file — only _test.go files carry //go:build.
//
// Sub-packages like stringplanmodifier / stringdefault are not vendored, so we
// implement the minimal plan-modifier/default interfaces inline (same pattern as
// resource_build_folder_framework.go).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource              = &ResourceAuthorizationResource{}
	_ resource.ResourceWithConfigure = &ResourceAuthorizationResource{}
)

const resourceAuthorizationDeprecationMessage = "This resource will be deprecated and removed in the future. Please use `betterado_pipeline_authorization` instead."

// ResourceAuthorizationResource is the framework resource for betterado_resource_authorization.
type ResourceAuthorizationResource struct {
	client       *client.AggregatedClient
	pollInterval time.Duration // zero means resourceAuthorizationPollInterval; tests shorten it
}

// NewResourceAuthorizationResource returns a new framework resource.Resource.
func NewResourceAuthorizationResource() resource.Resource {
	return &ResourceAuthorizationResource{}
}

// ── Model ────────────────────────────────────────────────────────────────────

type resourceAuthorizationFrameworkModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	ResourceID   types.String `tfsdk:"resource_id"`
	DefinitionID types.Int64  `tfsdk:"definition_id"`
	Type         types.String `tfsdk:"type"`
	Authorized   types.Bool   `tfsdk:"authorized"`
}

// ── Metadata / Schema ────────────────────────────────────────────────────────

func (r *ResourceAuthorizationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_authorization"
}

func (r *ResourceAuthorizationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:        resourceAuthorizationDeprecationMessage,
		DeprecationMessage: resourceAuthorizationDeprecationMessage,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the resource authorization.",
				PlanModifiers: []planmodifier.String{
					raUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					raRequiresReplaceString(),
				},
			},
			"resource_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the resource.",
				Validators: []validator.String{
					paNotWhitespaceValidator{},
				},
			},
			"definition_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the build definition.",
				Validators: []validator.Int64{
					paInt64AtLeastValidator{min: 1},
				},
			},
			"type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The type of the resource. Valid values: endpoint, queue, variablegroup. Default: endpoint.",
				Default:     raStaticStringDefault("endpoint"),
				Validators: []validator.String{
					raTypeValidator{},
				},
			},
			"authorized": schema.BoolAttribute{
				Required:    true,
				Description: "Indicates whether the resource is authorized for use.",
			},
		},
	}
}

// ── Validators ───────────────────────────────────────────────────────────────

type raTypeValidator struct{}

func (v raTypeValidator) Description(_ context.Context) string {
	return "type must be one of: endpoint, queue, variablegroup"
}

func (v raTypeValidator) MarkdownDescription(_ context.Context) string {
	return v.Description(context.Background())
}

func (v raTypeValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	valid := []string{"endpoint", "queue", "variablegroup"}
	val := strings.ToLower(req.ConfigValue.ValueString())
	for _, v := range valid {
		if val == v {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid type",
		fmt.Sprintf("type must be one of %v, got: %q", valid, req.ConfigValue.ValueString()))
}

// ── Inline plan-modifiers and defaults ───────────────────────────────────────
// Mirrors the pattern in resource_build_folder_framework.go.
// Sub-packages (stringplanmodifier, stringdefault) are not vendored.

type raUseStateForUnknownImpl struct{}

func raUseStateForUnknown() planmodifier.String { return raUseStateForUnknownImpl{} }

func (raUseStateForUnknownImpl) Description(_ context.Context) string {
	return "use prior state value for unknown"
}

func (raUseStateForUnknownImpl) MarkdownDescription(_ context.Context) string {
	return "use prior state value for unknown"
}

func (raUseStateForUnknownImpl) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type raRequiresReplaceStringImpl struct{}

func raRequiresReplaceString() planmodifier.String { return raRequiresReplaceStringImpl{} }

func (raRequiresReplaceStringImpl) Description(_ context.Context) string {
	return "requires replacement if changed"
}

func (raRequiresReplaceStringImpl) MarkdownDescription(_ context.Context) string {
	return "requires replacement if changed"
}

func (raRequiresReplaceStringImpl) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type raStaticStringDefaultImpl struct{ value string }

func raStaticStringDefault(v string) defaults.String { return raStaticStringDefaultImpl{value: v} }

func (d raStaticStringDefaultImpl) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d raStaticStringDefaultImpl) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%q`", d.value)
}

func (d raStaticStringDefaultImpl) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Configure ────────────────────────────────────────────────────────────────

func (r *ResourceAuthorizationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = agg
}

// ── CRUD ─────────────────────────────────────────────────────────────────────

func (r *ResourceAuthorizationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan resourceAuthorizationFrameworkModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.writeAndConfirm(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Error creating resource authorization", err.Error())
		return
	}
	plan.ID = types.StringValue(plan.ResourceID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ResourceAuthorizationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state resourceAuthorizationFrameworkModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	authorized, err := r.readAuthorized(ctx, state)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading resource authorization", fmt.Sprintf("%+v", err))
		return
	}
	state.Authorized = types.BoolValue(authorized)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ResourceAuthorizationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan resourceAuthorizationFrameworkModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.writeAndConfirm(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Error updating resource authorization", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ResourceAuthorizationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state resourceAuthorizationFrameworkModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Deletion works by setting authorized to false.
	state.Authorized = types.BoolValue(false)
	if _, err := raSendAuthorizedResourceToAPI(ctx, r.client, state); err != nil {
		resp.Diagnostics.AddError("Error deleting resource authorization", fmt.Sprintf("deleting authorized resource: %+v", err))
	}
}

// ── Helpers ──────────────────────────────────────────────────────────────────

const (
	// resourceAuthorizationPollTimeout bounds how long a write waits for a read to show it.
	resourceAuthorizationPollTimeout = time.Minute
	// resourceAuthorizationPollInterval is the pause between two reads while waiting.
	resourceAuthorizationPollInterval = 2 * time.Second
)

// writeAndConfirm sends the authorization and returns once the service shows what was written.
// The state is the plan only after the write's own response, or a read polled until it does,
// agrees with it; otherwise the error says why, instead of Terraform's "inconsistent result".
func (r *ResourceAuthorizationResource) writeAndConfirm(ctx context.Context, plan resourceAuthorizationFrameworkModel) error {
	want := plan.Authorized.ValueBool()
	refs, err := raSendAuthorizedResourceToAPI(ctx, r.client, plan)
	if err != nil {
		return fmt.Errorf("writing the authorization: %+v", err)
	}
	// The write answers with the authorized resources: an absent entry is a revoked one.
	if raAuthorizedIn(refs, plan.ResourceID.ValueString(), plan.Type.ValueString()) == want {
		return nil
	}

	interval := r.pollInterval
	if interval <= 0 {
		interval = resourceAuthorizationPollInterval
	}
	deadline := time.Now().Add(resourceAuthorizationPollTimeout)
	for {
		got, err := r.readAuthorized(ctx, plan)
		if err != nil {
			return fmt.Errorf("reading the authorization back: %+v", err)
		}
		if got == want {
			return nil
		}
		if !time.Now().Before(deadline) {
			return raUnconfirmedError(plan, want)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// raUnconfirmedError explains a write the service did not take: the usual cause of a refused
// revoke is a resource that is authorized for every pipeline.
func raUnconfirmedError(m resourceAuthorizationFrameworkModel, want bool) error {
	scope := "the project"
	if !m.DefinitionID.IsNull() && !m.DefinitionID.IsUnknown() {
		scope = fmt.Sprintf("build definition %d", m.DefinitionID.ValueInt64())
	}
	msg := fmt.Sprintf("the service still reports %s %q as authorized=%t for %s after the write",
		m.Type.ValueString(), m.ResourceID.ValueString(), !want, scope)
	if !want {
		msg += "; a resource that is authorized for all pipelines (for example a variable group with allow_access, or a betterado_pipeline_authorization without pipeline_id) stays authorized for every build definition until that is revoked"
	}
	return errors.New(msg)
}

func raExpandAuthorizedResource(m resourceAuthorizationFrameworkModel) (*build.DefinitionResourceReference, string, int) {
	resourceRef := build.DefinitionResourceReference{
		Authorized: converter.Bool(m.Authorized.ValueBool()),
		Id:         converter.String(m.ResourceID.ValueString()),
		Name:       nil,
		Type:       converter.String(m.Type.ValueString()),
	}
	defID := 0
	if !m.DefinitionID.IsNull() && !m.DefinitionID.IsUnknown() {
		defID = int(m.DefinitionID.ValueInt64())
	}
	return &resourceRef, m.ProjectID.ValueString(), defID
}

func raSendAuthorizedResourceToAPI(ctx context.Context, clients *client.AggregatedClient, m resourceAuthorizationFrameworkModel) (*[]build.DefinitionResourceReference, error) {
	resourceRef, projectID, definitionID := raExpandAuthorizedResource(m)
	if definitionID == 0 {
		return clients.BuildClient.AuthorizeProjectResources(ctx, build.AuthorizeProjectResourcesArgs{
			Resources: &[]build.DefinitionResourceReference{*resourceRef},
			Project:   &projectID,
		})
	}
	return clients.BuildClient.AuthorizeDefinitionResources(ctx, build.AuthorizeDefinitionResourcesArgs{
		Resources:    &[]build.DefinitionResourceReference{*resourceRef},
		Project:      &projectID,
		DefinitionId: &definitionID,
	})
}

// raAuthorizedIn reports whether refs lists the resource as authorized. A resource the list does
// not name is not authorized: the service leaves a revoked resource out.
func raAuthorizedIn(refs *[]build.DefinitionResourceReference, resourceID, resourceType string) bool {
	if refs == nil {
		return false
	}
	for _, ref := range *refs {
		if ref.Id == nil || *ref.Id != resourceID {
			continue
		}
		if ref.Type != nil && resourceType != "" && !strings.EqualFold(*ref.Type, resourceType) {
			continue
		}
		return ref.Authorized != nil && *ref.Authorized
	}
	return false
}

// readAuthorized asks the service whether the resource is authorized, for the build definition
// when definition_id is set and for the project otherwise.
func (r *ResourceAuthorizationResource) readAuthorized(ctx context.Context, m resourceAuthorizationFrameworkModel) (bool, error) {
	projectID := m.ProjectID.ValueString()
	resourceID := m.ResourceID.ValueString()
	resourceType := m.Type.ValueString()

	var refs *[]build.DefinitionResourceReference
	var err error
	if m.DefinitionID.IsNull() || m.DefinitionID.IsUnknown() {
		refs, err = r.client.BuildClient.GetProjectResources(ctx, build.GetProjectResourcesArgs{
			Project: &projectID,
			Type:    &resourceType,
			Id:      &resourceID,
		})
	} else {
		definitionID := int(m.DefinitionID.ValueInt64())
		refs, err = r.client.BuildClient.GetDefinitionResources(ctx, build.GetDefinitionResourcesArgs{
			Project:      &projectID,
			DefinitionId: &definitionID,
		})
	}
	if err != nil {
		return false, err
	}
	return raAuthorizedIn(refs, resourceID, resourceType), nil
}
