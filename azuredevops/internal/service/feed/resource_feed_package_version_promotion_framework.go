package feed

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/packagepromotion"
)

// Ensure interface compliance at compile time.
var (
	_ resource.Resource                   = &feedPackageVersionPromotionResource{}
	_ resource.ResourceWithImportState    = &feedPackageVersionPromotionResource{}
	_ resource.ResourceWithConfigure      = &feedPackageVersionPromotionResource{}
	_ resource.ResourceWithValidateConfig = &feedPackageVersionPromotionResource{}
)

// feedPackageVersionPromotionResource is the terraform-plugin-framework
// implementation of betterado_feed_package_version_promotion: the membership of
// one published package version in one feed view.
type feedPackageVersionPromotionResource struct {
	client *client.AggregatedClient
}

// NewFeedPackageVersionPromotionResource returns a new framework resource for
// betterado_feed_package_version_promotion.
func NewFeedPackageVersionPromotionResource() resource.Resource {
	return &feedPackageVersionPromotionResource{}
}

type feedPackageVersionPromotionModel struct {
	ID             types.String `tfsdk:"id"`
	FeedID         types.String `tfsdk:"feed_id"`
	ProjectID      types.String `tfsdk:"project_id"`
	Protocol       types.String `tfsdk:"protocol"`
	PackageName    types.String `tfsdk:"package_name"`
	PackageVersion types.String `tfsdk:"package_version"`
	View           types.String `tfsdk:"view"`
	ViewID         types.String `tfsdk:"view_id"`
}

func (r *feedPackageVersionPromotionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package_version_promotion"
}

func (r *feedPackageVersionPromotionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	protocols := make([]string, 0, len(packagepromotion.Protocols()))
	for _, p := range packagepromotion.Protocols() {
		protocols = append(protocols, string(p))
	}
	resp.Schema = schema.Schema{
		Description: "Manages the membership of one published package version in one view of an Azure DevOps Artifacts feed (a promotion). " +
			"The package version must already exist in the feed: it is pushed by the package tool, not by Terraform. " +
			"Creating the resource adds the version to the view, destroying it removes the version from the view; the package itself is never deleted. " +
			"All arguments force a new resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`[<project_id>/]<feed_id>/<protocol>/<package_name>/<package_version>/<view>`.",
			},
			"feed_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID (UUID) of the feed that holds the package.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringIsUUID()},
			},
			"project_id": schema.StringAttribute{
				Optional:      true,
				Description:   "The ID (UUID) of the project for a project-scoped feed. Omit for an organisation-scoped feed.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringIsUUID()},
			},
			"protocol": schema.StringAttribute{
				Required:      true,
				Description:   "The package type: one of " + strings.Join(protocols, ", ") + " (`upack` is Universal Packages).",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringOneOf(protocols...)},
			},
			"package_name": schema.StringAttribute{
				Required: true,
				Description: "The package name as the feed reports it: `@scope/name` for a scoped npm package, " +
					"`groupId:artifactId` for Maven, the plain name for the other types.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"package_version": schema.StringAttribute{
				Required:      true,
				Description:   "The version of the package.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"view": schema.StringAttribute{
				Required:      true,
				Description:   "The name or ID of the feed view to add the package version to, for example `Release`.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"view_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the view the package version is a member of.",
			},
		},
	}
}

func (r *feedPackageVersionPromotionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig checks that package_name has the shape its protocol needs.
func (r *feedPackageVersionPromotionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var protocol, name types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("protocol"), &protocol)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("package_name"), &name)...)
	if resp.Diagnostics.HasError() || protocol.IsNull() || protocol.IsUnknown() || name.IsNull() || name.IsUnknown() {
		return
	}
	switch packagepromotion.Protocol(protocol.ValueString()) {
	case packagepromotion.ProtocolMaven:
		if _, _, ok := packagepromotion.SplitMavenName(name.ValueString()); !ok {
			resp.Diagnostics.AddAttributeError(path.Root("package_name"), "Invalid Maven package name",
				fmt.Sprintf("a Maven package name must be groupId:artifactId, got %q", name.ValueString()))
		}
	case packagepromotion.ProtocolNpm:
		if strings.HasPrefix(name.ValueString(), "@") {
			if _, _, ok := packagepromotion.SplitNpmScope(name.ValueString()); !ok {
				resp.Diagnostics.AddAttributeError(path.Root("package_name"), "Invalid scoped npm package name",
					fmt.Sprintf("a scoped npm package name must be @scope/name, got %q", name.ValueString()))
			}
		}
	}
}

func (m feedPackageVersionPromotionModel) key() feedPromotionKey {
	return feedPromotionKey{
		projectID:   m.ProjectID.ValueString(),
		feedID:      m.FeedID.ValueString(),
		protocol:    m.Protocol.ValueString(),
		packageName: m.PackageName.ValueString(),
		version:     m.PackageVersion.ValueString(),
	}
}

func (m feedPackageVersionPromotionModel) viewArgs(viewID string) packagepromotion.ViewArgs {
	k := m.key()
	return packagepromotion.ViewArgs{
		Protocol:    packagepromotion.Protocol(k.protocol),
		Project:     k.projectID,
		FeedID:      k.feedID,
		PackageName: k.packageName,
		Version:     k.version,
		ViewID:      viewID,
	}
}

func feedPromotionID(m feedPackageVersionPromotionModel) string {
	parts := make([]string, 0, 6)
	if m.ProjectID.ValueString() != "" {
		parts = append(parts, m.ProjectID.ValueString())
	}
	parts = append(parts, m.FeedID.ValueString(), m.Protocol.ValueString(), m.PackageName.ValueString(), m.PackageVersion.ValueString(), m.View.ValueString())
	return strings.Join(parts, "/")
}

