package taskagent

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/agentpackages"
)

// agentPackagesDefaultType is the package type the service serves for the
// pipeline agent; it is used when package_type is not configured.
const agentPackagesDefaultType = "agent"

// agentPackagesVersionPattern is the dotted form the service accepts in the
// version segment of the route.
var agentPackagesVersionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = (*AgentPackagesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentPackagesDataSource)(nil)
)

// AgentPackagesDataSource is the terraform-plugin-framework data source for
// betterado_agent_packages.
type AgentPackagesDataSource struct {
	client *client.AggregatedClient
}

// NewAgentPackagesDataSource returns a new framework data source for betterado_agent_packages.
func NewAgentPackagesDataSource() datasource.DataSource {
	return &AgentPackagesDataSource{}
}

type agentPackagesDataModel struct {
	ID          types.String             `tfsdk:"id"`
	PackageType types.String             `tfsdk:"package_type"`
	Platform    types.String             `tfsdk:"platform"`
	Version     types.String             `tfsdk:"version"`
	Packages    []agentPackagesItemModel `tfsdk:"packages"`
}

type agentPackagesItemModel struct {
	Type        types.String `tfsdk:"type"`
	Platform    types.String `tfsdk:"platform"`
	Version     types.String `tfsdk:"version"`
	DownloadURL types.String `tfsdk:"download_url"`
	HashValue   types.String `tfsdk:"hash_value"`
	Filename    types.String `tfsdk:"filename"`
	InfoURL     types.String `tfsdk:"info_url"`
	CreatedOn   types.String `tfsdk:"created_on"`
}

func (d *AgentPackagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_packages"
}

func (d *AgentPackagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the downloadable Azure Pipelines agent packages " +
			"(version, platform, download URL and hash). Without `platform` it lists the newest versions " +
			"for every platform; with `platform` it lists that platform's versions; with `platform` and " +
			"`version` it reads exactly one package.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source, built from the package type, platform and version that were looked up.",
			},
			"package_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The package type to look up. Defaults to `agent`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"platform": schema.StringAttribute{
				Optional:    true,
				Description: "Narrow the lookup to one platform, for example `linux-x64`, `win-x64` or `osx-arm64`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Description: "Read exactly one version, in the form `major.minor.patch` (for example `5.282.0`). Requires `platform`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(agentPackagesVersionPattern, "must be of the form major.minor.patch, for example 5.282.0"),
					stringvalidator.AlsoRequires(path.MatchRoot("platform")),
				},
			},
			"packages": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The packages found, in the order the service returns them (newest first).",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							Computed:    true,
							Description: "The type of the package (for example `agent`).",
						},
						"platform": schema.StringAttribute{
							Computed:    true,
							Description: "The platform of the package (for example `linux-x64`).",
						},
						"version": schema.StringAttribute{
							Computed:    true,
							Description: "The version of the package, as `major.minor.patch`.",
						},
						"download_url": schema.StringAttribute{
							Computed:    true,
							Description: "A direct link to download the package.",
						},
						"hash_value": schema.StringAttribute{
							Computed:    true,
							Description: "The hash of the package file, as the service reports it.",
						},
						"filename": schema.StringAttribute{
							Computed:    true,
							Description: "The file name of the package.",
						},
						"info_url": schema.StringAttribute{
							Computed:    true,
							Description: "A link to documentation about the package.",
						},
						"created_on": schema.StringAttribute{
							Computed:    true,
							Description: "When the package was created, in RFC 3339 form.",
						},
					},
				},
			},
		},
	}
}

func (d *AgentPackagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *AgentPackagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model agentPackagesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	packageType := agentPackagesDefaultType
	if !model.PackageType.IsNull() && !model.PackageType.IsUnknown() {
		packageType = model.PackageType.ValueString()
	}
	platform := model.Platform.ValueString()
	version := model.Version.ValueString()

	var found []taskagent.PackageMetadata
	if version != "" {
		pkg, err := d.client.AgentPackagesClient.GetPackage(ctx, agentpackages.GetPackageArgs{
			PackageType: &packageType, Platform: &platform, Version: &version,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading agent package",
				fmt.Sprintf("reading %s package %s for platform %s. Error: %v", packageType, version, platform, err))
			return
		}
		if pkg != nil {
			found = []taskagent.PackageMetadata{*pkg}
		}
	} else {
		list, err := d.client.AgentPackagesClient.GetPackages(ctx, agentpackages.GetPackagesArgs{
			PackageType: &packageType, Platform: &platform,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading agent packages",
				fmt.Sprintf("listing %s packages. Error: %v", packageType, err))
			return
		}
		if list != nil {
			found = *list
		}
	}

	model.ID = types.StringValue(agentPackagesID(packageType, platform, version))
	model.PackageType = types.StringValue(packageType)
	model.Packages = flattenAgentPackages(found)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// agentPackagesID joins the non-empty lookup segments the way the route does.
func agentPackagesID(packageType, platform, version string) string {
	parts := []string{packageType}
	if platform != "" {
		parts = append(parts, platform)
	}
	if version != "" {
		parts = append(parts, version)
	}
	return strings.Join(parts, "/")
}

func flattenAgentPackages(input []taskagent.PackageMetadata) []agentPackagesItemModel {
	results := make([]agentPackagesItemModel, 0, len(input))
	for _, element := range input {
		item := agentPackagesItemModel{
			Type:        types.StringPointerValue(element.Type),
			Platform:    types.StringPointerValue(element.Platform),
			Version:     types.StringNull(),
			DownloadURL: types.StringPointerValue(element.DownloadUrl),
			HashValue:   types.StringPointerValue(element.HashValue),
			Filename:    types.StringPointerValue(element.Filename),
			InfoURL:     types.StringPointerValue(element.InfoUrl),
			CreatedOn:   types.StringNull(),
		}
		if element.Version != nil {
			item.Version = types.StringValue(formatAgentPackageVersion(element.Version))
		}
		if element.CreatedOn != nil {
			item.CreatedOn = types.StringValue(element.CreatedOn.Time.UTC().Format(time.RFC3339))
		}
		results = append(results, item)
	}
	return results
}

func formatAgentPackageVersion(v *taskagent.PackageVersion) string {
	component := func(n *int) int {
		if n == nil {
			return 0
		}
		return *n
	}
	return fmt.Sprintf("%d.%d.%d", component(v.Major), component(v.Minor), component(v.Patch))
}
