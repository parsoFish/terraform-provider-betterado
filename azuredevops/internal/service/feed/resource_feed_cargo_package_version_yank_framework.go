package feed

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/cargo"
)

var (
	_ resource.Resource                = &feedCargoPackageVersionYankResource{}
	_ resource.ResourceWithImportState = &feedCargoPackageVersionYankResource{}
)

// feedCargoYankPollInterval and feedCargoYankPollTimeout bound the wait for the
// sparse index to serve a yank state the registry has just accepted, and for a
// version that was just published to appear in it.
var (
	feedCargoYankPollInterval time.Duration // zero: the retry package's default
	feedCargoYankPollTimeout  = 90 * time.Second
)

// feedCargoCrateName is what a crate name may look like.
var feedCargoCrateName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// feedCargoPackageVersionYankResource implements betterado_feed_cargo_package_version_yank.
type feedCargoPackageVersionYankResource struct {
	client *client.AggregatedClient
}

// NewFeedCargoPackageVersionYankResource returns a new framework resource for
// betterado_feed_cargo_package_version_yank.
func NewFeedCargoPackageVersionYankResource() resource.Resource {
	return &feedCargoPackageVersionYankResource{}
}

type feedCargoPackageVersionYankModel struct {
	ID             types.String `tfsdk:"id"`
	FeedID         types.String `tfsdk:"feed_id"`
	ProjectID      types.String `tfsdk:"project_id"`
	PackageName    types.String `tfsdk:"package_name"`
	PackageVersion types.String `tfsdk:"package_version"`
	Yanked         types.Bool   `tfsdk:"yanked"`
}

func (r *feedCargoPackageVersionYankResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_cargo_package_version_yank"
}

func (r *feedCargoPackageVersionYankResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Adopts the yank state the Cargo crate version already has when it is created (recording whether it is yanked) " +
			"and puts the recorded state back when it is destroyed; an imported resource has no recorded state, so destroy leaves the version as it is. " +
			"Manages the yank state of one published version of a Cargo crate in an Azure Artifacts feed. " +
			"A yanked version stays downloadable for projects that already depend on it but is not chosen for new ones. " +
			"The version must already be published to the feed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "<projectId>/<feedId>/<packageName>/<packageVersion>, without the project for an organisation-scoped feed.",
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
			"package_name": schema.StringAttribute{
				Required:      true,
				Description:   "The crate name. Changing it recreates the resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(feedCargoCrateName, "a crate name holds only letters, digits, - and _"),
				},
			},
			"package_version": schema.StringAttribute{
				Required:      true,
				Description:   "The version of the crate. Changing it recreates the resource.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
				Validators:    []validator.String{stringNotWhiteSpace()},
			},
			"yanked": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the version is yanked. Defaults to true; set it to false to hold a version un-yanked.",
			},
		},
	}
}

func (r *feedCargoPackageVersionYankResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func feedCargoYankRef(m feedCargoPackageVersionYankModel) cargo.VersionRef {
	return cargo.VersionRef{
		PackageRef: cargo.PackageRef{Project: m.ProjectID.ValueString(), FeedID: m.FeedID.ValueString(), Name: m.PackageName.ValueString()},
		Version:    m.PackageVersion.ValueString(),
	}
}

func feedCargoYankID(v cargo.VersionRef) string {
	id := fmt.Sprintf("%s/%s/%s", v.FeedID, v.Name, v.Version)
	if v.Project != "" {
		id = v.Project + "/" + id
	}
	return id
}

// feedCargoYankAwait reads the index until the version is listed with the wanted
// yank flag. A version that never appears is an error.
func feedCargoYankAwait(ctx context.Context, c cargo.Client, v cargo.VersionRef, want bool) error {
	var yanked, found bool
	err := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("version %s of crate %s to be listed with yanked=%t", v.Version, v.Name, want),
		Timeout:  feedCargoYankPollTimeout,
		Interval: feedCargoYankPollInterval,
	}, func(ctx context.Context) (bool, error) {
		var err error
		yanked, found, err = c.IsYanked(ctx, v)
		return found && yanked == want, err
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		if !found {
			return fmt.Sprintf("version %s of crate %s is not listed in the feed's index: publish it to the feed first", v.Version, v.Name)
		}
		return fmt.Sprintf("the index still serves yanked=%t for version %s of crate %s after %s, want %t", yanked, v.Version, v.Name, t.Timeout, want)
	})
}

// apply sets the yank state and waits until the index serves it.
func (r *feedCargoPackageVersionYankResource) apply(ctx context.Context, v cargo.VersionRef, want bool) error {
	// The version must be listed before it can be yanked; a version published
	// moments ago can take a while to appear.
	if _, err := r.waitListed(ctx, v); err != nil {
		return err
	}
	if err := r.write(ctx, v, want); err != nil {
		return err
	}
	return feedCargoYankAwait(ctx, r.client.CargoClient, v, want)
}

// write yanks or un-yanks the version.
func (r *feedCargoPackageVersionYankResource) write(ctx context.Context, v cargo.VersionRef, yanked bool) error {
	if yanked {
		return r.client.CargoClient.Yank(ctx, v)
	}
	return r.client.CargoClient.Unyank(ctx, v)
}

