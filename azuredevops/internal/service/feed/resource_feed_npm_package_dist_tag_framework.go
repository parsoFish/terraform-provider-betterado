package feed

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/feedpackages"
)

var (
	_ resource.Resource                = &feedNpmPackageDistTagResource{}
	_ resource.ResourceWithImportState = &feedNpmPackageDistTagResource{}
)

const (
	// feedNpmDistTagSettleTimeout and feedNpmDistTagSettleInterval bound how long
	// a write waits for the registry to report the tag it just set or removed.
	feedNpmDistTagSettleTimeout  = 60 * time.Second
	feedNpmDistTagSettleInterval = 2 * time.Second
)

// feedNpmDistTagPattern is what an npm dist-tag may be: no whitespace and no
// path separator (the tag is a URL path segment).
var feedNpmDistTagPattern = regexp.MustCompile(`^[^\s/]+$`)

// feedNpmPackageDistTagResource is betterado_feed_npm_package_dist_tag: a named
// pointer ("latest", "beta", ...) from a tag to a published version of an npm
// package in a feed.
type feedNpmPackageDistTagResource struct {
	client         *client.AggregatedClient
	settleTimeout  time.Duration
	settleInterval time.Duration
}

// NewFeedNpmPackageDistTagResource returns the framework resource for
// betterado_feed_npm_package_dist_tag.
func NewFeedNpmPackageDistTagResource() resource.Resource {
	return &feedNpmPackageDistTagResource{
		settleTimeout:  feedNpmDistTagSettleTimeout,
		settleInterval: feedNpmDistTagSettleInterval,
	}
}

type feedNpmPackageDistTagModel struct {
	ID          types.String `tfsdk:"id"`
	FeedID      types.String `tfsdk:"feed_id"`
	ProjectID   types.String `tfsdk:"project_id"`
	PackageName types.String `tfsdk:"package_name"`
	Tag         types.String `tfsdk:"tag"`
	Version     types.String `tfsdk:"version"`
}

func (r *feedNpmPackageDistTagResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_npm_package_dist_tag"
}

func (r *feedNpmPackageDistTagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one dist-tag of an npm package in an Azure DevOps Artifacts feed: a named pointer (for example `beta`) to a published version of the package. The package version must already exist in the feed; this resource does not publish packages.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "[project_id/]feed_id/tag/package_name.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"feed_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the feed that holds the package.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Optional:      true,
				Description:   "The ID of the project the feed belongs to. Omit for an organisation-scoped feed.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"package_name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the npm package, with its scope for a scoped package (\"@scope/name\").",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"tag": schema.StringAttribute{
				Required:      true,
				Description:   "The dist-tag, for example `beta` or `next`. It must not contain whitespace or a slash.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(feedNpmDistTagPattern, "the tag must not be empty or contain whitespace or a slash"),
				},
			},
			"version": schema.StringAttribute{
				Required:    true,
				Description: "The published version of the package the tag points at. Changing it moves the tag.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
		},
	}
}

func (r *feedNpmPackageDistTagResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = feedPackageClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func feedNpmDistTagArgs(m feedNpmPackageDistTagModel) feedpackages.DistTagArgs {
	return feedpackages.DistTagArgs{
		Project:     m.ProjectID.ValueString(),
		FeedID:      m.FeedID.ValueString(),
		PackageName: m.PackageName.ValueString(),
		Tag:         m.Tag.ValueString(),
	}
}

// feedNpmDistTagID is the resource id; the package name is last because a
// scoped name contains a slash.
func feedNpmDistTagID(m feedNpmPackageDistTagModel) string {
	return feedPackageJoinID(m.ProjectID.ValueString(), m.FeedID.ValueString(), m.Tag.ValueString(), m.PackageName.ValueString())
}

func (r *feedNpmPackageDistTagResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil || r.client.FeedPackagesClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_npm_package_dist_tag Create: provider client not configured")
		return
	}
	var plan feedNpmPackageDistTagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan = r.apply(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *feedNpmPackageDistTagResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil || r.client.FeedPackagesClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_npm_package_dist_tag Update: provider client not configured")
		return
	}
	var plan feedNpmPackageDistTagModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan = r.apply(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// apply points the tag at the planned version, then polls the registry until it
// reports the tag at that version: the write's reply carries no object, and a
// read straight after it can still show the old target.
func (r *feedNpmPackageDistTagResource) apply(ctx context.Context, plan feedNpmPackageDistTagModel, diags *diag.Diagnostics) feedNpmPackageDistTagModel {
	args := feedNpmDistTagArgs(plan)
	want := plan.Version.ValueString()
	pc := r.client.FeedPackagesClient

	if err := pc.SetNpmDistTag(r.client.Ctx, args, want); err != nil {
		diags.AddError("Error setting the dist-tag", fmt.Sprintf("setting dist-tag %q of %s to %s: %s", args.Tag, args.PackageName, want, err))
		return plan
	}
	got, err := r.waitForTag(ctx, args, func(tags map[string]string) bool { return tags[args.Tag] == want })
	if err != nil {
		diags.AddError("Error confirming the dist-tag", fmt.Sprintf("dist-tag %q of %s was set to %s but the registry did not report it: %s", args.Tag, args.PackageName, want, err))
		return plan
	}
	plan.Version = types.StringValue(got[args.Tag])
	plan.ID = types.StringValue(feedNpmDistTagID(plan))
	return plan
}

// waitForTag polls the dist-tags of the package until done reports true, the
// context ends or the settle timeout passes.
func (r *feedNpmPackageDistTagResource) waitForTag(ctx context.Context, args feedpackages.DistTagArgs, done func(map[string]string) bool) (map[string]string, error) {
	var last map[string]string
	var lastErr error
	tags, err := retry.UntilValue(ctx, retry.Options{
		What:     "the dist-tags to show the write",
		Timeout:  r.settleTimeout,
		Interval: r.settleInterval,
	}, func(ctx context.Context) (map[string]string, bool, error) {
		tags, err := r.client.FeedPackagesClient.GetNpmDistTags(ctx, args)
		last, lastErr = tags, err
		return tags, err == nil && done(tags), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			if lastErr != nil {
				return fmt.Sprintf("timed out after %s: %v", t.Timeout, lastErr)
			}
			return fmt.Sprintf("timed out after %s; the registry reports %v", t.Timeout, last)
		})
	}
	return tags, nil
}

func (r *feedNpmPackageDistTagResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil || r.client.FeedPackagesClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_npm_package_dist_tag Read: provider client not configured")
		return
	}
	var state feedNpmPackageDistTagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := feedNpmDistTagArgs(state)
	tags, err := r.client.FeedPackagesClient.GetNpmDistTags(r.client.Ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading the dist-tags", fmt.Sprintf("reading the dist-tags of %s in feed %s: %s", args.PackageName, args.FeedID, err))
		return
	}
	version, ok := tags[args.Tag]
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Version = types.StringValue(version)
	state.ID = types.StringValue(feedNpmDistTagID(state))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *feedNpmPackageDistTagResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil || r.client.FeedPackagesClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_npm_package_dist_tag Delete: provider client not configured")
		return
	}
	var state feedNpmPackageDistTagModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := feedNpmDistTagArgs(state)
	if err := r.client.FeedPackagesClient.DeleteNpmDistTag(r.client.Ctx, args); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error removing the dist-tag", fmt.Sprintf("removing dist-tag %q of %s in feed %s: %s", args.Tag, args.PackageName, args.FeedID, err))
	}
}

// ImportState accepts [project_id/]feed_id/tag/package_name. The package name is
// everything after the tag, so a scoped name ("@scope/name") imports as is.
func (r *feedNpmPackageDistTagResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	m, err := feedNpmDistTagParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("feed_id"), m.FeedID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tag"), m.Tag)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("package_name"), m.PackageName)...)
	if m.ProjectID != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), m.ProjectID)...)
	}
}

type feedNpmDistTagImportID struct {
	ProjectID, FeedID, Tag, PackageName string
}

const feedNpmDistTagImportFormat = "[project_id/]feed_id/tag/package_name"

// feedNpmDistTagParseImportID splits an import id. Feed and project ids are
// UUIDs, so two leading UUIDs mean the project form.
func feedNpmDistTagParseImportID(id string) (feedNpmDistTagImportID, error) {
	bad := fmt.Errorf("import id %q must be %s", id, feedNpmDistTagImportFormat)
	parts := strings.Split(id, "/")
	var out feedNpmDistTagImportID
	if len(parts) >= 2 && uuidRegexp.MatchString(parts[0]) && uuidRegexp.MatchString(parts[1]) {
		out.ProjectID, parts = parts[0], parts[1:]
	}
	if len(parts) < 3 {
		return out, bad
	}
	out.FeedID, out.Tag = parts[0], parts[1]
	out.PackageName = strings.Join(parts[2:], "/")
	if !uuidRegexp.MatchString(out.FeedID) || !feedNpmDistTagPattern.MatchString(out.Tag) || strings.TrimSpace(out.PackageName) == "" {
		return feedNpmDistTagImportID{}, bad
	}
	return out, nil
}
