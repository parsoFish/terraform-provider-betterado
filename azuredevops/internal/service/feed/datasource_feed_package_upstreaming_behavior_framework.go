package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedPackageUpstreamingBehaviorDataSource{}

// feedPackageUpstreamingBehaviorDataSource implements
// data.betterado_feed_package_upstreaming_behavior.
type feedPackageUpstreamingBehaviorDataSource struct {
	client *client.AggregatedClient
}

// NewFeedPackageUpstreamingBehaviorDataSource returns a new framework data source
// for data.betterado_feed_package_upstreaming_behavior.
func NewFeedPackageUpstreamingBehaviorDataSource() datasource.DataSource {
	return &feedPackageUpstreamingBehaviorDataSource{}
}

func (d *feedPackageUpstreamingBehaviorDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package_upstreaming_behavior"
}

func (d *feedPackageUpstreamingBehaviorDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read whether versions of one package that come from the external upstream " +
			"sources of an Azure DevOps Artifacts feed are offered. A package the service has no setting for reads as auto.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "<projectId>/<feedId>/<protocol>/<packageName>, without the project for an organisation-scoped feed.",
			},
			"feed_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (UUID) of the feed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID (UUID) of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"protocol": schema.StringAttribute{
				Required:    true,
				Description: "The package protocol: npm, nuget, maven, pypi or cargo.",
				Validators:  []validator.String{stringOneOf(feedPackageUpstreamingProtocols()...)},
			},
			"package_name": schema.StringAttribute{
				Required:    true,
				Description: "The package name: @scope/name for a scoped npm package, groupId:artifactId for Maven, the plain name otherwise.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"versions_from_external_upstreams": schema.StringAttribute{
				Computed:    true,
				Description: "auto or allowExternalVersions.",
			},
		},
	}
}

func (d *feedPackageUpstreamingBehaviorDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *feedPackageUpstreamingBehaviorDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg feedPackageUpstreamingBehaviorModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.PackageUpstreamingClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_package_upstreaming_behavior.")
		return
	}

	args := feedPackageUpstreamingArgs(cfg)
	if err := args.Validate(); err != nil {
		resp.Diagnostics.AddError("Invalid package", err.Error())
		return
	}
	got, err := d.client.PackageUpstreamingClient.Get(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the upstreaming behaviour of %s package %s: %s", args.Protocol, args.PackageName, err))
		return
	}
	cfg.ID = types.StringValue(feedPackageUpstreamingID(args))
	cfg.VersionsFromExternalUpstreams = types.StringValue(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
