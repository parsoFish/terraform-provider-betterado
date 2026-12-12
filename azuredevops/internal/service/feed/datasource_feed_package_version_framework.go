package feed

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance at compile time.
var (
	_ datasource.DataSource                     = &feedPackageVersionDataSource{}
	_ datasource.DataSourceWithConfigure        = &feedPackageVersionDataSource{}
	_ datasource.DataSourceWithConfigValidators = &feedPackageVersionDataSource{}
)

// feedPackageVersionDataSource is the terraform-plugin-framework
// implementation of data.betterado_feed_package_version: one version of one package.
type feedPackageVersionDataSource struct {
	client *client.AggregatedClient
}

// NewFeedPackageVersionDataSource returns a new framework data source for
// data.betterado_feed_package_version.
func NewFeedPackageVersionDataSource() datasource.DataSource {
	return &feedPackageVersionDataSource{}
}

func (d *feedPackageVersionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_package_version"
}

func (d *feedPackageVersionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := feedPackageFullVersionSchemaAttrs()
	attrs["feed_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The name or ID of the feed.",
		Validators:  []validator.String{stringNotWhiteSpace()},
	}
	attrs["project_id"] = schema.StringAttribute{
		Optional:    true,
		Description: "The ID of the project for a project-scoped feed. Omit for an organisation-scoped feed.",
		Validators:  []validator.String{validate.UUIDStringCanonical()},
	}
	attrs["package_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The ID (UUID) of the package, as `betterado_feed_packages` reports it. It is not the package name.",
		Validators:  []validator.String{validate.UUIDStringCanonical()},
	}
	attrs["package_version_id"] = schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: "The ID (UUID) of the package version. Exactly one of `package_version_id` and `version` must be set.",
		Validators:  []validator.String{validate.UUIDStringCanonical()},
	}
	attrs["version"] = schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: "The version to look up, as published or normalized. Exactly one of `package_version_id` and `version` must be set.",
		Validators:  []validator.String{stringNotWhiteSpace()},
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read one version of a package in an Azure DevOps Artifacts feed.",
		Attributes:  attrs,
	}
}

// ConfigValidators requires exactly one of version and package_version_id.
func (d *feedPackageVersionDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("package_version_id"), path.MatchRoot("version")),
	}
}

func (d *feedPackageVersionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *feedPackageVersionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_package_version.")
		return
	}
	var feedID, projectID, packageID, versionID, version types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("feed_id"), &feedID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("project_id"), &projectID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("package_id"), &packageID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("package_version_id"), &versionID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("version"), &version)...)
	if resp.Diagnostics.HasError() {
		return
	}

	feed, project, pkg := feedPackageStringPtr(feedID), feedPackageStringPtr(projectID), feedPackageStringPtr(packageID)
	id := versionID.ValueString()
	if id == "" {
		found, err := d.lookupVersionID(ctx, feed, project, pkg, version.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error reading package version", err.Error())
			return
		}
		id = found
	}

	got, err := d.client.FeedClient.GetPackageVersion(ctx, feedapi.GetPackageVersionArgs{
		FeedId: feed, Project: project, PackageId: pkg, PackageVersionId: &id,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Package version not found", fmt.Sprintf(
				"package %s has no version with id %s in feed %q: %s", packageID.ValueString(), id, feedID.ValueString(), err,
			))
			return
		}
		resp.Diagnostics.AddError("Error reading package version", fmt.Sprintf(
			"reading version %s of package %s in feed %q: %s", id, packageID.ValueString(), feedID.ValueString(), err,
		))
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Package version not found", fmt.Sprintf("the service returned nothing for version %s of package %s", id, packageID.ValueString()))
		return
	}

	values, diags := feedPackageFullVersionValues(*got)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	values["feed_id"] = feedID
	values["project_id"] = projectID
	values["package_id"] = packageID
	values["package_version_id"] = types.StringValue(id)
	if values["id"].IsNull() {
		values["id"] = types.StringValue(id)
	}
	feedPackageSetAttributes(ctx, req, resp, values)
}

// feedPackageSetAttributes writes every attribute of values into the state.
func feedPackageSetAttributes(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse, values map[string]attr.Value) {
	resp.State.Raw = req.Config.Raw.Copy()
	for name, value := range values {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
}

// lookupVersionID finds the id of the version published as version, matching
// the version as published or its normalized form.
func (d *feedPackageVersionDataSource) lookupVersionID(ctx context.Context, feed, project, pkg *string, version string) (string, error) {
	all, err := d.client.FeedClient.GetPackageVersions(ctx, feedapi.GetPackageVersionsArgs{
		FeedId: feed, Project: project, PackageId: pkg,
	})
	if err != nil {
		return "", fmt.Errorf("listing the versions of package %s: %w", feedPackageDeref(pkg), err)
	}
	if all != nil {
		for _, v := range *all {
			if v.Id == nil {
				continue
			}
			if (v.Version != nil && strings.EqualFold(*v.Version, version)) ||
				(v.NormalizedVersion != nil && strings.EqualFold(*v.NormalizedVersion, version)) {
				return v.Id.String(), nil
			}
		}
	}
	return "", fmt.Errorf("package %s has no version %q in feed %q", feedPackageDeref(pkg), version, feedPackageDeref(feed))
}

func feedPackageDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
