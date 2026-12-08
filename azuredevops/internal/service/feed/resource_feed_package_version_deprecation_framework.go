package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackagestate"
)

// Ensure interface compliance at compile time.
var (
	_ resource.Resource                   = &feedPackageVersionDeprecationResource{}
	_ resource.ResourceWithImportState    = &feedPackageVersionDeprecationResource{}
	_ resource.ResourceWithConfigure      = &feedPackageVersionDeprecationResource{}
	_ resource.ResourceWithValidateConfig = &feedPackageVersionDeprecationResource{}
)

// feedPackageVersionDeprecationResource is the terraform-plugin-framework
// implementation of betterado_feed_package_version_deprecation: the deprecation
// message of one published npm package version.
type feedPackageVersionDeprecationResource struct {
	client *client.AggregatedClient
}

// NewFeedPackageVersionDeprecationResource returns a new framework resource for
// betterado_feed_package_version_deprecation.
func NewFeedPackageVersionDeprecationResource() resource.Resource {
	return &feedPackageVersionDeprecationResource{}
}

type feedPackageVersionDeprecationModel struct {
	ID               types.String `tfsdk:"id"`
	FeedID           types.String `tfsdk:"feed_id"`
	ProjectID        types.String `tfsdk:"project_id"`
	PackageName      types.String `tfsdk:"package_name"`
	PackageVersion   types.String `tfsdk:"package_version"`
	DeprecateMessage types.String `tfsdk:"deprecate_message"`
}

func (m feedPackageVersionDeprecationModel) ref() feedpackagestate.VersionRef {
	return feedpackagestate.VersionRef{
		Project:     m.ProjectID.ValueString(),
		FeedID:      m.FeedID.ValueString(),
		PackageName: m.PackageName.ValueString(),
		Version:     m.PackageVersion.ValueString(),
	}
}

func (r *feedPackageVersionDeprecationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package_version_deprecation"
}

func (r *feedPackageVersionDeprecationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Adopts the deprecation message the npm package version already has when it is created (none, for a version that is not deprecated) " +
			"and puts the recorded message back when it is destroyed; an imported resource has no recorded message, so destroy leaves the version as it is. " +
			"Manages the deprecation message of one published npm package version in an Azure DevOps Artifacts feed. " +
			"The package version must already exist in the feed: it is published by `npm publish`, not by Terraform. " +
			"Creating the resource deprecates the version and changing `deprecate_message` updates the message in place; " +
			"the version itself is untouched.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`[<project_id>/]<feed_id>/<package_name>/<package_version>`.",
			},
			"feed_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID (UUID) of the feed that holds the package.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Optional:      true,
				Description:   "The ID (UUID) of the project for a project-scoped feed. Omit for an organisation-scoped feed.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"package_name": schema.StringAttribute{
				Required:      true,
				Description:   "The npm package name as the feed reports it: `@scope/name` for a scoped package, the plain name otherwise.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"package_version": schema.StringAttribute{
				Required:      true,
				Description:   "The version of the package to deprecate.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"deprecate_message": schema.StringAttribute{
				Required:    true,
				Description: "The deprecation message npm shows to consumers of this version.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
		},
	}
}

func (r *feedPackageVersionDeprecationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig checks that a scoped package name is `@scope/name`.
func (r *feedPackageVersionDeprecationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var name types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("package_name"), &name)...)
	if resp.Diagnostics.HasError() || name.IsNull() || name.IsUnknown() {
		return
	}
	if n := name.ValueString(); len(n) > 0 && n[0] == '@' {
		if _, _, ok := feedpackagestate.SplitNpmScope(n); !ok {
			resp.Diagnostics.AddAttributeError(path.Root("package_name"), "Invalid scoped npm package name",
				fmt.Sprintf("a scoped npm package name must be @scope/name, got %q", n))
		}
	}
}

func (r *feedPackageVersionDeprecationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model feedPackageVersionDeprecationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.client == nil || r.client.FeedPackageStateClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_version_deprecation Create: provider client not configured")
		return
	}
	ref := model.ref()

	// The version has a deprecation message (the empty one when it is not
	// deprecated) before Terraform manages it: record it so destroying the
	// resource puts it back.
	current, err := r.client.FeedPackageStateClient.GetNpmDeprecation(ctx, ref)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Package version not found", feedPackageDeprecationNotFound(ref, err))
			return
		}
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("reading the deprecation of npm package %s version %s before adopting it: %s", ref.PackageName, ref.Version, err))
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, feedAdoptionPriorKey, current)...)
	if resp.Diagnostics.HasError() {
		return
	}

	message := model.DeprecateMessage.ValueString()
	if !r.write(ctx, &resp.Diagnostics, "Create", ref, message) {
		return
	}
	// The write is accepted: keep the state (and with it the record) before the
	// wait for the service to show it, which can still fail.
	model.ID = types.StringValue(feedPackageVersionRefID(ref))
	resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &model)...)
	if !r.await(ctx, &resp.Diagnostics, "Create", ref, message) {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *feedPackageVersionDeprecationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model feedPackageVersionDeprecationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.apply(ctx, &resp.Diagnostics, "Update", model.ref(), model.DeprecateMessage.ValueString()) {
		return
	}
	model.ID = types.StringValue(feedPackageVersionRefID(model.ref()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// apply writes the message and waits until the service reads it back.
func (r *feedPackageVersionDeprecationResource) apply(ctx context.Context, diags *diag.Diagnostics, op string, ref feedpackagestate.VersionRef, message string) bool {
	if r.client == nil || r.client.FeedPackageStateClient == nil {
		diags.AddError("Client not configured", "betterado_feed_package_version_deprecation "+op+": provider client not configured")
		return false
	}
	return r.write(ctx, diags, op, ref, message) && r.await(ctx, diags, op, ref, message)
}

func feedPackageDeprecationNotFound(ref feedpackagestate.VersionRef, err error) string {
	return fmt.Sprintf(
		"npm package %s version %s does not exist in feed %s: publish it with `npm publish` first (%s)",
		ref.PackageName, ref.Version, ref.FeedID, err,
	)
}

// write sets the message.
func (r *feedPackageVersionDeprecationResource) write(ctx context.Context, diags *diag.Diagnostics, op string, ref feedpackagestate.VersionRef, message string) bool {
	if err := r.client.FeedPackageStateClient.SetNpmDeprecation(ctx, ref, message); err != nil {
		if utils.ResponseWasNotFound(err) {
			diags.AddError("Package version not found", feedPackageDeprecationNotFound(ref, err))
			return false
		}
		diags.AddError(op+" error", fmt.Sprintf("setting the deprecation of npm package %s version %s: %s", ref.PackageName, ref.Version, err))
		return false
	}
	return true
}

// await waits until the service reads the message back; it acknowledges a write
// before a read reflects it.
func (r *feedPackageVersionDeprecationResource) await(ctx context.Context, diags *diag.Diagnostics, op string, ref feedpackagestate.VersionRef, message string) bool {
	what := fmt.Sprintf("npm package %s version %s to report its deprecation message", ref.PackageName, ref.Version)
	err := feedPackageStatePoll(ctx, what, func() (bool, error) {
		got, getErr := r.client.FeedPackageStateClient.GetNpmDeprecation(ctx, ref)
		if getErr != nil {
			return false, getErr
		}
		return got == message, nil
	})
	if err != nil {
		diags.AddError(op+" error", err.Error())
		return false
	}
	return true
}

func (r *feedPackageVersionDeprecationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil || r.client.FeedPackageStateClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_version_deprecation Read: provider client not configured")
		return
	}
	var model feedPackageVersionDeprecationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref := model.ref()
	message, err := r.client.FeedPackageStateClient.GetNpmDeprecation(ctx, ref)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading npm package %s version %s: %s", ref.PackageName, ref.Version, err))
		return
	}
	if message == "" {
		// The version is no longer deprecated (undone outside Terraform).
		resp.State.RemoveResource(ctx)
		return
	}
	model.DeprecateMessage = types.StringValue(message)
	model.ID = types.StringValue(feedPackageVersionRefID(ref))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete puts back the deprecation message the version had when the resource
// adopted it (none, for a version that was not deprecated). A resource that was
// imported has no record and leaves the version as it is.
func (r *feedPackageVersionDeprecationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil || r.client.FeedPackageStateClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_version_deprecation Delete: provider client not configured")
		return
	}
	var model feedPackageVersionDeprecationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref := model.ref()
	c := r.client.FeedPackageStateClient
	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, adoption.Plan[string]{
		What:    fmt.Sprintf("deprecation of npm package %s version %s", ref.PackageName, ref.Version),
		Key:     feedAdoptionPriorKey,
		Put:     func(ctx context.Context, want string) error { return c.SetNpmDeprecation(ctx, ref, want) },
		Get:     func(ctx context.Context) (string, error) { return c.GetNpmDeprecation(ctx, ref) },
		Matches: func(want, got string) bool { return want == got },
		Gone:    utils.ResponseWasNotFound,
		Timeout: feedPackageStatePollTimeout, Interval: feedPackageStatePollInterval,
	})...)
}

func (r *feedPackageVersionDeprecationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ref, err := feedPackageVersionRefParse(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	model := feedPackageVersionDeprecationModel{
		ID:               types.StringValue(feedPackageVersionRefID(ref)),
		FeedID:           types.StringValue(ref.FeedID),
		ProjectID:        types.StringNull(),
		PackageName:      types.StringValue(ref.PackageName),
		PackageVersion:   types.StringValue(ref.Version),
		DeprecateMessage: types.StringNull(),
	}
	if ref.Project != "" {
		model.ProjectID = types.StringValue(ref.Project)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
