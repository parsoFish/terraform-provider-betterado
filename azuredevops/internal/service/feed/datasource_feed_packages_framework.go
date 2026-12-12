package feed

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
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

// Ensure interface compliance at compile time.
var (
	_ datasource.DataSource              = &feedPackagesDataSource{}
	_ datasource.DataSourceWithConfigure = &feedPackagesDataSource{}
)

// The service returns packages in pages; one page is this many packages, and a
// listing stops after this many pages so a misbehaving service cannot loop it.
const (
	feedPackagesPageSize = 500
	feedPackagesMaxPages = 200
)

// feedPackagesDataSource is the terraform-plugin-framework implementation of
// data.betterado_feed_packages: the packages of one feed.
type feedPackagesDataSource struct {
	client *client.AggregatedClient
}

// NewFeedPackagesDataSource returns a new framework data source for data.betterado_feed_packages.
func NewFeedPackagesDataSource() datasource.DataSource {
	return &feedPackagesDataSource{}
}

type feedPackagesDataSourceModel struct {
	ID                 types.String `tfsdk:"id"`
	FeedID             types.String `tfsdk:"feed_id"`
	ProjectID          types.String `tfsdk:"project_id"`
	ProtocolType       types.String `tfsdk:"protocol_type"`
	PackageNameQuery   types.String `tfsdk:"package_name_query"`
	IncludeAllVersions types.Bool   `tfsdk:"include_all_versions"`
	IncludeDeleted     types.Bool   `tfsdk:"include_deleted"`
	IncludeDescription types.Bool   `tfsdk:"include_description"`
	IsListed           types.Bool   `tfsdk:"is_listed"`
	IsRelease          types.Bool   `tfsdk:"is_release"`
	DirectUpstreamID   types.String `tfsdk:"direct_upstream_id"`
	Packages           types.List   `tfsdk:"packages"`
}

func feedPackagesObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":              types.StringType,
		"name":            types.StringType,
		"normalized_name": types.StringType,
		"protocol_type":   types.StringType,
		"is_cached":       types.BoolType,
		"versions":        types.ListType{ElemType: types.ObjectType{AttrTypes: feedPackageMinimalVersionTypes()}},
	}}
}

func (d *feedPackagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_packages"
}

func (d *feedPackagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the packages of an Azure DevOps Artifacts feed, " +
			"optionally filtered by package type or name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A stable identifier of this listing."},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The name or ID of the feed.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the project for a project-scoped feed. Omit for an organisation-scoped feed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"protocol_type": schema.StringAttribute{
				Optional:    true,
				Description: "Only list packages of this type: `npm`, `nuget`, `maven`, `pypi`, `upack` or `cargo`. The service reports the type as `Npm`, `NuGet`, `Maven`, `PyPi`, `UPack` or `Cargo`.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"package_name_query": schema.StringAttribute{
				Optional:    true,
				Description: "Only list packages whose name contains this text.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"include_all_versions": schema.BoolAttribute{
				Optional:    true,
				Description: "List every version of each package. By default only the latest version is listed.",
			},
			"include_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "Include deleted or unpublished versions.",
			},
			"include_description": schema.BoolAttribute{
				Optional:    true,
				Description: "Return the description of every version.",
			},
			"is_listed": schema.BoolAttribute{
				Optional: true,
				Description: "NuGet only: `false` also returns unlisted versions. " +
					"Setting it for another package type makes the service answer not found.",
			},
			"is_release": schema.BoolAttribute{
				Optional:    true,
				Description: "NuGet only: `false` also returns pre-release versions.",
			},
			"direct_upstream_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only list packages that came from this upstream source (UUID).",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"packages": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The packages of the feed.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":              feedPackageComputedString("The ID (UUID) of the package, as the package version data sources take it."),
					"name":            feedPackageComputedString("The name of the package."),
					"normalized_name": feedPackageComputedString("The normalized name of the package."),
					"protocol_type":   feedPackageComputedString("The package type."),
					"is_cached":       feedPackageComputedBool("Whether the package was saved from an upstream source."),
					"versions": schema.ListNestedAttribute{
						Computed:     true,
						Description:  "The versions of the package that were listed.",
						NestedObject: schema.NestedAttributeObject{Attributes: feedPackageMinimalVersionSchemaAttrs()},
					},
				}},
			},
		},
	}
}

