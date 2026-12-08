package extension

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ExtensionResource)(nil)
	_ resource.ResourceWithConfigure   = (*ExtensionResource)(nil)
	_ resource.ResourceWithImportState = (*ExtensionResource)(nil)
)

// ── Plan modifier helpers ─────────────────────────────────────────────────────

// extensionUseStateForUnknownString copies the prior state value when the plan
// value is unknown (prevents perpetual diffs for computed-only string attributes).
type extensionUseStateForUnknownString struct{}

func extensionUseStateForUnknown() planmodifier.String { return extensionUseStateForUnknownString{} }

func (m extensionUseStateForUnknownString) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m extensionUseStateForUnknownString) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m extensionUseStateForUnknownString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// extensionRequiresReplaceString marks the resource for replacement when the
// attribute value changes from what is in state.
type extensionRequiresReplaceString struct{}

func extensionRequiresReplace() planmodifier.String { return extensionRequiresReplaceString{} }
func (m extensionRequiresReplaceString) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m extensionRequiresReplaceString) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m extensionRequiresReplaceString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// extensionUseStateForUnknownBoolMod copies the prior state value for Bool attributes.
type extensionUseStateForUnknownBoolMod struct{}

func extensionUseStateForUnknownBool() planmodifier.Bool {
	return extensionUseStateForUnknownBoolMod{}
}

func (m extensionUseStateForUnknownBoolMod) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m extensionUseStateForUnknownBoolMod) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m extensionUseStateForUnknownBoolMod) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// extensionUseStateForUnknownList copies the prior state value for List attributes.
type extensionUseStateForUnknownList struct{}

func extensionUseStateForUnknownListMod() planmodifier.List { return extensionUseStateForUnknownList{} }

func (m extensionUseStateForUnknownList) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m extensionUseStateForUnknownList) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m extensionUseStateForUnknownList) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// extensionNotBlank is the pattern a publisher or extension identifier must match: at least one
// character that is not whitespace, which is what the install route needs in its URL.
var extensionNotBlank = regexp.MustCompile(`\S`)

// extensionIdentifierValidators rejects an empty or whitespace-only publisher or extension id at plan time.
func extensionIdentifierValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(extensionNotBlank, "must not be empty or consist only of whitespace"),
	}
}

// ExtensionResource is the terraform-plugin-framework implementation of betterado_extension.
type ExtensionResource struct {
	client *client.AggregatedClient
}

