package feed

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource                     = &feedPackageDataSource{}
	_ datasource.DataSourceWithConfigValidators = &feedPackageDataSource{}
)

// feedPackageDataSource is data.betterado_feed_package: one package of a feed,
// found by its id or by its name and protocol.
type feedPackageDataSource struct {
	client *client.AggregatedClient
}

// NewFeedPackageDataSource returns the framework data source for
// data.betterado_feed_package.
func NewFeedPackageDataSource() datasource.DataSource { return &feedPackageDataSource{} }

type feedPackageModel struct {
	ID                 types.String `tfsdk:"id"`
	FeedID             types.String `tfsdk:"feed_id"`
	ProjectID          types.String `tfsdk:"project_id"`
	PackageID          types.String `tfsdk:"package_id"`
	PackageName        types.String `tfsdk:"package_name"`
	ProtocolType       types.String `tfsdk:"protocol_type"`
	IncludeAllVersions types.Bool   `tfsdk:"include_all_versions"`
	IncludeDeleted     types.Bool   `tfsdk:"include_deleted"`
	IncludeDescription types.Bool   `tfsdk:"include_description"`
	IsListed           types.Bool   `tfsdk:"is_listed"`
	IsRelease          types.Bool   `tfsdk:"is_release"`
	Name               types.String `tfsdk:"name"`
	NormalizedName     types.String `tfsdk:"normalized_name"`
	IsCached           types.Bool   `tfsdk:"is_cached"`
	URL                types.String `tfsdk:"url"`
	Versions           types.List   `tfsdk:"versions"`
}

type feedPackageVersionEntryModel struct {
	ID                     types.String `tfsdk:"id"`
	Version                types.String `tfsdk:"version"`
	NormalizedVersion      types.String `tfsdk:"normalized_version"`
	IsLatest               types.Bool   `tfsdk:"is_latest"`
	IsListed               types.Bool   `tfsdk:"is_listed"`
	IsDeleted              types.Bool   `tfsdk:"is_deleted"`
	IsCachedVersion        types.Bool   `tfsdk:"is_cached_version"`
	PackageDescription     types.String `tfsdk:"package_description"`
	PublishDate            types.String `tfsdk:"publish_date"`
	DirectUpstreamSourceID types.String `tfsdk:"direct_upstream_source_id"`
	Views                  types.List   `tfsdk:"views"`
}

type feedPackageViewEntryModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Type       types.String `tfsdk:"type"`
	Visibility types.String `tfsdk:"visibility"`
}

func feedPackageViewObjectType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":         types.StringType,
		"name":       types.StringType,
		"type":       types.StringType,
		"visibility": types.StringType,
	}}
}

func feedPackageVersionObjectType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":                        types.StringType,
		"version":                   types.StringType,
		"normalized_version":        types.StringType,
		"is_latest":                 types.BoolType,
		"is_listed":                 types.BoolType,
		"is_deleted":                types.BoolType,
		"is_cached_version":         types.BoolType,
		"package_description":       types.StringType,
		"publish_date":              types.StringType,
		"direct_upstream_source_id": types.StringType,
		"views":                     types.ListType{ElemType: feedPackageViewObjectType()},
	}}
}

func (d *feedPackageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package"
}