func (d *feedPackagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *feedPackagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedPackagesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_packages.")
		return
	}

	args := feedapi.GetPackagesArgs{
		FeedId:             feedPackageStringPtr(state.FeedID),
		Project:            feedPackageStringPtr(state.ProjectID),
		ProtocolType:       feedPackageStringPtr(state.ProtocolType),
		PackageNameQuery:   feedPackageStringPtr(state.PackageNameQuery),
		IncludeAllVersions: feedPackageBoolPtr(state.IncludeAllVersions),
		IncludeDeleted:     feedPackageBoolPtr(state.IncludeDeleted),
		IncludeDescription: feedPackageBoolPtr(state.IncludeDescription),
		IsListed:           feedPackageBoolPtr(state.IsListed),
		IsRelease:          feedPackageBoolPtr(state.IsRelease),
	}
	if !state.DirectUpstreamID.IsNull() {
		id, err := uuid.Parse(state.DirectUpstreamID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("direct_upstream_id"), "Invalid UUID", err.Error())
			return
		}
		args.DirectUpstreamId = &id
	}

	packages, err := d.listPackages(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading feed packages", fmt.Sprintf("listing the packages of feed %q: %s", state.FeedID.ValueString(), err))
		return
	}

	objects := make([]attr.Value, 0, len(packages))
	for _, p := range packages {
		obj, diags := feedPackageObject(p)
		resp.Diagnostics.Append(diags...)
		objects = append(objects, obj)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	list, diags := types.ListValue(feedPackagesObjectType(), objects)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Packages = list
	state.ID = types.StringValue(feedPackagesID(state))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// listPackages pages through the packages of the feed until a page brings none
// the listing has not seen.
func (d *feedPackagesDataSource) listPackages(ctx context.Context, args feedapi.GetPackagesArgs) ([]feedapi.Package, error) {
	var all []feedapi.Package
	seen := map[string]bool{}
	top := feedPackagesPageSize
	for page := 0; page < feedPackagesMaxPages; page++ {
		skip := page * feedPackagesPageSize
		args.Top, args.Skip = &top, &skip
		got, err := d.client.FeedClient.GetPackages(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil || len(*got) == 0 {
			return all, nil
		}
		fresh := 0
		for _, p := range *got {
			key := ""
			if p.Id != nil {
				key = p.Id.String()
			}
			if key != "" && seen[key] {
				continue
			}
			seen[key] = true
			all = append(all, p)
			fresh++
		}
		if fresh == 0 || len(*got) < feedPackagesPageSize {
			return all, nil
		}
	}
	return nil, fmt.Errorf("more than %d pages of packages", feedPackagesMaxPages)
}

func feedPackageObject(p feedapi.Package) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	versions := []attr.Value{}
	if p.Versions != nil {
		for _, v := range *p.Versions {
			obj, d := feedPackageMinimalVersionObject(v)
			diags.Append(d...)
			versions = append(versions, obj)
		}
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: feedPackageMinimalVersionTypes()}, versions)
	diags.Append(d...)
	obj, d := types.ObjectValue(feedPackagesObjectType().AttrTypes, map[string]attr.Value{
		"id":              feedPackageUUID(p.Id),
		"name":            feedPackageString(p.Name),
		"normalized_name": feedPackageString(p.NormalizedName),
		"protocol_type":   feedPackageString(p.ProtocolType),
		"is_cached":       feedPackageFlag(p.IsCached),
		"versions":        list,
	})
	diags.Append(d...)
	return obj, diags
}

func feedPackagesID(s feedPackagesDataSourceModel) string {
	parts := []string{}
	if s.ProjectID.ValueString() != "" {
		parts = append(parts, s.ProjectID.ValueString())
	}
	parts = append(parts, s.FeedID.ValueString(), "packages")
	for _, filter := range []types.String{s.ProtocolType, s.PackageNameQuery} {
		if filter.ValueString() != "" {
			parts = append(parts, filter.ValueString())
		}
	}
	return strings.Join(parts, "/")
}
