package feed

// feed_recycle_bin_common.go — the shape the three recycle bin data sources
// share: one version of a package that sits in a feed's recycle bin.

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// feedRecycleBinPackageUUID parses the package (or version) id a data source
// was configured with; the schema already validates the form, so a failure
// here is reported rather than assumed away.
func feedRecycleBinParseID(attribute, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%s %q is not a UUID: %w", attribute, value, err)
	}
	return id, nil
}

// feedRecycleBinReadError names what could not be read; a 404 means the
// package or version is not in the recycle bin (it may be live, or already
// permanently deleted).
func feedRecycleBinReadError(diags *diag.Diagnostics, what string, err error) {
	if utils.ResponseWasNotFound(err) {
		diags.AddError("Not found in the recycle bin", fmt.Sprintf("%s was not found in the recycle bin of the feed: it is not deleted, or it was already permanently deleted. %s", what, err))
		return
	}
	diags.AddError("Error reading the recycle bin", fmt.Sprintf("reading %s: %s", what, err))
}

// feedRecycleBinViewModel is one feed view a version belongs to.
type feedRecycleBinViewModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Type       types.String `tfsdk:"type"`
	Visibility types.String `tfsdk:"visibility"`
}

func feedRecycleBinViewObjectType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":         types.StringType,
		"name":       types.StringType,
		"type":       types.StringType,
		"visibility": types.StringType,
	}}
}

func feedRecycleBinViewsSchema() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The feed views the version belongs to.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"id":         schema.StringAttribute{Computed: true, Description: "The id of the view."},
				"name":       schema.StringAttribute{Computed: true, Description: "The name of the view."},
				"type":       schema.StringAttribute{Computed: true, Description: "The type of the view: implicit or release."},
				"visibility": schema.StringAttribute{Computed: true, Description: "The visibility of the view: private, collection or organization."},
			},
		},
	}
}

func feedRecycleBinViews(ctx context.Context, views *[]feedapi.FeedView) (types.List, diag.Diagnostics) {
	models := []feedRecycleBinViewModel{}
	if views != nil {
		for _, v := range *views {
			m := feedRecycleBinViewModel{
				ID:         feedReadOnlyUUID(v.Id),
				Name:       feedReadOnlyString(v.Name),
				Type:       types.StringNull(),
				Visibility: types.StringNull(),
			}
			if v.Type != nil {
				m.Type = types.StringValue(string(*v.Type))
			}
			if v.Visibility != nil {
				m.Visibility = types.StringValue(string(*v.Visibility))
			}
			models = append(models, m)
		}
	}
	return types.ListValueFrom(ctx, feedRecycleBinViewObjectType(), models)
}

func feedRecycleBinSourceChain(ctx context.Context, chain *[]feedapi.UpstreamSource) (types.List, diag.Diagnostics) {
	models := []feedReadOnlySourceChainModel{}
	if chain != nil {
		for _, src := range *chain {
			m := feedReadOnlySourceChainModel{
				ID:              feedReadOnlyUUID(src.Id),
				Name:            feedReadOnlyString(src.Name),
				Location:        feedReadOnlyString(src.Location),
				DisplayLocation: feedReadOnlyString(src.DisplayLocation),
				SourceType:      types.StringNull(),
			}
			if src.UpstreamSourceType != nil {
				m.SourceType = types.StringValue(string(*src.UpstreamSourceType))
			}
			models = append(models, m)
		}
	}
	return feedReadOnlySourceChainList(ctx, models)
}

func feedRecycleBinStringList(ctx context.Context, values *[]string) (types.List, diag.Diagnostics) {
	items := []string{}
	if values != nil {
		items = *values
	}
	return types.ListValueFrom(ctx, types.StringType, items)
}

// feedRecycleBinVersionModel is the state of one recycle bin package version,
// both as the nested element of the versions list and, with the same
// attributes, flat on the single-version data source.
type feedRecycleBinVersionModel struct {
	ID                           types.String `tfsdk:"id"`
	Version                      types.String `tfsdk:"version"`
	NormalizedVersion            types.String `tfsdk:"normalized_version"`
	Author                       types.String `tfsdk:"author"`
	Description                  types.String `tfsdk:"description"`
	Summary                      types.String `tfsdk:"summary"`
	IsLatest                     types.Bool   `tfsdk:"is_latest"`
	IsListed                     types.Bool   `tfsdk:"is_listed"`
	IsDeleted                    types.Bool   `tfsdk:"is_deleted"`
	PublishDate                  types.String `tfsdk:"publish_date"`
	DeletedDate                  types.String `tfsdk:"deleted_date"`
	ScheduledPermanentDeleteDate types.String `tfsdk:"scheduled_permanent_delete_date"`
	DirectUpstreamSourceID       types.String `tfsdk:"direct_upstream_source_id"`
	Tags                         types.List   `tfsdk:"tags"`
	Views                        types.List   `tfsdk:"views"`
	SourceChain                  types.List   `tfsdk:"source_chain"`
}