// waitListed waits until the version is in the index and returns its yank flag.
func (r *feedCargoPackageVersionYankResource) waitListed(ctx context.Context, v cargo.VersionRef) (bool, error) {
	yanked, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("version %s of crate %s to be listed", v.Version, v.Name),
		Timeout:  feedCargoYankPollTimeout,
		Interval: feedCargoYankPollInterval,
	}, func(ctx context.Context) (bool, bool, error) {
		yanked, found, err := r.client.CargoClient.IsYanked(ctx, v)
		return yanked, found, err
	})
	if err != nil {
		return false, retry.Describe(err, func(*retry.TimeoutError) string {
			return fmt.Sprintf("version %s of crate %s is not listed in the feed's index: publish it to the feed first", v.Version, v.Name)
		})
	}
	return yanked, nil
}

func (r *feedCargoPackageVersionYankResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil || r.client.CargoClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_cargo_package_version_yank Create: provider client not configured")
		return
	}
	var plan feedCargoPackageVersionYankModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := feedCargoYankRef(plan)
	want := plan.Yanked.ValueBool()
	// The version has a yank flag before Terraform manages it (the version must
	// be published already): record it so destroying the resource puts it back.
	prior, err := r.waitListed(ctx, v)
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("setting the yank state of crate %s version %s: %s", v.Name, v.Version, err))
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, feedAdoptionPriorKey, prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, v, want); err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("setting the yank state of crate %s version %s: %s", v.Name, v.Version, err))
		return
	}
	// The write is accepted: keep the state (and with it the record) before the
	// wait for the index to serve it, which can still fail.
	plan.ID = types.StringValue(feedCargoYankID(v))
	resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &plan)...)
	if err := feedCargoYankAwait(ctx, r.client.CargoClient, v, want); err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("setting the yank state of crate %s version %s: %s", v.Name, v.Version, err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *feedCargoPackageVersionYankResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil || r.client.CargoClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_cargo_package_version_yank Read: provider client not configured")
		return
	}
	var state feedCargoPackageVersionYankModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := feedCargoYankRef(state)
	yanked, found, err := r.client.CargoClient.IsYanked(ctx, v)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the yank state of crate %s version %s: %s", v.Name, v.Version, err))
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(feedCargoYankID(v))
	state.Yanked = types.BoolValue(yanked)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *feedCargoPackageVersionYankResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil || r.client.CargoClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_cargo_package_version_yank Update: provider client not configured")
		return
	}
	var plan, state feedCargoPackageVersionYankModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := feedCargoYankRef(state)
	if err := r.apply(ctx, v, plan.Yanked.ValueBool()); err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("setting the yank state of crate %s version %s: %s", v.Name, v.Version, err))
		return
	}
	plan.ID = state.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// errFeedCargoYankNotListed means the version is not in the feed's index, so
// there is no yank state to restore.
var errFeedCargoYankNotListed = errors.New("the version is not listed in the feed's index")

// Delete puts back the yank state the version had when the resource adopted it.
// A resource that was imported has no record and leaves the version as it is.
func (r *feedCargoPackageVersionYankResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil || r.client.CargoClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_feed_cargo_package_version_yank Delete: provider client not configured")
		return
	}
	var state feedCargoPackageVersionYankModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v := feedCargoYankRef(state)
	read := func(ctx context.Context) (bool, error) {
		yanked, found, err := r.client.CargoClient.IsYanked(ctx, v)
		if err == nil && !found {
			err = errFeedCargoYankNotListed
		}
		return yanked, err
	}
	resp.Diagnostics.Append(adoption.Restore(ctx, req.Private, adoption.Plan[bool]{
		What: fmt.Sprintf("yank state of crate %s version %s", v.Name, v.Version),
		Key:  feedAdoptionPriorKey,
		Put: func(ctx context.Context, want bool) error {
			if current, err := read(ctx); err != nil || current == want {
				return err // already in the recorded state, or gone
			}
			return r.write(ctx, v, want)
		},
		Get:     read,
		Matches: func(want, got bool) bool { return want == got },
		Gone: func(err error) bool {
			return errors.Is(err, errFeedCargoYankNotListed) || utils.ResponseWasNotFound(err)
		},
		Timeout: feedCargoYankPollTimeout, Interval: feedCargoYankPollInterval,
	})...)
}

// ImportState takes "[<projectId>/]<feedId>/<packageName>/<packageVersion>".
func (r *feedCargoPackageVersionYankResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	model := feedCargoPackageVersionYankModel{ID: types.StringValue(req.ID), ProjectID: types.StringNull(), Yanked: types.BoolNull()}
	switch len(parts) {
	case 3:
		model.FeedID, model.PackageName, model.PackageVersion = types.StringValue(parts[0]), types.StringValue(parts[1]), types.StringValue(parts[2])
	case 4:
		model.ProjectID, model.FeedID = types.StringValue(parts[0]), types.StringValue(parts[1])
		model.PackageName, model.PackageVersion = types.StringValue(parts[2]), types.StringValue(parts[3])
	default:
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Unexpected ID %q. Expected [<projectId>/]<feedId>/<packageName>/<packageVersion>", req.ID))
		return
	}
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Import ID %q has an empty part", req.ID))
			return
		}
	}
	if !uuidRegexp.MatchString(model.FeedID.ValueString()) || (!model.ProjectID.IsNull() && !uuidRegexp.MatchString(model.ProjectID.ValueString())) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("The project and feed in %q must be UUIDs", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
