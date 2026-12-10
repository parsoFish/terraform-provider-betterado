package feed

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance at compile time.
var (
	_ resource.Resource                = &feedPermissionFrameworkResource{}
	_ resource.ResourceWithImportState = &feedPermissionFrameworkResource{}
)

// feedPermissionFrameworkResource is the terraform-plugin-framework implementation
// of betterado_feed_permission.
type feedPermissionFrameworkResource struct {
	client *client.AggregatedClient

	// pollInterval and pollTimeout bound the wait for a written permission to
	// become visible. Zero values use the package defaults; tests shorten them.
	pollInterval time.Duration
	pollTimeout  time.Duration
}

// NewFeedPermissionResource returns a new framework resource for betterado_feed_permission.
func NewFeedPermissionResource() resource.Resource {
	return &feedPermissionFrameworkResource{}
}

// ── Model ─────────────────────────────────────────────────────────────────────

type feedPermissionModel struct {
	ID                 types.String `tfsdk:"id"`
	FeedID             types.String `tfsdk:"feed_id"`
	IdentityDescriptor types.String `tfsdk:"identity_descriptor"`
	IdentityID         types.String `tfsdk:"identity_id"`
	Role               types.String `tfsdk:"role"`
	ProjectID          types.String `tfsdk:"project_id"`
	DisplayName        types.String `tfsdk:"display_name"`
	IsInheritedRole    types.Bool   `tfsdk:"is_inherited_role"`
}

// ── Metadata / Schema ─────────────────────────────────────────────────────────

func (r *feedPermissionFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_permission"
}

