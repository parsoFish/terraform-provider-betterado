package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackagestate"
)

// Ensure interface compliance at compile time.
var (
	_ resource.Resource                = &feedPackageVersionListingResource{}
	_ resource.ResourceWithImportState = &feedPackageVersionListingResource{}
	_ resource.ResourceWithConfigure   = &feedPackageVersionListingResource{}
)

// feedPackageVersionListingResource is the terraform-plugin-framework
// implementation of betterado_feed_package_version_listing: whether one
// published NuGet package version is listed.
type feedPackageVersionListingResource struct {
	client *client.AggregatedClient
}

// NewFeedPackageVersionListingResource returns a new framework resource for
// betterado_feed_package_version_listing.
func NewFeedPackageVersionListingResource() resource.Resource {
	return &feedPackageVersionListingResource{}
}

type feedPackageVersionListingModel struct {
	ID             types.String `tfsdk:"id"`
	FeedID         types.String `tfsdk:"feed_id"`
	ProjectID      types.String `tfsdk:"project_id"`
	PackageName    types.String `tfsdk:"package_name"`
	PackageVersion types.String `tfsdk:"package_version"`
	Listed         types.Bool   `tfsdk:"listed"`
}

func (m feedPackageVersionListingModel) ref() feedpackagestate.VersionRef {
	return feedpackagestate.VersionRef{
		Project:     m.ProjectID.ValueString(),
		FeedID:      m.FeedID.ValueString(),
		PackageName: m.PackageName.ValueString(),
		Version:     m.PackageVersion.ValueString(),
	}
}

func (r *feedPackageVersionListingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package_version_listing"
}

func (r *feedPackageVersionListingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages whether one published NuGet package version in an Azure DevOps Artifacts feed is listed. " +
			"The package version must already exist in the feed: it is pushed by `nuget push`, not by Terraform. " +
			"A package version is listed when it is published; unlisted (delisted) versions stay installable by exact version " +
			"but are hidden from search and from version-range resolution. Changing `listed` updates the version in place, " +
			"and destroying the resource lists the version again, the state every new version starts in.",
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
				Description:   "The NuGet package id as the feed reports it.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"package_version": schema.StringAttribute{
				Required:      true,
				Description:   "The version of the package.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"listed": schema.BoolAttribute{
				Required:    true,
				Description: "Whether the package version is listed (`true`) or unlisted (`false`).",
			},
		},
	}
}

func (r *feedPackageVersionListingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *feedPackageVersionListingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model feedPackageVersionListingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.apply(ctx, &resp.Diagnostics, "Create", model.ref(), model.Listed.ValueBool()) {
		return
	}
	model.ID = types.StringValue(feedPackageVersionRefID(model.ref()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *feedPackageVersionListingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model feedPackageVersionListingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.apply(ctx, &resp.Diagnostics, "Update", model.ref(), model.Listed.ValueBool()) {
		return
	}
	model.ID = types.StringValue(feedPackageVersionRefID(model.ref()))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// apply writes the flag and waits until the service reads it back.
func (r *feedPackageVersionListingResource) apply(ctx context.Context, diags *diag.Diagnostics, op string, ref feedpackagestate.VersionRef, listed bool) bool {
	if r.client == nil || r.client.FeedPackageStateClient == nil {
		diags.AddError("Client not configured", "betterado_feed_package_version_listing "+op+": provider client not configured")
		return false
	}
	if err := r.client.FeedPackageStateClient.SetNuGetListed(ctx, ref, listed); err != nil {
		if utils.ResponseWasNotFound(err) {
			diags.AddError("Package version not found", fmt.Sprintf(
				"NuGet package %s version %s does not exist in feed %s: push it with `nuget push` first (%s)",
				ref.PackageName, ref.Version, ref.FeedID, err,
			))
			return false
		}
		diags.AddError(op+" error", fmt.Sprintf("setting the listing of NuGet package %s version %s: %s", ref.PackageName, ref.Version, err))
		return false
	}
	// The write is acknowledged before a read reflects it: wait for the flag.
	what := fmt.Sprintf("NuGet package %s version %s to report listed=%t", ref.PackageName, ref.Version, listed)
	err := feedPackageStatePoll(ctx, what, func() (bool, error) {
		got, getErr := r.client.FeedPackageStateClient.GetNuGetListed(ctx, ref)
		if getErr != nil {
			return false, getErr
		}
		return feedPackageListedValue(got) == listed, nil
	})
	if err != nil {
		diags.AddError(op+" error", err.Error())
		return false
	}
	return true
}

// feedPackageListedValue reads the listed flag; the service leaves it out for a
// version that was never unlisted, and such a version is listed.
func feedPackageListedValue(listed *bool) bool {
	return listed == nil || *listed
}

func (r *feedPackageVersionListingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil || r.client.FeedPackageStateClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_version_listing Read: provider client not configured")
		return
	}
	var model feedPackageVersionListingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref := model.ref()
	listed, err := r.client.FeedPackageStateClient.GetNuGetListed(ctx, ref)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading NuGet package %s version %s: %s", ref.PackageName, ref.Version, err))
		return
	}
	model.Listed = types.BoolValue(feedPackageListedValue(listed))
	model.ID = types.StringValue(feedPackageVersionRefID(ref))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *feedPackageVersionListingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil || r.client.FeedPackageStateClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_version_listing Delete: provider client not configured")
		return
	}
	var model feedPackageVersionListingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref := model.ref()
	// Destroying the resource gives the version back its default: listed.
	if err := r.client.FeedPackageStateClient.SetNuGetListed(ctx, ref, true); err != nil {
		if utils.ResponseWasNotFound(err) {
			return // the version or its feed is already gone
		}
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("listing NuGet package %s version %s again: %s", ref.PackageName, ref.Version, err))
	}
}

func (r *feedPackageVersionListingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ref, err := feedPackageVersionRefParse(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	model := feedPackageVersionListingModel{
		ID:             types.StringValue(feedPackageVersionRefID(ref)),
		FeedID:         types.StringValue(ref.FeedID),
		ProjectID:      types.StringNull(),
		PackageName:    types.StringValue(ref.PackageName),
		PackageVersion: types.StringValue(ref.Version),
		Listed:         types.BoolNull(),
	}
	if ref.Project != "" {
		model.ProjectID = types.StringValue(ref.Project)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
