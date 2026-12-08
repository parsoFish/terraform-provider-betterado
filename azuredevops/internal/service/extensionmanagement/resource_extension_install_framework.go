package extensionmanagement

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ExtensionInstallResource)(nil)
	_ resource.ResourceWithConfigure   = (*ExtensionInstallResource)(nil)
	_ resource.ResourceWithImportState = (*ExtensionInstallResource)(nil)
)

// ExtensionInstallResource is the terraform-plugin-framework implementation of
// betterado_extension_install.
type ExtensionInstallResource struct {
	client *client.AggregatedClient
}

// NewExtensionInstallResource returns a new resource.Resource for betterado_extension_install.
func NewExtensionInstallResource() resource.Resource {
	return &ExtensionInstallResource{}
}

// ── stringNotEmpty validator ──────────────────────────────────────────────────

// stringNotEmptyValidator rejects empty or whitespace-only strings.
type stringNotEmptyValidator struct{}

func (v stringNotEmptyValidator) Description(_ context.Context) string {
	return "string must not be empty or whitespace"
}

func (v stringNotEmptyValidator) MarkdownDescription(_ context.Context) string {
	return "string must not be empty or whitespace"
}

func (v stringNotEmptyValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.TrimSpace(req.ConfigValue.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Empty String",
			"Value must not be empty or consist only of whitespace characters.",
		)
	}
}

// ── requiresReplaceString plan modifier ──────────────────────────────────────

type requiresReplaceStringModifier struct{}

func requiresReplaceString() planmodifier.String { return requiresReplaceStringModifier{} }

func (m requiresReplaceStringModifier) Description(_ context.Context) string {
	return "Forces replacement when value changes."
}

func (m requiresReplaceStringModifier) MarkdownDescription(_ context.Context) string {
	return "Forces replacement when value changes."
}