// NewExtensionResource returns a new resource.Resource for betterado_extension.
func NewExtensionResource() resource.Resource {
	return &ExtensionResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ExtensionResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_extension"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ExtensionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of this resource (publisher_id/extension_id).",
			PlanModifiers: []planmodifier.String{
				extensionUseStateForUnknown(),
			},
		},
		"extension_id": schema.StringAttribute{
			Required:    true,
			Description: "The Azure DevOps Marketplace extension identifier, for example `vss-code-search`.",
			Validators:  extensionIdentifierValidators(),
			PlanModifiers: []planmodifier.String{
				extensionRequiresReplace(),
			},
		},
		"publisher_id": schema.StringAttribute{
			Required:    true,
			Description: "The Azure DevOps Marketplace publisher identifier, for example `ms`.",
			Validators:  extensionIdentifierValidators(),
			PlanModifiers: []planmodifier.String{
				extensionRequiresReplace(),
			},
		},
		"disabled": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Description: "Whether the extension is disabled. Defaults to false when not set.",
			PlanModifiers: []planmodifier.Bool{
				extensionUseStateForUnknownBool(),
			},
		},
		"version": schema.StringAttribute{
			Optional: true,
			Computed: true,
			Description: "The version of the extension to install. If not specified, the latest version is installed. " +
				"The service installs and keeps the latest published version of a Marketplace extension: setting a version other than the one installed fails the apply.",
			PlanModifiers: []planmodifier.String{
				extensionUseStateForUnknown(),
			},
		},
		"extension_name": schema.StringAttribute{
			Computed:    true,
			Description: "The display name of the extension.",
			PlanModifiers: []planmodifier.String{
				extensionUseStateForUnknown(),
			},
		},
		"publisher_name": schema.StringAttribute{
			Computed:    true,
			Description: "The display name of the publisher.",
			PlanModifiers: []planmodifier.String{
				extensionUseStateForUnknown(),
			},
		},
		"scope": schema.ListAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The list of OAuth scopes required by the extension.",
			PlanModifiers: []planmodifier.List{
				extensionUseStateForUnknownListMod(),
			},
		},
		"uninstall_reason": schema.StringAttribute{
			Optional:    true,
			Description: "The reason sent to the service when the extension is uninstalled on destroy. It is not read back, so it is not set by an import.",
		},
		"uninstall_reason_code": schema.StringAttribute{
			Optional:    true,
			Description: "The reason code sent to the service when the extension is uninstalled on destroy. It is not read back, so it is not set by an import.",
		},
	}
	for name, attribute := range extensionResourceDetailAttributes() {
		attributes[name] = attribute
	}
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps Extension installation at the organization level: declare it once for an " +
			"extension. A betterado_extension_install resource (removed in 3.0.0) is carried over with a `moved` block " +
			"(Terraform 1.8 or later), without uninstalling the extension.",
		Attributes: attributes,
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ExtensionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// extensionModel is the Terraform state model for betterado_extension.
type extensionModel struct {
	ID                  types.String `tfsdk:"id"`
	ExtensionID         types.String `tfsdk:"extension_id"`
	PublisherID         types.String `tfsdk:"publisher_id"`
	UninstallReason     types.String `tfsdk:"uninstall_reason"`
	UninstallReasonCode types.String `tfsdk:"uninstall_reason_code"`
	extensionRead
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *ExtensionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model extensionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	publisherID := model.PublisherID.ValueString()
	extensionID := model.ExtensionID.ValueString()

	installArgs := extensionmanagement.InstallExtensionByNameArgs{
		PublisherName: &publisherID,
		ExtensionName: &extensionID,
	}
	if version := extensionPlannedVersion(model.Version); version != "" {
		installArgs.Version = converter.String(version)
	}

	installed, err := r.client.ExtensionManagementClient.InstallExtensionByName(ctx, installArgs)
	if err != nil {
		resp.Diagnostics.AddError(
			"Installing Azure DevOps Extension",
			fmt.Sprintf("Installing extension for Publisher: %s, Name: %s. Error: %v", publisherID, extensionID, err),
		)
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%s", publisherID, extensionID))
	if installed != nil && installed.PublisherId != nil && installed.ExtensionId != nil {
		model.ID = types.StringValue(fmt.Sprintf("%s/%s", *installed.PublisherId, *installed.ExtensionId))
	}

	// From here the extension is installed. When a later step fails the identity is still saved, so
	// Terraform marks the resource tainted and destroys it, rather than leaving an installed
	// extension that no state knows about.
	failAfterInstall := func(diags diag.Diagnostics) {
		resp.Diagnostics.Append(diags...)
		resp.Diagnostics.Append(resp.State.Set(ctx, extensionInstalledOnly(model))...)
	}

	// Apply disabled flag if explicitly set (not null).
	if !model.Disabled.IsNull() && !model.Disabled.IsUnknown() {
		if err := r.setDisabledState(ctx, publisherID, extensionID, extensionPlannedVersion(model.Version), model.Disabled.ValueBool()); err != nil {
			var diags diag.Diagnostics
			diags.AddError("Setting extension disabled state", err.Error())
			failAfterInstall(diags)
			return
		}
	}

	if diags := r.refreshAfterWrite(ctx, &model, "Reading Azure DevOps Extension after create"); diags.HasError() {
		failAfterInstall(diags)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ExtensionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model extensionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	snapshot, err := loadExtensionSnapshot(ctx, r.client, model.PublisherID.ValueString(), model.ExtensionID.ValueString())
	if err != nil {
		if errors.Is(err, errExtensionNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Reading Azure DevOps Extension", err.Error())
		return
	}

	resp.Diagnostics.Append(extensionApplySnapshot(ctx, &model, snapshot)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ExtensionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan extensionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state extensionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID

	// The service is only called when the disabled state or the version changes: the uninstall
	// reason and reason code are used on destroy and have nothing to update. A null disabled
	// (not set, nothing known yet) does not trigger an update call.
	disabledKnown := !plan.Disabled.IsNull() && !plan.Disabled.IsUnknown()
	changed := (disabledKnown && !plan.Disabled.Equal(state.Disabled)) ||
		(extensionPlannedVersion(plan.Version) != "" && !plan.Version.Equal(state.Version))
	if changed && disabledKnown {
		if err := r.setDisabledState(ctx, plan.PublisherID.ValueString(), plan.ExtensionID.ValueString(), extensionPlannedVersion(plan.Version), plan.Disabled.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Updating Azure DevOps Extension", err.Error())
			return
		}
	}

	resp.Diagnostics.Append(r.refreshAfterWrite(ctx, &plan, "Reading Azure DevOps Extension after update")...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ExtensionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model extensionModel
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
	if !model.UninstallReason.IsNull() && !model.UninstallReason.IsUnknown() {
		args.Reason = converter.String(model.UninstallReason.ValueString())
	}
	if !model.UninstallReasonCode.IsNull() && !model.UninstallReasonCode.IsUnknown() {
		args.ReasonCode = converter.String(model.UninstallReasonCode.ValueString())
	}

	if err := r.client.ExtensionManagementClient.UninstallExtensionByName(ctx, args); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError(
			"Uninstalling Azure DevOps Extension",
			fmt.Sprintf("Uninstalling extension for Publisher: %s, Name: %s. Error: %v", publisherID, extensionID, err),
		)
	}
}

// ── Import ────────────────────────────────────────────────────────────────────

func (r *ExtensionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Expected import ID in the format <publisher_id>/<extension_id>, got: %s", req.ID),
		)
		return
	}

	snapshot, err := loadExtensionSnapshot(ctx, r.client, parts[0], parts[1])
	if err != nil {
		resp.Diagnostics.AddError("Reading Azure DevOps Extension during import", fmt.Sprintf("Extension %s: %v", req.ID, err))
		return
	}

	model := extensionModel{
		ID:          types.StringValue(req.ID),
		PublisherID: types.StringValue(parts[0]),
		ExtensionID: types.StringValue(parts[1]),
	}
	resp.Diagnostics.Append(extensionApplySnapshot(ctx, &model, snapshot)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// extensionPlannedVersion is the version a plan or state asks for, empty when none is set yet.
func extensionPlannedVersion(version types.String) string {
	if version.IsNull() || version.IsUnknown() {
		return ""
	}
	return version.ValueString()
}

// extensionInstalledOnly is the state of an extension that was installed but not read back: the
// identity, and the version and disabled state only where the plan already knows them.
func extensionInstalledOnly(model extensionModel) extensionModel {
	read := extensionModel{}.extensionRead
	read.Disabled = types.BoolNull()
	if !model.Disabled.IsUnknown() {
		read.Disabled = model.Disabled
	}
	read.Version = types.StringNull()
	if !model.Version.IsUnknown() {
		read.Version = model.Version
	}
	read.ExtensionName, read.PublisherName = types.StringNull(), types.StringNull()
	read.Scope = types.ListNull(types.StringType)
	read.BaseURI, read.FallbackBaseURI, read.MarketplaceBaseURI = types.StringNull(), types.StringNull(), types.StringNull()
	read.Demands = types.ListNull(types.StringType)
	read.EventCallbacks = types.ObjectNull(extensionEventCallbacksAttrTypes)
	read.Files = types.ListNull(types.ObjectType{AttrTypes: extensionFileAttrTypes})
	read.Flags, read.Language = types.StringNull(), types.StringNull()
	read.Licensing = types.ObjectNull(extensionLicensingAttrTypes)
	read.ManifestVersion = types.Float64Null()
	read.RestrictedTo = types.ListNull(types.StringType)
	read.ServiceInstanceType, read.LastPublished, read.RegistrationID = types.StringNull(), types.StringNull(), types.StringNull()
	read.InstallStateLastUpdated = types.StringNull()
	read.InstallStateInstallationIssues = types.ListNull(types.ObjectType{AttrTypes: extensionInstallIssueAttrTypes})
	read.InstallStateFlags, read.LastVersionCheck = types.StringNull(), types.StringNull()
	model.extensionRead = read
	return model
}

// extensionApplySnapshot copies what the service reports into the model; the identifiers are
// taken from the service too, so a differently cased import id settles on the stored spelling.
func extensionApplySnapshot(ctx context.Context, model *extensionModel, snapshot *extensionSnapshot) diag.Diagnostics {
	read, diags := newExtensionRead(ctx, snapshot.extension, snapshot.lastVersionCheck)
	if diags.HasError() {
		return diags
	}
	model.extensionRead = read
	if snapshot.extension.ExtensionId != nil {
		model.ExtensionID = types.StringValue(*snapshot.extension.ExtensionId)
	}
	if snapshot.extension.PublisherId != nil {
		model.PublisherID = types.StringValue(*snapshot.extension.PublisherId)
	}
	return diags
}

// refreshAfterWrite fills the model from the service after an install or an update. The read
// waits until the service shows the version and the disabled state that were written.
func (r *ExtensionResource) refreshAfterWrite(ctx context.Context, model *extensionModel, summary string) diag.Diagnostics {
	var diags diag.Diagnostics
	wantVersion := extensionPlannedVersion(model.Version)
	wantDisabled := !model.Disabled.IsNull() && !model.Disabled.IsUnknown()
	disabled := model.Disabled.ValueBool()

	ready := func(snapshot *extensionSnapshot) (bool, string) {
		seenVersion := "none"
		if snapshot.extension.Version != nil {
			seenVersion = *snapshot.extension.Version
		}
		seenDisabled := false
		if snapshot.extension.InstallState != nil {
			seenDisabled = extensionIsDisabled(snapshot.extension.InstallState.Flags)
		}
		seen := fmt.Sprintf("the service shows version %s, disabled %t", seenVersion, seenDisabled)
		if wantVersion != "" && seenVersion != wantVersion {
			return false, seen + "; the service installs the latest published version of an extension, so a version other than the installed one is not applied"
		}
		if wantDisabled && seenDisabled != disabled {
			return false, seen
		}
		return true, seen
	}
	snapshot, err := awaitExtensionSnapshot(ctx, r.client, model.PublisherID.ValueString(), model.ExtensionID.ValueString(), "the written version and disabled state", ready)
	if err != nil {
		diags.AddError(summary, err.Error())
		return diags
	}
	diags.Append(extensionApplySnapshot(ctx, model, snapshot)...)
	return diags
}

// setDisabledState calls UpdateInstalledExtension to enable or disable the extension.
func (r *ExtensionResource) setDisabledState(ctx context.Context, publisherID, extensionID, version string, disabled bool) error {
	flags := extensionmanagement.ExtensionStateFlagsValues.None
	if disabled {
		flags = extensionmanagement.ExtensionStateFlagsValues.Disabled
	}

	ext := &extensionmanagement.InstalledExtension{
		PublisherId: &publisherID,
		ExtensionId: &extensionID,
		InstallState: &extensionmanagement.InstalledExtensionState{
			Flags: converter.ToPtr(flags),
		},
	}
	if version != "" {
		ext.Version = converter.String(version)
	}

	_, err := r.client.ExtensionManagementClient.UpdateInstalledExtension(ctx, extensionmanagement.UpdateInstalledExtensionArgs{
		Extension: ext,
	})
	if err != nil {
		return fmt.Errorf("Update extension for Publisher: %s, Name: %s. Error: %v", publisherID, extensionID, err)
	}
	return nil
}