func (r *feedPackageVersionPromotionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_version_promotion Create: provider client not configured")
		return
	}
	var model feedPackageVersionPromotionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key := model.key()

	view, err := feedPromotionResolveView(ctx, r.client.FeedClient, key.projectID, key.feedID, model.View.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	if view.Id == nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("view %q of feed %s has no id", model.View.ValueString(), key.feedID))
		return
	}
	viewID := view.Id.String()

	if err := r.client.PackagePromotionClient.AddToView(ctx, model.viewArgs(viewID)); err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Package version not found", fmt.Sprintf(
				"%s package %s version %s does not exist in feed %s: publish it with the package tool first (%s)",
				key.protocol, key.packageName, key.version, key.feedID, err,
			))
			return
		}
		resp.Diagnostics.AddError("Create error", fmt.Sprintf(
			"adding %s package %s version %s to view %s: %s", key.protocol, key.packageName, key.version, model.View.ValueString(), err,
		))
		return
	}

	// The service answers the write before the version lists the view: wait
	// until it does, then record the state from what was written.
	what := fmt.Sprintf("%s package %s version %s to be a member of view %s", key.protocol, key.packageName, key.version, model.View.ValueString())
	err = feedPromotionPoll(ctx, what, func() (bool, error) {
		l, lookupErr := feedPromotionLookupVersion(ctx, r.client.FeedClient, key)
		if lookupErr != nil {
			return false, lookupErr
		}
		return l.found && l.view(viewID, "") != nil, nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}

	model.ViewID = types.StringValue(viewID)
	model.ID = types.StringValue(feedPromotionID(model))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *feedPackageVersionPromotionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_version_promotion Read: provider client not configured")
		return
	}
	var model feedPackageVersionPromotionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lookup, err := feedPromotionLookupVersion(ctx, r.client.FeedClient, model.key())
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	memberViewID := ""
	if lookup.found {
		if v := lookup.view(model.ViewID.ValueString(), model.View.ValueString()); v != nil && v.Id != nil {
			memberViewID = v.Id.String()
		}
	}
	if memberViewID == "" {
		// The version, or its membership of the view, was removed outside Terraform.
		resp.State.RemoveResource(ctx)
		return
	}

	model.ViewID = types.StringValue(memberViewID)
	model.ID = types.StringValue(feedPromotionID(model))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Update is never reached with a change: every argument forces a new resource.
// It records the plan so a provider-side normalisation cannot loop.
func (r *feedPackageVersionPromotionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state feedPackageVersionPromotionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.ViewID = state.ViewID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *feedPackageVersionPromotionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_version_promotion Delete: provider client not configured")
		return
	}
	var model feedPackageVersionPromotionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key := model.key()
	viewID := model.ViewID.ValueString()
	viewName := model.View.ValueString()

	isMember := func() (bool, error) {
		l, err := feedPromotionLookupVersion(ctx, r.client.FeedClient, key)
		if err != nil {
			return false, err
		}
		return l.found && l.view(viewID, viewName) != nil, nil
	}

	member, err := isMember()
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	if !member {
		return
	}
	if viewID == "" {
		resp.Diagnostics.AddError("Delete error", "the stored state has no view_id; refresh the state and try again")
		return
	}

	if err := r.client.PackagePromotionClient.RemoveFromView(ctx, model.viewArgs(viewID)); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf(
			"removing %s package %s version %s from view %s: %s", key.protocol, key.packageName, key.version, viewName, err,
		))
		return
	}

	what := fmt.Sprintf("%s package %s version %s to leave view %s", key.protocol, key.packageName, key.version, viewName)
	err = feedPromotionPoll(ctx, what, func() (bool, error) {
		m, pollErr := isMember()
		return !m, pollErr
	})
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
	}
}

// ImportState reads `[<project_id>/]<feed_id>/<protocol>/<package_name>/<package_version>/<view>`.
// The package name may itself contain a slash (a scoped npm package), so the
// fixed fields are taken from both ends and the rest is the name.
func (r *feedPackageVersionPromotionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	var projectID string
	if len(parts) >= 2 && uuidRegexp.MatchString(parts[0]) && uuidRegexp.MatchString(parts[1]) {
		projectID, parts = parts[0], parts[1:]
	}
	// feed_id, protocol, at least one name part, version, view.
	if len(parts) < 5 || !uuidRegexp.MatchString(parts[0]) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf(
			"Unexpected ID format (%q). Expected: [<project_id>/]<feed_id>/<protocol>/<package_name>/<package_version>/<view>", req.ID,
		))
		return
	}
	protocol := parts[1]
	if err := feedPromotionCheckProtocol(protocol); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	n := len(parts)
	model := feedPackageVersionPromotionModel{
		FeedID:         types.StringValue(parts[0]),
		ProjectID:      types.StringNull(),
		Protocol:       types.StringValue(protocol),
		PackageName:    types.StringValue(strings.Join(parts[2:n-2], "/")),
		PackageVersion: types.StringValue(parts[n-2]),
		View:           types.StringValue(parts[n-1]),
		ViewID:         types.StringNull(),
	}
	if projectID != "" {
		model.ProjectID = types.StringValue(projectID)
	}
	for _, p := range []string{model.PackageName.ValueString(), model.PackageVersion.ValueString(), model.View.ValueString()} {
		if strings.TrimSpace(p) == "" {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Unexpected ID format (%q): a field is empty", req.ID))
			return
		}
	}
	model.ID = types.StringValue(feedPromotionID(model))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func feedPromotionCheckProtocol(protocol string) error {
	for _, p := range packagepromotion.Protocols() {
		if string(p) == protocol {
			return nil
		}
	}
	return fmt.Errorf("unknown protocol %q in import ID", protocol)
}