func (m requiresReplaceStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// ── useStateForUnknownString plan modifier ───────────────────────────────────

type useStateForUnknownStringModifier struct{}

func useStateForUnknownString() planmodifier.String { return useStateForUnknownStringModifier{} }

func (m useStateForUnknownStringModifier) Description(_ context.Context) string {
	return "Uses prior state value when plan value is unknown."
}

func (m useStateForUnknownStringModifier) MarkdownDescription(_ context.Context) string {
	return "Uses prior state value when plan value is unknown."
}

func (m useStateForUnknownStringModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── State model ───────────────────────────────────────────────────────────────

// extensionInstallModel is the Terraform state model for betterado_extension_install.
type extensionInstallModel struct {
	ID                             types.String  `tfsdk:"id"`
	PublisherID                    types.String  `tfsdk:"publisher_id"`
	ExtensionID                    types.String  `tfsdk:"extension_id"`
	Version                        types.String  `tfsdk:"version"`
	Disabled                       types.Bool    `tfsdk:"disabled"`
	UninstallReason                types.String  `tfsdk:"uninstall_reason"`
	UninstallReasonCode            types.String  `tfsdk:"uninstall_reason_code"`
	ExtensionName                  types.String  `tfsdk:"extension_name"`
	PublisherName                  types.String  `tfsdk:"publisher_name"`
	Scope                          types.List    `tfsdk:"scope"`
	BaseURI                        types.String  `tfsdk:"base_uri"`
	FallbackBaseURI                types.String  `tfsdk:"fallback_base_uri"`
	MarketplaceBaseURI             types.String  `tfsdk:"marketplace_base_uri"`
	Demands                        types.List    `tfsdk:"demands"`
	EventCallbacks                 types.Object  `tfsdk:"event_callbacks"`
	Files                          types.List    `tfsdk:"files"`
	Flags                          types.String  `tfsdk:"flags"`
	Language                       types.String  `tfsdk:"language"`
	Licensing                      types.List    `tfsdk:"licensing"`
	ManifestVersion                types.Float64 `tfsdk:"manifest_version"`
	RestrictedTo                   types.List    `tfsdk:"restricted_to"`
	ServiceInstanceType            types.String  `tfsdk:"service_instance_type"`
	LastPublished                  types.String  `tfsdk:"last_published"`
	RegistrationID                 types.String  `tfsdk:"registration_id"`
	InstallStateLastUpdated        types.String  `tfsdk:"install_state_last_updated"`
	InstallStateInstallationIssues types.List    `tfsdk:"install_state_installation_issues"`
	InstallStateFlags              types.String  `tfsdk:"install_state_flags"`
	LastVersionCheck               types.String  `tfsdk:"last_version_check"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ExtensionInstallResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_extension_install"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ExtensionInstallResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		DeprecationMessage: "Use betterado_extension, which manages the same installed extension. " +
			"betterado_extension_install will be removed in the next major version.",
		Description: "Manages the installation of an Azure DevOps Marketplace extension at the organization level. " +
			"`betterado_extension` manages the same installed extension and is the preferred resource: declare only " +
			"one of the two for an extension.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					useStateForUnknownString(),
				},
			},
			"publisher_id": schema.StringAttribute{
				Required:    true,
				Description: "The Azure DevOps Marketplace publisher identifier, for example `ms`.",
				Validators: []validator.String{
					stringNotEmptyValidator{},
				},
				PlanModifiers: []planmodifier.String{
					requiresReplaceString(),
				},
			},
			"extension_id": schema.StringAttribute{
				Required:    true,
				Description: "The Azure DevOps Marketplace extension identifier, for example `vss-code-search`.",
				Validators: []validator.String{
					stringNotEmptyValidator{},
				},
				PlanModifiers: []planmodifier.String{
					requiresReplaceString(),
				},
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The version of the extension to install. If omitted, the latest version is installed.",
				PlanModifiers: []planmodifier.String{
					useStateForUnknownString(),
				},
			},
			"disabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether the extension is disabled. Defaults to false. When unset, the current state of the extension is kept.",
				PlanModifiers: []planmodifier.Bool{
					extensionInstallUseStateForUnknownBool(),
				},
			},
		},
	}
	for name, attribute := range extensionInstallSchemaAttributes() {
		resp.Schema.Attributes[name] = attribute
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ExtensionInstallResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *ExtensionInstallResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model extensionInstallModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	publisherID := model.PublisherID.ValueString()
	extensionID := model.ExtensionID.ValueString()

	var versionPtr *string
	if !model.Version.IsNull() && !model.Version.IsUnknown() && model.Version.ValueString() != "" {
		versionPtr = converter.String(model.Version.ValueString())
	}

	installed, err := r.client.ExtensionManagementClient.InstallExtensionByName(ctx,
		extensionmanagement.InstallExtensionByNameArgs{
			PublisherName: &publisherID,
			ExtensionName: &extensionID,
			Version:       versionPtr,
		})
	if err != nil {
		resp.Diagnostics.AddError(
			"Error installing extension",
			fmt.Sprintf("Installing extension for Publisher: %s, Name: %s. Error: %v", publisherID, extensionID, err),
		)
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%s", publisherID, extensionID))
	if installed != nil && installed.PublisherId != nil && installed.ExtensionId != nil {
		model.ID = types.StringValue(fmt.Sprintf("%s/%s", *installed.PublisherId, *installed.ExtensionId))
	}

	// A new installation is enabled; a configured disabled = true has to be applied with a second call.
	expect := extensionInstallExpectation{version: model.Version.ValueString()}
	if !model.Disabled.IsNull() && !model.Disabled.IsUnknown() {
		disabled := model.Disabled.ValueBool()
		expect.disabled = &disabled
		if disabled {
			if err := r.setInstalledExtensionDisabled(ctx, publisherID, extensionID, installed, true); err != nil {
				resp.Diagnostics.AddError("Error disabling extension", err.Error())
				return
			}
		}
	}

	r.writeObservedState(ctx, &model, publisherID, extensionID, expect, &resp.State, &resp.Diagnostics)
}

func (r *ExtensionInstallResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model extensionInstallModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	publisherID := model.PublisherID.ValueString()
	extensionID := model.ExtensionID.ValueString()

	observation, err := r.readInstalledExtension(ctx, publisherID, extensionID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading extension",
			fmt.Sprintf("Get extension for Publisher: %s, Name: %s. Error: %v", publisherID, extensionID, err),
		)
		return
	}
	if observation == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	applyExtensionInstallObservation(&model, observation)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ExtensionInstallResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan extensionInstallModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state extensionInstallModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	publisherID := plan.PublisherID.ValueString()
	extensionID := plan.ExtensionID.ValueString()

	// The disabled flag the extension must end up with: the planned one, or the current one when the plan leaves
	// it unknown.
	disabled := state.Disabled.ValueBool()
	if !plan.Disabled.IsNull() && !plan.Disabled.IsUnknown() {
		disabled = plan.Disabled.ValueBool()
	}
	wantedVersion := ""
	if !plan.Version.IsNull() && !plan.Version.IsUnknown() {
		wantedVersion = plan.Version.ValueString()
	}

	// Only a change of the disabled flag or of the version reaches the service: the uninstall reason attributes
	// are kept in state and sent on destroy.
	if disabled != state.Disabled.ValueBool() || (wantedVersion != "" && wantedVersion != state.Version.ValueString()) {
		pinned := &extensionmanagement.InstalledExtension{}
		if wantedVersion != "" {
			pinned.Version = converter.String(wantedVersion)
		}
		if err := r.setInstalledExtensionDisabled(ctx, publisherID, extensionID, pinned, disabled); err != nil {
			resp.Diagnostics.AddError("Error updating extension", err.Error())
			return
		}
	}

	plan.ID = state.ID
	expect := extensionInstallExpectation{disabled: &disabled, version: wantedVersion}
	r.writeObservedState(ctx, &plan, publisherID, extensionID, expect, &resp.State, &resp.Diagnostics)
}

func (r *ExtensionInstallResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model extensionInstallModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	publisherID := model.PublisherID.ValueString()
	extensionID := model.ExtensionID.ValueString()

	args := extensionmanagement.UninstallExtensionByNameArgs{
		PublisherName: &publisherID,
		ExtensionName: &extensionID,
	}
	if !model.UninstallReason.IsNull() && !model.UninstallReason.IsUnknown() && model.UninstallReason.ValueString() != "" {
		args.Reason = converter.String(model.UninstallReason.ValueString())
	}
	if !model.UninstallReasonCode.IsNull() && !model.UninstallReasonCode.IsUnknown() && model.UninstallReasonCode.ValueString() != "" {
		args.ReasonCode = converter.String(model.UninstallReasonCode.ValueString())
	}

	if err := r.client.ExtensionManagementClient.UninstallExtensionByName(ctx, args); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError(
			"Error uninstalling extension",
			fmt.Sprintf("Uninstalling extension for Publisher: %s, Name: %s. Error: %v", publisherID, extensionID, err),
		)
	}
}

// ── Import ────────────────────────────────────────────────────────────────────

// ImportState accepts <publisher_id>/<extension_id>; the Read that follows fills in the rest.
func (r *ExtensionInstallResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Expected import ID in the format <publisher_id>/<extension_id>, got: %q", req.ID),
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("publisher_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("extension_id"), parts[1])...)
}

// ── Write helpers ─────────────────────────────────────────────────────────────

// setInstalledExtensionDisabled enables or disables an installed extension. The extension argument carries the
// version to pin, when one is wanted; only its Version is read.
func (r *ExtensionInstallResource) setInstalledExtensionDisabled(ctx context.Context, publisherID, extensionID string, extension *extensionmanagement.InstalledExtension, disabled bool) error {
	flags := extensionmanagement.ExtensionStateFlagsValues.None
	if disabled {
		flags = extensionmanagement.ExtensionStateFlagsValues.Disabled
	}

	body := &extensionmanagement.InstalledExtension{
		PublisherId: &publisherID,
		ExtensionId: &extensionID,
		InstallState: &extensionmanagement.InstalledExtensionState{
			Flags: converter.ToPtr(flags),
		},
	}
	if extension != nil && extension.Version != nil && *extension.Version != "" {
		body.Version = converter.String(*extension.Version)
	}

	if _, err := r.client.ExtensionManagementClient.UpdateInstalledExtension(ctx,
		extensionmanagement.UpdateInstalledExtensionArgs{Extension: body}); err != nil {
		return fmt.Errorf("update extension for Publisher: %s, Name: %s. Error: %v", publisherID, extensionID, err)
	}
	return nil
}

// writeObservedState builds the state after a write. The write responses do not carry the whole object (no assets,
// no state), so the state is built from a read that is polled until it shows what was written.
func (r *ExtensionInstallResource) writeObservedState(ctx context.Context, model *extensionInstallModel, publisherID, extensionID string, expect extensionInstallExpectation, state *tfsdk.State, diags *diag.Diagnostics) {
	observation, err := r.waitForInstalledExtension(ctx, publisherID, extensionID, expect)
	if err != nil {
		diags.AddError(
			"Error reading extension after write",
			fmt.Sprintf("Extension Publisher: %s, Name: %s. Error: %v", publisherID, extensionID, err),
		)
		return
	}
	applyExtensionInstallObservation(model, observation)
	diags.Append(state.Set(ctx, model)...)
}

// ── Expand / Flatten helpers ──────────────────────────────────────────────────

// expandExtensionInstall converts the Terraform model into an InstalledExtension struct
// suitable for API calls (e.g. UpdateInstalledExtension).
//
//nolint:unused // exercised by the tag-gated round-trip tests (resource_extension_install_framework_test.go)
func expandExtensionInstall(model *extensionInstallModel) *extensionmanagement.InstalledExtension {
	publisherID := model.PublisherID.ValueString()
	extensionID := model.ExtensionID.ValueString()

	ext := &extensionmanagement.InstalledExtension{
		PublisherId: &publisherID,
		ExtensionId: &extensionID,
	}

	if !model.Version.IsNull() && !model.Version.IsUnknown() {
		ext.Version = converter.String(model.Version.ValueString())
	}

	flags := extensionmanagement.ExtensionStateFlagsValues.None
	if !model.Disabled.IsNull() && !model.Disabled.IsUnknown() && model.Disabled.ValueBool() {
		flags = extensionmanagement.ExtensionStateFlagsValues.Disabled
	}
	ext.InstallState = &extensionmanagement.InstalledExtensionState{
		Flags: converter.ToPtr(flags),
	}

	return ext
}

// flattenExtensionInstall populates the model from an InstalledExtension API response.
func flattenExtensionInstall(model *extensionInstallModel, ext *extensionmanagement.InstalledExtension) {
	if ext.PublisherId != nil {
		model.PublisherID = types.StringValue(*ext.PublisherId)
	}
	if ext.ExtensionId != nil {
		model.ExtensionID = types.StringValue(*ext.ExtensionId)
	}
	if ext.Version != nil {
		model.Version = types.StringValue(*ext.Version)
	} else {
		model.Version = types.StringValue("")
	}

	var flags *extensionmanagement.ExtensionStateFlags
	if ext.InstallState != nil {
		flags = ext.InstallState.Flags
	}
	model.Disabled = types.BoolValue(extensionInstallIsDisabled(flags))

	flattenExtensionInstallDetails(model, ext)
}

// applyExtensionInstallObservation fills the model from one read: the installed extension and its state.
func applyExtensionInstallObservation(model *extensionInstallModel, observation *extensionInstallObservation) {
	flattenExtensionInstall(model, observation.extension)
	flattenExtensionInstallState(model, observation.state)
	if model.ID.IsNull() || model.ID.IsUnknown() {
		model.ID = types.StringValue(fmt.Sprintf("%s/%s", model.PublisherID.ValueString(), model.ExtensionID.ValueString()))
	}
}