// feedRecycleBinVersionAttributes are the computed attributes of a recycle bin
// version (everything but the id, which each data source describes itself).
func feedRecycleBinVersionAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"version":                         schema.StringAttribute{Computed: true, Description: "The version as published."},
		"normalized_version":              schema.StringAttribute{Computed: true, Description: "The version in the normal form of the package type."},
		"author":                          schema.StringAttribute{Computed: true, Description: "The author of the version."},
		"description":                     schema.StringAttribute{Computed: true, Description: "The description of the version."},
		"summary":                         schema.StringAttribute{Computed: true, Description: "The summary of the version."},
		"is_latest":                       schema.BoolAttribute{Computed: true, Description: "Whether this is the latest version of the package."},
		"is_listed":                       schema.BoolAttribute{Computed: true, Description: "Whether the version is listed (NuGet and Cargo only)."},
		"is_deleted":                      schema.BoolAttribute{Computed: true, Description: "Whether the version is deleted."},
		"publish_date":                    schema.StringAttribute{Computed: true, Description: "When the version was published to the feed (RFC 3339)."},
		"deleted_date":                    schema.StringAttribute{Computed: true, Description: "When the version was moved to the recycle bin (RFC 3339)."},
		"scheduled_permanent_delete_date": schema.StringAttribute{Computed: true, Description: "When the service permanently deletes the version if it is not restored first (RFC 3339)."},
		"direct_upstream_source_id":       schema.StringAttribute{Computed: true, Description: "The id of the upstream source the version was ingested from; null for a version published directly."},
		"tags":                            schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The tags of the version."},
		"views":                           feedRecycleBinViewsSchema(),
		"source_chain":                    feedReadOnlySourceChainSchema(),
	}
}

func feedRecycleBinVersionObjectType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":                              types.StringType,
		"version":                         types.StringType,
		"normalized_version":              types.StringType,
		"author":                          types.StringType,
		"description":                     types.StringType,
		"summary":                         types.StringType,
		"is_latest":                       types.BoolType,
		"is_listed":                       types.BoolType,
		"is_deleted":                      types.BoolType,
		"publish_date":                    types.StringType,
		"deleted_date":                    types.StringType,
		"scheduled_permanent_delete_date": types.StringType,
		"direct_upstream_source_id":       types.StringType,
		"tags":                            types.ListType{ElemType: types.StringType},
		"views":                           types.ListType{ElemType: feedRecycleBinViewObjectType()},
		"source_chain":                    types.ListType{ElemType: feedReadOnlySourceChainObjectType()},
	}}
}

// feedRecycleBinVersionFrom converts the API's version into its model.
func feedRecycleBinVersionFrom(ctx context.Context, v feedapi.RecycleBinPackageVersion) (feedRecycleBinVersionModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	tags, d := feedRecycleBinStringList(ctx, v.Tags)
	diags.Append(d...)
	views, d := feedRecycleBinViews(ctx, v.Views)
	diags.Append(d...)
	chain, d := feedRecycleBinSourceChain(ctx, v.SourceChain)
	diags.Append(d...)
	return feedRecycleBinVersionModel{
		ID:                           feedReadOnlyUUID(v.Id),
		Version:                      feedReadOnlyString(v.Version),
		NormalizedVersion:            feedReadOnlyString(v.NormalizedVersion),
		Author:                       feedReadOnlyString(v.Author),
		Description:                  feedReadOnlyString(v.Description),
		Summary:                      feedReadOnlyString(v.Summary),
		IsLatest:                     feedReadOnlyBool(v.IsLatest),
		IsListed:                     feedReadOnlyBool(v.IsListed),
		IsDeleted:                    feedReadOnlyBool(v.IsDeleted),
		PublishDate:                  feedReadOnlyTime(v.PublishDate),
		DeletedDate:                  feedReadOnlyTime(v.DeletedDate),
		ScheduledPermanentDeleteDate: feedReadOnlyTime(v.ScheduledPermanentDeleteDate),
		DirectUpstreamSourceID:       feedReadOnlyUUID(v.DirectUpstreamSourceId),
		Tags:                         tags,
		Views:                        views,
		SourceChain:                  chain,
	}, diags
}