func (d *feedPackageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one package of an Azure DevOps Artifacts feed, found either by its package id or by its name and protocol, with its versions.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The id of the package."},
			"feed_id": schema.StringAttribute{
				Required: true, Description: "The name or ID of the feed.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional: true, Description: "The ID of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators: []validator.String{validate.UUIDStringCanonical()},
			},
			"package_id": schema.StringAttribute{
				Optional: true, Computed: true,
				Description: "The package id (a GUID, not the package name). Exactly one of package_id or package_name must be set.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"package_name": schema.StringAttribute{
				Optional:    true,
				Description: "The package name, matched without regard to case against the display and normalised names. Requires protocol_type. Exactly one of package_id or package_name must be set.",
				Validators: []validator.String{
					stringNotWhiteSpace(),
					stringvalidator.AlsoRequires(path.MatchRoot("protocol_type")),
				},
			},
			"protocol_type": schema.StringAttribute{
				Optional: true, Computed: true,
				Description: "The package protocol: Npm, NuGet, Maven, PyPI, UPack or Cargo (case-insensitive). Required with package_name, which is looked up within that protocol; otherwise reported from the package.",
				Validators: []validator.String{
					stringvalidator.ConflictsWith(path.MatchRoot("package_id")),
					stringNotWhiteSpace(),
				},
			},
			"include_all_versions": schema.BoolAttribute{Optional: true, Description: "Return every version of the package. Default: only the latest version."},
			"include_deleted":      schema.BoolAttribute{Optional: true, Description: "Also return deleted or unpublished versions."},
			"include_description":  schema.BoolAttribute{Optional: true, Description: "Return the description of every version."},
			"is_listed":            schema.BoolAttribute{Optional: true, Description: "NuGet only: false also returns delisted versions. Only meaningful with include_all_versions."},
			"is_release":           schema.BoolAttribute{Optional: true, Description: "NuGet only: whether to return only release (not prerelease) versions. Only meaningful with include_all_versions."},
			"name":                 schema.StringAttribute{Computed: true, Description: "The display name of the package."},
			"normalized_name":      schema.StringAttribute{Computed: true, Description: "The normalised name that identifies the package within its protocol."},
			"is_cached":            schema.BoolAttribute{Computed: true, Description: "Legacy: whether the package was cached from an upstream."},
			"url":                  schema.StringAttribute{Computed: true, Description: "The URL of the package."},
			"versions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The versions of the package the service returned.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                        schema.StringAttribute{Computed: true, Description: "The id of the package version."},
						"version":                   schema.StringAttribute{Computed: true, Description: "The display version."},
						"normalized_version":        schema.StringAttribute{Computed: true, Description: "The version normalised by the rules of the protocol."},
						"is_latest":                 schema.BoolAttribute{Computed: true, Description: "Whether this is the latest version by the protocol's sort order."},
						"is_listed":                 schema.BoolAttribute{Computed: true, Description: "NuGet and Cargo only: whether the version is listed."},
						"is_deleted":                schema.BoolAttribute{Computed: true, Description: "Whether the version has been deleted."},
						"is_cached_version":         schema.BoolAttribute{Computed: true, Description: "Legacy: whether the version was cached from an upstream."},
						"package_description":       schema.StringAttribute{Computed: true, Description: "The description of the version (needs include_description)."},
						"publish_date":              schema.StringAttribute{Computed: true, Description: "When the version was published to the service (RFC 3339)."},
						"direct_upstream_source_id": schema.StringAttribute{Computed: true, Description: "The id of the upstream source the version was ingested from."},
						"views": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The views that contain the version.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":         schema.StringAttribute{Computed: true, Description: "The id of the view."},
									"name":       schema.StringAttribute{Computed: true, Description: "The name of the view."},
									"type":       schema.StringAttribute{Computed: true, Description: "The type of the view."},
									"visibility": schema.StringAttribute{Computed: true, Description: "The visibility of the view."},
								},
							},
						},
					},
				},
			},
		},
	}
}

// ConfigValidators requires exactly one of package_id and package_name.
func (d *feedPackageDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("package_id"), path.MatchRoot("package_name")),
	}
}

