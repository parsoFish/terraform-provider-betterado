package feed

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedRecycleBinPackagesDataSource{}

// The service returns the recycle bin in pages: one page is this many
// packages, and a listing stops after this many pages so a misbehaving service
// cannot loop it.
const (
	feedRecycleBinPackagesPageSize = 500
	feedRecycleBinPackagesMaxPages = 200
)

// feedRecycleBinPackagesDataSource implements data.betterado_feed_recycle_bin_packages.
type feedRecycleBinPackagesDataSource struct {
	client *client.AggregatedClient
}

// NewFeedRecycleBinPackagesDataSource returns a new framework data source for
// data.betterado_feed_recycle_bin_packages.
func NewFeedRecycleBinPackagesDataSource() datasource.DataSource {
	return &feedRecycleBinPackagesDataSource{}
}

type feedRecycleBinPackagesDataSourceModel struct {
	ID                 types.String `tfsdk:"id"`
	FeedID             types.String `tfsdk:"feed_id"`
	ProjectID          types.String `tfsdk:"project_id"`
	ProtocolType       types.String `tfsdk:"protocol_type"`
	PackageNameQuery   types.String `tfsdk:"package_name_query"`
	IncludeAllVersions types.Bool   `tfsdk:"include_all_versions"`
	Packages           types.List   `tfsdk:"packages"`
}

// feedRecycleBinVersionAttrTypes is the element type of a package's versions.
var feedRecycleBinVersionAttrTypes = map[string]attr.Type{
	"id":                 types.StringType,
	"version":            types.StringType,
	"normalized_version": types.StringType,
	"is_latest":          types.BoolType,
	"is_listed":          types.BoolType,
	"publish_date":       types.StringType,
}

// feedRecycleBinPackageAttrTypes is the element type of the packages list.
var feedRecycleBinPackageAttrTypes = map[string]attr.Type{
	"id":              types.StringType,
	"name":            types.StringType,
	"normalized_name": types.StringType,
	"protocol_type":   types.StringType,
	"versions":        types.ListType{ElemType: types.ObjectType{AttrTypes: feedRecycleBinVersionAttrTypes}},
}

func (d *feedRecycleBinPackagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_recycle_bin_packages"
}

