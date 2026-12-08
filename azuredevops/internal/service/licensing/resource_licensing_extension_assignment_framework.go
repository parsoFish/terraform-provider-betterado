package licensing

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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = (*ExtensionAssignmentResource)(nil)
	_ resource.ResourceWithConfigure   = (*ExtensionAssignmentResource)(nil)
	_ resource.ResourceWithImportState = (*ExtensionAssignmentResource)(nil)
)

const (
	// licensingExtensionAssignmentPollInterval is how often a write is checked against the
	// service's view of the assignment: the service is eventually consistent after a write.
	licensingExtensionAssignmentPollInterval = 2 * time.Second
	// licensingExtensionAssignmentPollTimeout bounds that wait.
	licensingExtensionAssignmentPollTimeout = 2 * time.Minute
	// licensingExtensionAssignedStatus is the status the service reports for a user holding the extension.
	licensingExtensionAssignedStatus = "assigned"
	// licensingExtensionResultError is the result of a failed operation on one user.
	licensingExtensionResultError = "error"
)

var (
	// licensingExtensionAssignmentUserIDRegexp matches the textual form of a user id.
	licensingExtensionAssignmentUserIDRegexp = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// licensingExtensionAssignmentExtensionIDRegexp matches a gallery id, <publisher>.<extension>.
	licensingExtensionAssignmentExtensionIDRegexp = regexp.MustCompile(`^[^./\s]+\.[^/\s]+$`)
)

// ExtensionAssignmentResource is the betterado_licensing_extension_assignment resource: one
// extension licence held by one user of the organization.
type ExtensionAssignmentResource struct {
	client       *client.AggregatedClient
	pollInterval time.Duration
	pollTimeout  time.Duration
}

// NewExtensionAssignmentResource returns the betterado_licensing_extension_assignment resource.
func NewExtensionAssignmentResource() resource.Resource {
	return &ExtensionAssignmentResource{
		pollInterval: licensingExtensionAssignmentPollInterval,
		pollTimeout:  licensingExtensionAssignmentPollTimeout,
	}
}

// extensionAssignmentModel is the state of the resource.
type extensionAssignmentModel struct {
	ID               types.String `tfsdk:"id"`
	ExtensionID      types.String `tfsdk:"extension_id"`
	UserID           types.String `tfsdk:"user_id"`
	LicensingSource  types.String `tfsdk:"licensing_source"`
	IsAutoAssignment types.Bool   `tfsdk:"is_auto_assignment"`
}

func (r *ExtensionAssignmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_licensing_extension_assignment"
}

func (r *ExtensionAssignmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Assigns an installed Marketplace extension to one user of the Azure DevOps organization, taking one of the extension's seats, and revokes it on destroy. " +
			"Assigning a paid extension is billed by the Marketplace: only declare this for an extension whose seats you mean to use. " +
			"Replaces the deprecated extensions list of a user entitlement.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<extension_id>/<user_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"extension_id": schema.StringAttribute{
				Required:      true,
				Description:   "The gallery id of the installed extension, `<publisher>.<extension>`. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.RegexMatches(licensingExtensionAssignmentExtensionIDRegexp, "must be of the form <publisher>.<extension>")},
			},
			"user_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the organization user to assign the extension to (the `id` of the user's account entitlement). Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"licensing_source": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString(string(licensing.LicensingSourceValues.Account)),
				Description:   "Where the seat is taken from: `account`, `msdn`, `profile`, `auto`, `trial` or `gitHub`. Defaults to `account`. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{stringvalidator.OneOf(
					string(licensing.LicensingSourceValues.Account),
					string(licensing.LicensingSourceValues.Msdn),
					string(licensing.LicensingSourceValues.Profile),
					string(licensing.LicensingSourceValues.Auto),
					string(licensing.LicensingSourceValues.Trial),
					string(licensing.LicensingSourceValues.GitHub),
				)},
			},
			"is_auto_assignment": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				Description:   "Whether the assignment is an automatic one (made on the user's behalf), rather than an explicit one. Defaults to false. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *ExtensionAssignmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = licensingDataSourceClient(req.ProviderData, &resp.Diagnostics)
}

// licensingExtensionAssignmentID is the id of one assignment.
func licensingExtensionAssignmentID(extensionID, userID string) string {
	return extensionID + "/" + userID
}

