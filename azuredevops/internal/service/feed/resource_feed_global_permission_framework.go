package feed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

var (
	_ resource.Resource                = &feedGlobalPermissionResource{}
	_ resource.ResourceWithImportState = &feedGlobalPermissionResource{}
)

// The roles the resource manages. The service also knows "none" (no role) and
// "custom" (not assignable), which the resource does not accept.
var feedGlobalPermissionRoles = []string{
	string(feedapi.GlobalRoleValues.FeedCreator),
	string(feedapi.GlobalRoleValues.Administrator),
}

// feedGlobalPermissionPollInterval and feedGlobalPermissionPollTimeout bound the
// wait for the service to serve a role it has just accepted.
var (
	feedGlobalPermissionPollInterval time.Duration // zero: the retry package's default
	feedGlobalPermissionPollTimeout  time.Duration // zero: the retry package's default
)

// feedGlobalPermissionResource implements betterado_feed_global_permission.
type feedGlobalPermissionResource struct {
	client *client.AggregatedClient
}

// NewFeedGlobalPermissionResource returns a new framework resource for
// betterado_feed_global_permission.
func NewFeedGlobalPermissionResource() resource.Resource {
	return &feedGlobalPermissionResource{}
}

type feedGlobalPermissionModel struct {
	ID                 types.String `tfsdk:"id"`
	IdentityDescriptor types.String `tfsdk:"identity_descriptor"`
	IdentityID         types.String `tfsdk:"identity_id"`
	Role               types.String `tfsdk:"role"`
}

func (r *feedGlobalPermissionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_global_permission"
}

func (r *feedGlobalPermissionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one organisation-wide Azure DevOps Artifacts role of a group or user: who may create " +
			"feeds (feedCreator) or administer every feed (administrator). Destroying the resource removes the role " +
			"from that identity and leaves the rest of the organisation's feed roles unchanged.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The identity descriptor, the same value as identity_descriptor.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"identity_descriptor": schema.StringAttribute{
				Required: true,
				Description: "The subject descriptor of the group or user, for example the descriptor attribute of a " +
					"betterado_group. Changing it recreates the resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"identity_id": schema.StringAttribute{
				Computed:      true,
				Description:   "The identity ID (UUID) the descriptor resolves to.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"role": schema.StringAttribute{
				Required:    true,
				Description: "The organisation-wide role: feedCreator or administrator.",
				Validators:  []validator.String{stringOneOf(feedGlobalPermissionRoles...)},
			},
		},
	}
}

func (r *feedGlobalPermissionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// feedGlobalPermissionIdentity resolves a subject descriptor to the identity
// the packaging service stores the role against.
func feedGlobalPermissionIdentity(ctx context.Context, c *client.AggregatedClient, descriptor string) (*identity.Identity, error) {
	key, err := c.GraphClient.GetStorageKey(ctx, graph.GetStorageKeyArgs{SubjectDescriptor: &descriptor})
	if err != nil {
		return nil, fmt.Errorf("resolving descriptor %s: %w", descriptor, err)
	}
	if key == nil || key.Value == nil {
		return nil, fmt.Errorf("the API returned no storage key for descriptor %s", descriptor)
	}
	ident, err := c.IdentityClient.ReadIdentity(ctx, identity.ReadIdentityArgs{
		IdentityId: converter.String(key.Value.String()),
	})
	if err != nil {
		return nil, fmt.Errorf("reading the identity of descriptor %s: %w", descriptor, err)
	}
	if ident == nil || ident.Id == nil || ident.Descriptor == nil {
		return nil, fmt.Errorf("the API returned no identity for descriptor %s", descriptor)
	}
	return ident, nil
}

// feedGlobalPermissionNotFound reports a 404 from the service, also when the
// identity lookup has wrapped it with context.
func feedGlobalPermissionNotFound(err error) bool {
	var value azuredevops.WrappedError
	if errors.As(err, &value) {
		return value.StatusCode != nil && *value.StatusCode == http.StatusNotFound
	}
	var ptr *azuredevops.WrappedError
	if errors.As(err, &ptr) && ptr != nil {
		return ptr.StatusCode != nil && *ptr.StatusCode == http.StatusNotFound
	}
	return false
}

// feedGlobalPermissionFind returns the row of the permission list that belongs
// to the identity, or nil.
func feedGlobalPermissionFind(perms *[]feedapi.GlobalPermission, identityID uuid.UUID) *feedapi.GlobalPermission {
	if perms == nil {
		return nil
	}
	for i := range *perms {
		p := (*perms)[i]
		if p.IdentityId != nil && *p.IdentityId == identityID {
			return &p
		}
	}
	return nil
}

// feedGlobalPermissionRole is the role of the identity, "none" when it has no row.
func feedGlobalPermissionRole(p *feedapi.GlobalPermission) string {
	if p == nil || p.Role == nil {
		return string(feedapi.GlobalRoleValues.None)
	}
	return string(*p.Role)
}

// feedGlobalPermissionRead reads the permission list with identity ids.
func feedGlobalPermissionRead(ctx context.Context, c *client.AggregatedClient) (*[]feedapi.GlobalPermission, error) {
	return c.FeedClient.GetGlobalPermissions(ctx, feedapi.GetGlobalPermissionsArgs{IncludeIds: converter.Bool(true)})
}

// set grants the role to the identity and returns the role
// the service serves for it. The write's response carries the rows it changed;
// when that does not show the role yet, the list is read until it does or the
// timeout passes, which is an error.
func (r *feedGlobalPermissionResource) set(ctx context.Context, ident *identity.Identity, role string) error {
	gr := feedapi.GlobalRole(role)
	changed, err := r.client.FeedClient.SetGlobalPermissions(ctx, feedapi.SetGlobalPermissionsArgs{
		GlobalPermissions: &[]feedapi.GlobalPermission{{
			IdentityDescriptor: ident.Descriptor,
			IdentityId:         ident.Id,
			Role:               &gr,
		}},
	})
	if err != nil {
		return err
	}
	if feedGlobalPermissionRole(feedGlobalPermissionFind(changed, *ident.Id)) == role {
		return nil
	}

	err = retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("the service to serve role %q for identity %s", role, ident.Id),
		Timeout:  feedGlobalPermissionPollTimeout,
		Interval: feedGlobalPermissionPollInterval,
	}, func(ctx context.Context) (bool, error) {
		perms, err := feedGlobalPermissionRead(ctx, r.client)
		if err != nil {
			return false, err
		}
		return feedGlobalPermissionRole(feedGlobalPermissionFind(perms, *ident.Id)) == role, nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("the service did not serve role %q for identity %s within %s", role, ident.Id, t.Timeout)
	})
}