func (d *feedRecycleBinPackagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the packages in the recycle bin of an Azure DevOps Artifacts feed: " +
			"the package versions that were deleted and can still be restored.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The feed_id the recycle bin was listed for, as given.",
			},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The name or ID of the feed.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID (UUID) of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"protocol_type": schema.StringAttribute{
				Optional:    true,
				Description: "Only list packages of this type (for example NuGet, npm, Maven, PyPI, upack or Cargo).",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"package_name_query": schema.StringAttribute{
				Optional:    true,
				Description: "Only list packages whose name matches this query.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"include_all_versions": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether every deleted version of a package is listed. By default only the latest one is.",
			},
			"packages": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The packages in the recycle bin, in the order the service returned them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              schema.StringAttribute{Computed: true, Description: "The ID of the package."},
						"name":            schema.StringAttribute{Computed: true, Description: "The display name of the package."},
						"normalized_name": schema.StringAttribute{Computed: true, Description: "The normalized name that identifies the package within its type."},
						"protocol_type":   schema.StringAttribute{Computed: true, Description: "The type of the package, for example NuGet or npm."},
						"versions": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The deleted versions of the package that the service listed.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":                 schema.StringAttribute{Computed: true, Description: "The ID of the package version."},
									"version":            schema.StringAttribute{Computed: true, Description: "The version as it was published."},
									"normalized_version": schema.StringAttribute{Computed: true, Description: "The version in the normal form of the package type."},
									"is_latest":          schema.BoolAttribute{Computed: true, Description: "Whether this is the latest version. Null when the service does not report it."},
									"is_listed":          schema.BoolAttribute{Computed: true, Description: "Whether the version is listed (NuGet and Cargo). Null when the service does not report it."},
									"publish_date":       schema.StringAttribute{Computed: true, Description: "When the version was published (RFC 3339); empty when the service does not report it."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *feedRecycleBinPackagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *feedRecycleBinPackagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg feedRecycleBinPackagesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_recycle_bin_packages.")
		return
	}

	feedID := cfg.FeedID.ValueString()
	args := feedapi.GetRecycleBinPackagesArgs{
		FeedId:           &feedID,
		Project:          nilIfEmpty(cfg.ProjectID.ValueString()),
		ProtocolType:     nilIfEmpty(cfg.ProtocolType.ValueString()),
		PackageNameQuery: nilIfEmpty(cfg.PackageNameQuery.ValueString()),
	}
	if !cfg.IncludeAllVersions.IsNull() && !cfg.IncludeAllVersions.IsUnknown() {
		v := cfg.IncludeAllVersions.ValueBool()
		args.IncludeAllVersions = &v
	}

	packages, err := feedRecycleBinListPackages(ctx, d.client.FeedClient, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing the recycle bin of feed %q: %s", feedID, err))
		return
	}

	list, diags := feedRecycleBinPackagesToList(packages)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	cfg.Packages = list
	cfg.ID = cfg.FeedID
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

// feedRecycleBinListPackages pages through the recycle bin until a page is
// short, brings no package not seen before, or the page limit is reached.
func feedRecycleBinListPackages(ctx context.Context, fc feedapi.Client, args feedapi.GetRecycleBinPackagesArgs) ([]feedapi.Package, error) {
	var all []feedapi.Package
	seen := map[string]bool{}
	top := feedRecycleBinPackagesPageSize
	for page := 0; page < feedRecycleBinPackagesMaxPages; page++ {
		skip := page * feedRecycleBinPackagesPageSize
		args.Top, args.Skip = &top, &skip
		got, err := fc.GetRecycleBinPackages(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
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
			fresh++
			all = append(all, p)
		}
		if fresh == 0 || len(*got) < feedRecycleBinPackagesPageSize {
			return all, nil
		}
	}
	return nil, fmt.Errorf("more than %d pages of packages", feedRecycleBinPackagesMaxPages)
}

// feedRecycleBinPackagesToList converts the API packages into the packages list.
func feedRecycleBinPackagesToList(packages []feedapi.Package) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: feedRecycleBinPackageAttrTypes}
	elems := []attr.Value{}
	for _, p := range packages {
		versions, diags := feedRecycleBinVersionsToList(p.Versions)
		if diags.HasError() {
			return types.ListNull(objType), diags
		}
		id := ""
		if p.Id != nil {
			id = p.Id.String()
		}
		obj, diags := types.ObjectValue(feedRecycleBinPackageAttrTypes, map[string]attr.Value{
			"id":              types.StringValue(id),
			"name":            types.StringValue(feedRecycleBinDeref(p.Name)),
			"normalized_name": types.StringValue(feedRecycleBinDeref(p.NormalizedName)),
			"protocol_type":   types.StringValue(feedRecycleBinDeref(p.ProtocolType)),
			"versions":        versions,
		})
		if diags.HasError() {
			return types.ListNull(objType), diags
		}
		elems = append(elems, obj)
	}
	return types.ListValue(objType, elems)
}

func feedRecycleBinVersionsToList(versions *[]feedapi.MinimalPackageVersion) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: feedRecycleBinVersionAttrTypes}
	elems := []attr.Value{}
	if versions != nil {
		for _, v := range *versions {
			id := ""
			if v.Id != nil {
				id = v.Id.String()
			}
			published := ""
			if v.PublishDate != nil {
				published = v.PublishDate.Time.UTC().Format(time.RFC3339)
			}
			obj, diags := types.ObjectValue(feedRecycleBinVersionAttrTypes, map[string]attr.Value{
				"id":                 types.StringValue(id),
				"version":            types.StringValue(feedRecycleBinDeref(v.Version)),
				"normalized_version": types.StringValue(feedRecycleBinDeref(v.NormalizedVersion)),
				"is_latest":          feedRecycleBinBool(v.IsLatest),
				"is_listed":          feedRecycleBinBool(v.IsListed),
				"publish_date":       types.StringValue(published),
			})
			if diags.HasError() {
				return types.ListNull(objType), diags
			}
			elems = append(elems, obj)
		}
	}
	return types.ListValue(objType, elems)
}

func feedRecycleBinDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func feedRecycleBinBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}