func (d *feedPackageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedPackageClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *feedPackageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedPackageModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_package.")
		return
	}

	feedID := state.FeedID.ValueString()
	project := nilIfEmpty(state.ProjectID.ValueString())

	packageID := state.PackageID.ValueString()
	if packageID == "" {
		found, err := d.findPackageIDByName(ctx, feedID, project, state.PackageName.ValueString(), state.ProtocolType.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error finding the package", err.Error())
			return
		}
		packageID = found
	}

	pkg, err := d.client.FeedClient.GetPackage(ctx, feedapi.GetPackageArgs{
		FeedId:             &feedID,
		PackageId:          &packageID,
		Project:            project,
		IncludeAllVersions: feedPackageBoolPtr(state.IncludeAllVersions),
		IncludeDeleted:     feedPackageBoolPtr(state.IncludeDeleted),
		IncludeDescription: feedPackageBoolPtr(state.IncludeDescription),
		IsListed:           feedPackageBoolPtr(state.IsListed),
		IsRelease:          feedPackageBoolPtr(state.IsRelease),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading the package", fmt.Sprintf("reading package %s in feed %s: %s", packageID, feedID, err))
		return
	}
	if pkg == nil || pkg.Id == nil {
		resp.Diagnostics.AddError("Error reading the package", fmt.Sprintf("the service returned no package %s in feed %s", packageID, feedID))
		return
	}

	versions, diags := feedPackageVersionsList(ctx, pkg.Versions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(pkg.Id.String())
	if state.PackageID.IsNull() || state.PackageID.IsUnknown() {
		state.PackageID = types.StringValue(pkg.Id.String())
	}
	if state.ProtocolType.IsNull() || state.ProtocolType.IsUnknown() {
		state.ProtocolType = feedPackageStringOrNull(pkg.ProtocolType)
	}
	state.Name = feedPackageStringOrNull(pkg.Name)
	state.NormalizedName = feedPackageStringOrNull(pkg.NormalizedName)
	state.IsCached = feedPackageBoolOrNull(pkg.IsCached)
	state.URL = feedPackageStringOrNull(pkg.Url)
	state.Versions = versions
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// findPackageIDByName lists the feed's packages of one protocol and returns the
// id of the one whose display or normalised name equals name.
func (d *feedPackageDataSource) findPackageIDByName(ctx context.Context, feedID string, project *string, name, protocol string) (string, error) {
	query := name
	listed, err := d.client.FeedClient.GetPackages(ctx, feedapi.GetPackagesArgs{
		FeedId:           &feedID,
		Project:          project,
		ProtocolType:     &protocol,
		PackageNameQuery: &query,
	})
	if err != nil {
		return "", fmt.Errorf("listing the %s packages named like %q in feed %s: %w", protocol, name, feedID, err)
	}
	var matches []string
	if listed != nil {
		for _, p := range *listed {
			if p.Id == nil {
				continue
			}
			if feedPackageNameMatches(p, name) {
				matches = append(matches, p.Id.String())
			}
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("feed %s has no %s package named %q", feedID, protocol, name)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("feed %s has %d %s packages named %q (%s); set package_id", feedID, len(matches), protocol, name, strings.Join(matches, ", "))
	}
}

func feedPackageNameMatches(p feedapi.Package, name string) bool {
	return (p.Name != nil && strings.EqualFold(*p.Name, name)) ||
		(p.NormalizedName != nil && strings.EqualFold(*p.NormalizedName, name))
}

func feedPackageVersionsList(ctx context.Context, versions *[]feedapi.MinimalPackageVersion) (types.List, diag.Diagnostics) {
	entries := []feedPackageVersionEntryModel{}
	var diags diag.Diagnostics
	if versions != nil {
		for _, v := range *versions {
			views, d := feedPackageViewsList(ctx, v.Views)
			diags.Append(d...)
			e := feedPackageVersionEntryModel{
				ID:                     types.StringNull(),
				Version:                feedPackageStringOrNull(v.Version),
				NormalizedVersion:      feedPackageStringOrNull(v.NormalizedVersion),
				IsLatest:               feedPackageBoolOrNull(v.IsLatest),
				IsListed:               feedPackageBoolOrNull(v.IsListed),
				IsDeleted:              feedPackageBoolOrNull(v.IsDeleted),
				IsCachedVersion:        feedPackageBoolOrNull(v.IsCachedVersion),
				PackageDescription:     feedPackageStringOrNull(v.PackageDescription),
				PublishDate:            feedPackageTimeOrNull(v.PublishDate),
				DirectUpstreamSourceID: types.StringNull(),
				Views:                  views,
			}
			if v.Id != nil {
				e.ID = types.StringValue(v.Id.String())
			}
			if v.DirectUpstreamSourceId != nil {
				e.DirectUpstreamSourceID = types.StringValue(v.DirectUpstreamSourceId.String())
			}
			entries = append(entries, e)
		}
	}
	list, d := types.ListValueFrom(ctx, feedPackageVersionObjectType(), entries)
	diags.Append(d...)
	return list, diags
}

func feedPackageViewsList(ctx context.Context, views *[]feedapi.FeedView) (types.List, diag.Diagnostics) {
	entries := []feedPackageViewEntryModel{}
	if views != nil {
		for _, v := range *views {
			e := feedPackageViewEntryModel{
				ID:         types.StringNull(),
				Name:       feedPackageStringOrNull(v.Name),
				Type:       types.StringNull(),
				Visibility: types.StringNull(),
			}
			if v.Id != nil {
				e.ID = types.StringValue(v.Id.String())
			}
			if v.Type != nil {
				e.Type = types.StringValue(string(*v.Type))
			}
			if v.Visibility != nil {
				e.Visibility = types.StringValue(string(*v.Visibility))
			}
			entries = append(entries, e)
		}
	}
	return types.ListValueFrom(ctx, feedPackageViewObjectType(), entries)
}