func (r *ExtensionAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan extensionAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	userID, err := uuid.Parse(plan.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("user_id"), "Invalid user_id", err.Error())
		return
	}
	extensionID := plan.ExtensionID.ValueString()
	source := licensing.LicensingSource(plan.LicensingSource.ValueString())
	auto := plan.IsAutoAssignment.ValueBool()

	results, err := r.client.LicensingClient.AssignExtensionToUsers(ctx, licensing.AssignExtensionToUsersArgs{Body: &licensing.ExtensionAssignment{
		ExtensionGalleryId: &extensionID,
		UserIds:            &[]uuid.UUID{userID},
		LicensingSource:    &source,
		IsAutoAssignment:   &auto,
	}})
	if err != nil {
		resp.Diagnostics.AddError("Assigning the extension failed", fmt.Sprintf("extension %q, user %s: %s", extensionID, userID, err))
		return
	}
	if msg := licensingExtensionFailure(results); msg != "" {
		resp.Diagnostics.AddError("The service refused to assign the extension", fmt.Sprintf("extension %q, user %s: %s", extensionID, userID, msg))
		return
	}

	plan.ID = types.StringValue(licensingExtensionAssignmentID(extensionID, plan.UserID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The state is saved before the wait: an assignment that the service is slow to show is
	// then tainted and replaced on the next apply, not left behind unmanaged.
	if err := r.waitForAssignment(ctx, extensionID, plan.UserID.ValueString(), true); err != nil {
		resp.Diagnostics.AddError("The assignment did not show up", err.Error())
	}
}

func (r *ExtensionAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state extensionAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	assigned, err := r.isAssigned(ctx, state.ExtensionID.ValueString(), state.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the extension assignment failed", err.Error())
		return
	}
	if !assigned {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(licensingExtensionAssignmentID(state.ExtensionID.ValueString(), state.UserID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never reached: every attribute replaces the resource. It copies the plan so that a
// provider upgrade that makes an attribute updatable cannot silently drop a change.
func (r *ExtensionAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan extensionAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ExtensionAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state extensionAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	userID, err := uuid.Parse(state.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("user_id"), "Invalid user_id", err.Error())
		return
	}
	extensionID := state.ExtensionID.ValueString()

	results, err := r.client.LicensingClient.RevokeExtensionFromUsers(ctx, licensing.RevokeExtensionFromUsersArgs{
		ExtensionId: &extensionID,
		UserIds:     &[]uuid.UUID{userID},
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Revoking the extension failed", fmt.Sprintf("extension %q, user %s: %s", extensionID, userID, err))
		return
	}
	if msg := licensingExtensionFailure(results); msg != "" {
		resp.Diagnostics.AddError("The service refused to revoke the extension", fmt.Sprintf("extension %q, user %s: %s", extensionID, userID, msg))
		return
	}
	if err := r.waitForAssignment(ctx, extensionID, state.UserID.ValueString(), false); err != nil {
		resp.Diagnostics.AddError("The revocation did not show up", err.Error())
	}
}

// ImportState reads `<extension_id>/<user_id>`. The licensing source and the auto-assignment flag
// are not readable, so an import takes their defaults.
func (r *ExtensionAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	extensionID, userID, ok := strings.Cut(req.ID, "/")
	if !ok || extensionID == "" || userID == "" {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("expected <extension_id>/<user_id>, got %q", req.ID))
		return
	}
	if _, err := uuid.Parse(userID); err != nil {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("the user id %q is not a UUID: %s", userID, err))
		return
	}
	state := extensionAssignmentModel{
		ID:               types.StringValue(licensingExtensionAssignmentID(extensionID, userID)),
		ExtensionID:      types.StringValue(extensionID),
		UserID:           types.StringValue(userID),
		LicensingSource:  types.StringValue(string(licensing.LicensingSourceValues.Account)),
		IsAutoAssignment: types.BoolValue(false),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// isAssigned reports whether the service lists the user as holding the extension. An extension the
// service does not know is not assigned to anyone.
func (r *ExtensionAssignmentResource) isAssigned(ctx context.Context, extensionID, userID string) (bool, error) {
	if r.client == nil || r.client.LicensingClient == nil {
		return false, fmt.Errorf("the licensing client is not configured")
	}
	status, err := r.client.LicensingClient.GetExtensionStatusForUsers(ctx, licensing.GetExtensionStatusForUsersArgs{ExtensionId: &extensionID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("reading the status of extension %q: %w", extensionID, err)
	}
	if status == nil {
		return false, nil
	}
	for id, details := range *status {
		if strings.EqualFold(id, userID) && details.AssignmentStatus != nil {
			return strings.EqualFold(*details.AssignmentStatus, licensingExtensionAssignedStatus), nil
		}
	}
	return false, nil
}

// waitForAssignment polls until the service's view of the assignment equals want: the service is
// eventually consistent after a write. It stops at the poll timeout or when ctx ends.
func (r *ExtensionAssignmentResource) waitForAssignment(ctx context.Context, extensionID, userID string, want bool) error {
	deadline := time.NewTimer(r.pollTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()
	for {
		assigned, err := r.isAssigned(ctx, extensionID, userID)
		if err != nil {
			return err
		}
		if assigned == want {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for extension %q and user %s to be assigned=%t: %w", extensionID, userID, want, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("extension %q and user %s were still not assigned=%t after %s", extensionID, userID, want, r.pollTimeout)
		case <-ticker.C:
		}
	}
}

// licensingExtensionFailure returns the message of the first failed operation, or "".
func licensingExtensionFailure(results *[]licensing.ExtensionOperationResult) string {
	if results == nil {
		return ""
	}
	for _, res := range *results {
		if res.Result != nil && strings.EqualFold(*res.Result, licensingExtensionResultError) {
			if res.Message != nil && *res.Message != "" {
				return *res.Message
			}
			return "the service reported an error without a message"
		}
	}
	return ""
}
