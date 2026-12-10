package feed

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/cargo"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/packageupstreaming"
)

var (
	_ resource.Resource                = &feedPackageUpstreamingBehaviorResource{}
	_ resource.ResourceWithImportState = &feedPackageUpstreamingBehaviorResource{}
)

// feedPackageUpstreamingPollInterval and feedPackageUpstreamingPollTimeout bound
// the wait for the service to serve a behaviour it has just accepted.
var (
	feedPackageUpstreamingPollInterval time.Duration // zero: the retry package's default
	feedPackageUpstreamingPollTimeout  time.Duration // zero: the retry package's default
)

func feedPackageUpstreamingProtocols() []string {
	out := []string{}
	for _, p := range packageupstreaming.Protocols() {
		out = append(out, string(p))
	}
	return out
}

// feedPackageUpstreamingBehaviorResource implements
// betterado_feed_package_upstreaming_behavior.
type feedPackageUpstreamingBehaviorResource struct {
	client *client.AggregatedClient
}

// NewFeedPackageUpstreamingBehaviorResource returns a new framework resource for
// betterado_feed_package_upstreaming_behavior.
func NewFeedPackageUpstreamingBehaviorResource() resource.Resource {
	return &feedPackageUpstreamingBehaviorResource{}
}

type feedPackageUpstreamingBehaviorModel struct {
	ID                            types.String `tfsdk:"id"`
	FeedID                        types.String `tfsdk:"feed_id"`
	ProjectID                     types.String `tfsdk:"project_id"`
	Protocol                      types.String `tfsdk:"protocol"`
	PackageName                   types.String `tfsdk:"package_name"`
	VersionsFromExternalUpstreams types.String `tfsdk:"versions_from_external_upstreams"`
}

func (r *feedPackageUpstreamingBehaviorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package_upstreaming_behavior"
}

func (r *feedPackageUpstreamingBehaviorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Adopts the upstreaming behaviour the package already has when it is created (recording it) and puts the " +
			"recorded behaviour back when it is destroyed; an imported resource has no recorded behaviour, so destroy leaves it as it is. " +
			"Manages whether versions of one package that come from the external upstream sources of a feed " +
			"are offered next to the versions held locally. It is the dependency-confusion control of Azure Artifacts: " +
			"with auto, an externally published version of a package the feed already holds is not offered. " +
			"The service keeps the setting per package, whether or not the package is in the feed yet.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "<projectId>/<feedId>/<protocol>/<packageName>, without the project for an organisation-scoped feed.",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"feed_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID (UUID) of the feed. Changing it recreates the resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Optional:      true,
				Description:   "The ID (UUID) of the project the feed belongs to. Omit for an organisation-scoped feed. Changing it recreates the resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"protocol": schema.StringAttribute{
				Required:      true,
				Description:   "The package protocol: npm, nuget, maven, pypi or cargo. Changing it recreates the resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringOneOf(feedPackageUpstreamingProtocols()...)},
			},
			"package_name": schema.StringAttribute{
				Required: true,
				Description: "The package name: @scope/name for a scoped npm package, groupId:artifactId for Maven, " +
					"the plain name otherwise. Changing it recreates the resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"versions_from_external_upstreams": schema.StringAttribute{
				Required: true,
				Description: "auto (the default) hides external versions of a package that has local versions; " +
					"allowExternalVersions offers the external versions too.",
				Validators: []validator.String{stringOneOf(packageupstreaming.Behaviors()...)},
			},
		},
	}
}

func (r *feedPackageUpstreamingBehaviorResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func feedPackageUpstreamingArgs(m feedPackageUpstreamingBehaviorModel) packageupstreaming.PackageArgs {
	return packageupstreaming.PackageArgs{
		Protocol:    packageupstreaming.Protocol(m.Protocol.ValueString()),
		Project:     m.ProjectID.ValueString(),
		FeedID:      m.FeedID.ValueString(),
		PackageName: m.PackageName.ValueString(),
	}
}

// feedPackageUpstreamingID builds the resource id.
func feedPackageUpstreamingID(a packageupstreaming.PackageArgs) string {
	id := fmt.Sprintf("%s/%s/%s", a.FeedID, a.Protocol, a.PackageName)
	if a.Project != "" {
		id = a.Project + "/" + id
	}
	return id
}

// feedPackageUpstreamingAwait reads the behaviour until it is the wanted one: the
// service acknowledges a write before every replica serves it. On timeout it
// returns an error naming the value it kept seeing.
func feedPackageUpstreamingAwait(ctx context.Context, c packageupstreaming.Client, args packageupstreaming.PackageArgs, want string) error {
	var got string
	err := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("the upstreaming behaviour to be %q", want),
		Timeout:  feedPackageUpstreamingPollTimeout,
		Interval: feedPackageUpstreamingPollInterval,
		// Replicas answer one at a time: a read that shows the write was followed by a stale one
		// (the refresh after the apply planned the old value back), so three in a row must agree.
		Stable: 3,
	}, func(ctx context.Context) (bool, error) {
		var err error
		got, err = c.Get(ctx, args)
		return got == want, err
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("the service still serves %q after %s, want %q", got, t.Timeout, want)
	})
}

// apply writes the behaviour and waits until it is served.
func (r *feedPackageUpstreamingBehaviorResource) apply(ctx context.Context, m feedPackageUpstreamingBehaviorModel, behavior string) error {
	args := feedPackageUpstreamingArgs(m)
	if err := r.client.PackageUpstreamingClient.Set(ctx, args, behavior); err != nil {
		return err
	}
	return feedPackageUpstreamingAwait(ctx, r.client.PackageUpstreamingClient, args, behavior)
}

func (r *feedPackageUpstreamingBehaviorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil || r.client.PackageUpstreamingClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_upstreaming_behavior Create: provider client not configured")
		return
	}
	var plan feedPackageUpstreamingBehaviorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := feedPackageUpstreamingArgs(plan)
	if err := args.Validate(); err != nil {
		resp.Diagnostics.AddError("Invalid package", err.Error())
		return
	}
	// The package has a behaviour before Terraform manages it: record it so that
	// destroying the resource puts it back.
	prior, err := r.client.PackageUpstreamingClient.Get(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("reading the upstreaming behaviour of %s package %s before adopting it: %s", args.Protocol, args.PackageName, err))
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, feedAdoptionPriorKey, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	want := plan.VersionsFromExternalUpstreams.ValueString()
	if err := r.client.PackageUpstreamingClient.Set(ctx, args, want); err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("setting the upstreaming behaviour of %s package %s: %s", args.Protocol, args.PackageName, err))
		return
	}
	// The write is accepted: keep the state (and with it the record) before the
	// wait for the service to serve it, which can still fail.
	plan.ID = types.StringValue(feedPackageUpstreamingID(args))
	resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &plan)...)
	if err := feedPackageUpstreamingAwait(ctx, r.client.PackageUpstreamingClient, args, want); err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("setting the upstreaming behaviour of %s package %s: %s", args.Protocol, args.PackageName, err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *feedPackageUpstreamingBehaviorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil || r.client.PackageUpstreamingClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_upstreaming_behavior Read: provider client not configured")
		return
	}
	var state feedPackageUpstreamingBehaviorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := feedPackageUpstreamingArgs(state)
	got, err := r.client.PackageUpstreamingClient.Get(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) || cargo.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the upstreaming behaviour of %s package %s: %s", args.Protocol, args.PackageName, err))
		return
	}
	state.ID = types.StringValue(feedPackageUpstreamingID(args))
	state.VersionsFromExternalUpstreams = types.StringValue(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *feedPackageUpstreamingBehaviorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil || r.client.PackageUpstreamingClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_upstreaming_behavior Update: provider client not configured")
		return
	}
	var plan, state feedPackageUpstreamingBehaviorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := feedPackageUpstreamingArgs(state)
	if err := r.apply(ctx, state, plan.VersionsFromExternalUpstreams.ValueString()); err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("setting the upstreaming behaviour of %s package %s: %s", args.Protocol, args.PackageName, err))
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete puts back the behaviour the package had when the resource adopted it.
// A resource that was imported has no record and leaves the behaviour as it is.
func (r *feedPackageUpstreamingBehaviorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil || r.client.PackageUpstreamingClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_package_upstreaming_behavior Delete: provider client not configured")
		return
	}
	var state feedPackageUpstreamingBehaviorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	args := feedPackageUpstreamingArgs(state)
	c := r.client.PackageUpstreamingClient
	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, adoption.Plan[string]{
		What:    fmt.Sprintf("upstreaming behaviour of %s package %s", args.Protocol, args.PackageName),
		Key:     feedAdoptionPriorKey,
		Put:     func(ctx context.Context, want string) error { return c.Set(ctx, args, want) },
		Get:     func(ctx context.Context) (string, error) { return c.Get(ctx, args) },
		Matches: func(want, got string) bool { return want == got },
		Gone:    func(err error) bool { return utils.ResponseWasNotFound(err) || cargo.IsNotFound(err) },
		Timeout: feedPackageUpstreamingPollTimeout, Interval: feedPackageUpstreamingPollInterval,
	})...)
}

// ImportState takes "[<projectId>/]<feedId>/<protocol>/<packageName>". The
// package name keeps any "/" it has (a scoped npm package).
func (r *feedPackageUpstreamingBehaviorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	model, err := feedPackageUpstreamingParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func feedPackageUpstreamingParseID(id string) (feedPackageUpstreamingBehaviorModel, error) {
	usage := fmt.Errorf("unexpected ID %q: expected [<projectId>/]<feedId>/<protocol>/<packageName>", id)
	parts := strings.Split(id, "/")
	model := feedPackageUpstreamingBehaviorModel{
		ID:                            types.StringValue(id),
		ProjectID:                     types.StringNull(),
		VersionsFromExternalUpstreams: types.StringNull(),
	}
	rest := parts
	if len(parts) >= 4 && uuidRegexp.MatchString(parts[0]) && uuidRegexp.MatchString(parts[1]) {
		model.ProjectID = types.StringValue(parts[0])
		rest = parts[1:]
	}
	if len(rest) < 3 {
		return model, usage
	}
	model.FeedID = types.StringValue(rest[0])
	model.Protocol = types.StringValue(rest[1])
	model.PackageName = types.StringValue(strings.Join(rest[2:], "/"))
	if !uuidRegexp.MatchString(rest[0]) {
		return model, fmt.Errorf("the feed id %q in %q is not a UUID", rest[0], id)
	}
	if !containsFeedString(feedPackageUpstreamingProtocols(), rest[1]) {
		return model, fmt.Errorf("the protocol %q in %q must be one of %s", rest[1], id, strings.Join(feedPackageUpstreamingProtocols(), ", "))
	}
	if strings.TrimSpace(model.PackageName.ValueString()) == "" {
		return model, usage
	}
	return model, nil
}

func containsFeedString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