func (r *feedPermissionFrameworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages feed permissions in Azure DevOps Artifacts.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The unique identifier of this feed permission resource: <feed_id>/<identity_descriptor>, or <project_id>/<feed_id>/<identity_descriptor> for a project-scoped feed (the import ID form).",
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the feed.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"identity_descriptor": schema.StringAttribute{
				Required:    true,
				Description: "The identity descriptor of the group or user.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
				Validators: []validator.String{
					stringNotWhiteSpace(),
				},
			},
			"identity_id": schema.StringAttribute{
				Computed:    true,
				Description: "The identity ID resolved from the descriptor.",
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"role": schema.StringAttribute{
				Required:    true,
				Description: "The role to assign: reader, contributor, administrator, or collaborator.",
				Validators: []validator.String{
					stringOneOf("reader", "contributor", "administrator", "collaborator"),
				},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The project ID (UUID) for a project-scoped feed. Omit for org-scoped feeds.",
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"display_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The display name for the permission entry.",
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
				Validators: []validator.String{
					stringNotWhiteSpace(),
				},
			},
			"is_inherited_role": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service reports the role as inherited rather than set directly on the feed. Inherited roles are not managed by this resource.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *feedPermissionFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *feedPermissionFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_permission Create: provider client not configured")
		return
	}

	var model feedPermissionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := model.FeedID.ValueString()
	identityDescriptor := model.IdentityDescriptor.ValueString()
	role := feedapi.FeedRole(model.Role.ValueString())
	projectID := model.ProjectID.ValueString()
	displayName := model.DisplayName.ValueString()

	// Resolve the identity.
	identityResp, err := r.resolveIdentity(ctx, identityDescriptor)
	if err != nil {
		resp.Diagnostics.AddError("Identity resolution error",
			fmt.Sprintf("resolving identity %s: %s", identityDescriptor, err))
		return
	}

	// Check for conflict — permission must not already exist.
	existing, findErr := r.findPermission(ctx, feedID, projectID, *identityResp.Descriptor)
	if findErr != nil && !utils.ResponseWasNotFound(findErr) {
		resp.Diagnostics.AddError("Pre-create check error",
			fmt.Sprintf("checking existing feed permission for feed %s / identity %s: %s", feedID, identityDescriptor, findErr))
		return
	}
	if existing != nil {
		resp.Diagnostics.AddError("Conflict",
			fmt.Sprintf("Feed Permission for Feed : %s and Identity : %s already exists", feedID, identityDescriptor))
		return
	}

	_, err = r.client.FeedClient.SetFeedPermissions(ctx, feedapi.SetFeedPermissionsArgs{
		FeedId:  &feedID,
		Project: nilIfEmpty(projectID),
		FeedPermission: &[]feedapi.FeedPermission{
			{
				DisplayName:        &displayName,
				IdentityDescriptor: identityResp.Descriptor,
				IdentityId:         identityResp.Id,
				Role:               &role,
			},
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error",
			fmt.Sprintf("creating feed permission for feed %s / identity %s: %s", feedID, identityDescriptor, err))
		return
	}

	// Wait until the permission is visible with the role just written (ADO
	// propagation delay); state is built from that row, never from a read that
	// may still show the old one.
	perm, pollErr := r.waitForPermission(ctx, feedID, projectID, *identityResp.Descriptor, role)
	if pollErr != nil {
		resp.Diagnostics.AddError("Sync error",
			fmt.Sprintf("waiting for feed permission to sync: %s", pollErr))
		return
	}

	model.ID = types.StringValue(feedPermissionResourceID(projectID, feedID, identityDescriptor))
	model.IdentityID = types.StringValue(identityResp.Id.String())
	feedPermissionApplyRow(&model, perm, false)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *feedPermissionFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_permission Read: provider client not configured")
		return
	}

	var model feedPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := model.FeedID.ValueString()
	identityDescriptor := model.IdentityDescriptor.ValueString()
	projectID := model.ProjectID.ValueString()

	identityResp, err := r.resolveIdentity(ctx, identityDescriptor)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Identity error",
			fmt.Sprintf("resolving identity %s: %s", identityDescriptor, err))
		return
	}

	perm, err := r.findPermission(ctx, feedID, projectID, *identityResp.Descriptor)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("reading feed permission for feed %s / identity %s: %s", feedID, identityDescriptor, err))
		return
	}

	if perm == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	if perm.Role != nil {
		model.Role = types.StringValue(string(*perm.Role))
	}
	model.ID = types.StringValue(feedPermissionResourceID(projectID, feedID, identityDescriptor))
	model.IdentityDescriptor = types.StringValue(identityDescriptor)
	model.IdentityID = types.StringValue(identityResp.Id.String())
	feedPermissionApplyRow(&model, perm, true)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *feedPermissionFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_permission Update: provider client not configured")
		return
	}

	var plan feedPermissionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state feedPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := state.FeedID.ValueString()
	identityDescriptor := state.IdentityDescriptor.ValueString()
	role := feedapi.FeedRole(plan.Role.ValueString())
	projectID := state.ProjectID.ValueString()
	displayName := plan.DisplayName.ValueString()

	identityResp, err := r.resolveIdentity(ctx, identityDescriptor)
	if err != nil {
		resp.Diagnostics.AddError("Identity error",
			fmt.Sprintf("resolving identity %s during update: %s", identityDescriptor, err))
		return
	}

	_, err = r.client.FeedClient.SetFeedPermissions(ctx, feedapi.SetFeedPermissionsArgs{
		FeedId:  &feedID,
		Project: nilIfEmpty(projectID),
		FeedPermission: &[]feedapi.FeedPermission{
			{
				DisplayName:        &displayName,
				IdentityDescriptor: identityResp.Descriptor,
				IdentityId:         identityResp.Id,
				Role:               &role,
			},
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error",
			fmt.Sprintf("updating feed permission for feed %s / identity %s: %s", feedID, identityDescriptor, err))
		return
	}

	perm, pollErr := r.waitForPermission(ctx, feedID, projectID, *identityResp.Descriptor, role)
	if pollErr != nil {
		resp.Diagnostics.AddError("Sync error",
			fmt.Sprintf("waiting for feed permission update to sync: %s", pollErr))
		return
	}

	// The planned id is the prior state value (UseStateForUnknown); Read has
	// already migrated a legacy random id to the derived one.
	plan.ID = state.ID
	if plan.ID.IsNull() || plan.ID.IsUnknown() {
		plan.ID = types.StringValue(feedPermissionResourceID(projectID, feedID, identityDescriptor))
	}
	plan.IdentityID = types.StringValue(identityResp.Id.String())

	// Keep a known display_name after update: an explicit plan value wins,
	// otherwise the prior state value, otherwise what the service returned.
	if plan.DisplayName.IsUnknown() && !state.DisplayName.IsNull() && !state.DisplayName.IsUnknown() {
		plan.DisplayName = state.DisplayName
	}
	feedPermissionApplyRow(&plan, perm, false)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *feedPermissionFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_permission Delete: provider client not configured")
		return
	}

	var model feedPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feedID := model.FeedID.ValueString()
	identityDescriptor := model.IdentityDescriptor.ValueString()
	projectID := model.ProjectID.ValueString()
	noneRole := feedapi.FeedRoleValues.None

	identityResp, err := r.resolveIdentity(ctx, identityDescriptor)
	if err != nil {
		resp.Diagnostics.AddError("Identity error",
			fmt.Sprintf("resolving identity %s during delete: %s", identityDescriptor, err))
		return
	}

	_, err = r.client.FeedClient.SetFeedPermissions(ctx, feedapi.SetFeedPermissionsArgs{
		FeedId:  &feedID,
		Project: nilIfEmpty(projectID),
		FeedPermission: &[]feedapi.FeedPermission{
			{
				IdentityDescriptor: identityResp.Descriptor,
				Role:               &noneRole,
			},
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Delete error",
			fmt.Sprintf("deleting feed permission for feed %s / identity %s: %s", feedID, identityDescriptor, err))
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *feedPermissionFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import format: "<feedId>/<identityDescriptor>" or "<projectId>/<feedId>/<identityDescriptor>"
	parts := splitImportID(req.ID, 3)
	model := feedPermissionModel{}

	switch len(parts) {
	case 2:
		model.FeedID = types.StringValue(parts[0])
		model.IdentityDescriptor = types.StringValue(parts[1])
	case 3:
		model.ProjectID = types.StringValue(parts[0])
		model.FeedID = types.StringValue(parts[1])
		model.IdentityDescriptor = types.StringValue(parts[2])
	default:
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Unexpected ID format (%q). Expected: <feedId>/<identityDescriptor> or <projectId>/<feedId>/<identityDescriptor>", req.ID))
		return
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			resp.Diagnostics.AddError("Invalid import ID",
				fmt.Sprintf("Import ID %q has an empty segment. Expected: <feedId>/<identityDescriptor> or <projectId>/<feedId>/<identityDescriptor>", req.ID))
			return
		}
	}
	model.ID = types.StringValue(req.ID)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// resolveIdentity resolves a subject descriptor to a full Identity.
func (r *feedPermissionFrameworkResource) resolveIdentity(ctx context.Context, descriptor string) (*identity.Identity, error) {
	storageKey, err := r.client.GraphClient.GetStorageKey(ctx, graph.GetStorageKeyArgs{
		SubjectDescriptor: &descriptor,
	})
	if err != nil {
		return nil, err
	}

	id, err := r.client.IdentityClient.ReadIdentity(ctx, identity.ReadIdentityArgs{
		IdentityId: converter.String(storageKey.Value.String()),
	})
	if err != nil {
		return nil, err
	}
	return id, nil
}

// findPermission returns the directly set FeedPermission of the given identity
// descriptor, or a 404 WrappedError when there is none.
//
// The listing is filtered server side by IdentityDescriptor. It deliberately
// does not send ExcludeInheritedPermissions: live, that flag does not drop the
// inherited rows, it relabels them as IsInheritedRole=false, which would make
// an inherited role indistinguishable from the one this resource set. Instead
// the rows are matched here: an inherited row, or a row whose role is none
// (what Delete leaves behind), is not a permission this resource owns.
func (r *feedPermissionFrameworkResource) findPermission(ctx context.Context, feedID, projectID, identityDescriptor string) (*feedapi.FeedPermission, error) {
	rows, err := r.identityRows(ctx, feedID, projectID, identityDescriptor)
	if err != nil {
		return nil, err
	}
	for _, perm := range rows {
		if perm.IsInheritedRole != nil && *perm.IsInheritedRole {
			continue
		}
		if perm.Role != nil && *perm.Role == feedapi.FeedRoleValues.None {
			continue
		}
		p := perm
		return &p, nil
	}
	return nil, feedPermissionNotFound(feedID, identityDescriptor)
}

// identityRows lists the permission rows of one identity descriptor, inherited
// ones included. A 404 on the feed is returned as a 404 WrappedError.
func (r *feedPermissionFrameworkResource) identityRows(ctx context.Context, feedID, projectID, identityDescriptor string) ([]feedapi.FeedPermission, error) {
	permissions, err := r.client.FeedClient.GetFeedPermissions(ctx, feedapi.GetFeedPermissionsArgs{
		FeedId:             &feedID,
		Project:            nilIfEmpty(projectID),
		IdentityDescriptor: &identityDescriptor,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, feedPermissionNotFound(feedID, identityDescriptor)
		}
		return nil, err
	}

	var rows []feedapi.FeedPermission
	if permissions != nil {
		for _, perm := range *permissions {
			if perm.IdentityDescriptor != nil && *perm.IdentityDescriptor == identityDescriptor {
				rows = append(rows, perm)
			}
		}
	}
	return rows, nil
}

func feedPermissionNotFound(feedID, identityDescriptor string) error {
	msg := fmt.Sprintf("error reading permission for Feed: %s and Identity: %s", feedID, identityDescriptor)
	return azuredevops.WrappedError{
		StatusCode: converter.Int(http.StatusNotFound),
		Message:    &msg,
	}
}

// waitForPermission polls until the identity's direct permission is visible
// with the wanted role and returns that row. It is bounded, honours ctx and
// reports a clear error on timeout; any error other than "not found yet" is
// returned at once.
func (r *feedPermissionFrameworkResource) waitForPermission(ctx context.Context, feedID, projectID, identityDescriptor string, want feedapi.FeedRole) (*feedapi.FeedPermission, error) {
	interval, timeout := r.pollInterval, r.pollTimeout
	lastSeen := "no permission"
	perm, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("role %q to be set directly on feed %s for identity %s", want, feedID, identityDescriptor),
		Timeout:   retry.Or(timeout, feedPermissionPollTimeout),
		Interval:  interval,
		Retryable: utils.ResponseWasNotFound,
	}, func(context.Context) (*feedapi.FeedPermission, bool, error) {
		perm, err := r.findPermission(ctx, feedID, projectID, identityDescriptor)
		if err != nil {
			return nil, false, err
		}
		if perm.Role != nil && *perm.Role == want {
			return perm, true, nil
		}
		lastSeen = "a permission without a role"
		if perm.Role != nil {
			lastSeen = "role " + string(*perm.Role)
		}
		return perm, false, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			if rows, rowsErr := r.identityRows(ctx, feedID, projectID, identityDescriptor); rowsErr == nil {
				lastSeen = feedPermissionDescribeRows(rows)
			}
			return fmt.Sprintf("timed out after %s waiting for role %q to be set directly on feed %s for identity %s (service shows: %s)",
				t.Timeout, want, feedID, identityDescriptor, lastSeen)
		})
	}
	return perm, nil
}