func (r *feedGlobalPermissionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_global_permission Create: provider client not configured")
		return
	}
	var plan feedGlobalPermissionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := plan.IdentityDescriptor.ValueString()
	ident, err := feedGlobalPermissionIdentity(ctx, r.client, descriptor)
	if err != nil {
		resp.Diagnostics.AddError("Identity resolution error", err.Error())
		return
	}

	// A role the identity already holds is adopted silently by a PATCH, which
	// would let Terraform destroy a role it did not grant. Refuse it.
	perms, err := feedGlobalPermissionRead(ctx, r.client)
	if err != nil {
		resp.Diagnostics.AddError("Pre-create check error", fmt.Sprintf("reading the organisation-wide feed roles: %s", err))
		return
	}
	if existing := feedGlobalPermissionRole(feedGlobalPermissionFind(perms, *ident.Id)); existing != string(feedapi.GlobalRoleValues.None) {
		resp.Diagnostics.AddError("Feed role already assigned",
			fmt.Sprintf("identity %s already holds the organisation-wide feed role %q; import it with `terraform import <address> %s` instead", descriptor, existing, descriptor))
		return
	}

	if err := r.set(ctx, ident, plan.Role.ValueString()); err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("granting feed role %q to %s: %s", plan.Role.ValueString(), descriptor, err))
		return
	}

	plan.ID = types.StringValue(descriptor)
	plan.IdentityID = types.StringValue(ident.Id.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *feedGlobalPermissionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_global_permission Read: provider client not configured")
		return
	}
	var state feedGlobalPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.IdentityDescriptor.ValueString()
	ident, err := feedGlobalPermissionIdentity(ctx, r.client, descriptor)
	if err != nil {
		if feedGlobalPermissionNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Identity resolution error", err.Error())
		return
	}

	perms, err := feedGlobalPermissionRead(ctx, r.client)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the organisation-wide feed roles: %s", err))
		return
	}
	role := feedGlobalPermissionRole(feedGlobalPermissionFind(perms, *ident.Id))
	if role == string(feedapi.GlobalRoleValues.None) {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(descriptor)
	state.IdentityID = types.StringValue(ident.Id.String())
	state.Role = types.StringValue(role)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *feedGlobalPermissionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_global_permission Update: provider client not configured")
		return
	}
	var plan, state feedGlobalPermissionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.IdentityDescriptor.ValueString()
	ident, err := feedGlobalPermissionIdentity(ctx, r.client, descriptor)
	if err != nil {
		resp.Diagnostics.AddError("Identity resolution error", err.Error())
		return
	}
	if err := r.set(ctx, ident, plan.Role.ValueString()); err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("changing the feed role of %s to %q: %s", descriptor, plan.Role.ValueString(), err))
		return
	}

	plan.ID = state.ID
	plan.IdentityID = types.StringValue(ident.Id.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete sets the identity's role to none; the service offers no removal.
func (r *feedGlobalPermissionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_global_permission Delete: provider client not configured")
		return
	}
	var state feedGlobalPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.IdentityDescriptor.ValueString()
	ident, err := feedGlobalPermissionIdentity(ctx, r.client, descriptor)
	if err != nil {
		if feedGlobalPermissionNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Identity resolution error", err.Error())
		return
	}
	if err := r.set(ctx, ident, string(feedapi.GlobalRoleValues.None)); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing the feed role of %s: %s", descriptor, err))
	}
}

// ImportState takes the subject descriptor of the identity.
func (r *feedGlobalPermissionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	descriptor := strings.TrimSpace(req.ID)
	if descriptor == "" {
		resp.Diagnostics.AddError("Invalid import ID", "The import ID must be the subject descriptor of the group or user.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &feedGlobalPermissionModel{
		ID:                 types.StringValue(descriptor),
		IdentityDescriptor: types.StringValue(descriptor),
		IdentityID:         types.StringNull(),
		Role:               types.StringNull(),
	})...)
}