// feedPermissionDescribeRows summarises an identity's rows for an error message.
func feedPermissionDescribeRows(rows []feedapi.FeedPermission) string {
	if len(rows) == 0 {
		return "no permission"
	}
	parts := make([]string, 0, len(rows))
	for _, row := range rows {
		role, kind := "no role", "direct"
		if row.Role != nil {
			role = string(*row.Role)
		}
		if row.IsInheritedRole != nil && *row.IsInheritedRole {
			kind = "inherited"
		}
		parts = append(parts, kind+" "+role)
	}
	return strings.Join(parts, ", ")
}

// feedPermissionResourceID is the resource ID, identical to the import ID so
// that it is derivable from the configuration.
func feedPermissionResourceID(projectID, feedID, identityDescriptor string) string {
	if projectID == "" {
		return feedID + "/" + identityDescriptor
	}
	return projectID + "/" + feedID + "/" + identityDescriptor
}

// feedPermissionApplyRow copies what the service returned for the row into the
// model. display_name: after a write (serviceWins false) an explicit configured
// value is kept; on a read (serviceWins true) the service's value wins so
// drift shows. Either way it is always known: "" when neither side has one.
func feedPermissionApplyRow(model *feedPermissionModel, perm *feedapi.FeedPermission, serviceWins bool) {
	switch {
	case perm.DisplayName != nil && (serviceWins || model.DisplayName.IsNull() || model.DisplayName.IsUnknown()):
		model.DisplayName = types.StringValue(*perm.DisplayName)
	case model.DisplayName.IsNull() || model.DisplayName.IsUnknown():
		model.DisplayName = types.StringValue("")
	}
	model.IsInheritedRole = types.BoolValue(perm.IsInheritedRole != nil && *perm.IsInheritedRole)
}

// splitImportID splits s by '/' into at most maxParts parts.
func splitImportID(s string, maxParts int) []string {
	var parts []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '/' && len(parts) < maxParts-1 {
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

// feedPermissionPollTimeout bounds the wait for a permission written through SetFeedPermissions
// to become visible: the service is eventually consistent.
const feedPermissionPollTimeout = 2 * time.Minute
