package feed

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

// feedDataSourceComputedString is a computed-only string attribute of the
// data source.
func feedDataSourceComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

// feedDataSourceUpstreamSourceNestedObject is the schema of one upstream_source
// element of data.betterado_feed: every field is read-only here. The element
// keys match feedUpstreamSourceAttrTypes, the object type the resource uses.
func feedDataSourceUpstreamSourceNestedObject() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"id":                              feedDataSourceComputedString("The service-assigned ID of the upstream source."),
			"name":                            feedDataSourceComputedString("The display name of the upstream source."),
			"protocol":                        feedDataSourceComputedString("The package type of the upstream source: npm, nuget, maven, pypi, upack or cargo."),
			"location":                        feedDataSourceComputedString("The locator of the upstream source: the URL of a public registry, or the azure-feed:// locator of an internal feed."),
			"display_location":                feedDataSourceComputedString("A human-readable locator for the upstream source. It can change over time."),
			"upstream_source_type":            feedDataSourceComputedString("The kind of upstream source: `public` or `internal`."),
			"internal_upstream_collection_id": feedDataSourceComputedString("For an internal upstream source, the ID of the Azure DevOps organization that contains the referenced feed."),
			"internal_upstream_feed_id":       feedDataSourceComputedString("For an internal upstream source, the ID of the referenced feed."),
			"internal_upstream_project_id":    feedDataSourceComputedString("For an internal upstream source, the ID of the project of the referenced feed."),
			"internal_upstream_view_id":       feedDataSourceComputedString("For an internal upstream source, the ID of the view of the referenced feed."),
			"service_endpoint_id":             feedDataSourceComputedString("The ID of the service endpoint that holds the credentials for a private external upstream source."),
			"service_endpoint_project_id":     feedDataSourceComputedString("The ID of the project of the service endpoint named by `service_endpoint_id`."),
			"status":                          feedDataSourceComputedString("The health of the upstream source: `ok` or `disabled`."),
			"status_details": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The reasons for the status of the upstream source.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reason": feedDataSourceComputedString("A human-readable reason for the status."),
					},
				},
			},
			"deleted_date": feedDataSourceComputedString("When the upstream source was deleted (RFC 3339), if it was."),
		},
	}
}

// feedDataSourceViewAttribute is the computed `view` attribute of the data source.
func feedDataSourceViewAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: "The view the feed was addressed through (id, name, type, visibility); null when read by feed name or ID alone. Address a view as `name = \"<feed>@<view>\"`.",
		Attributes: map[string]schema.Attribute{
			"id":         feedDataSourceComputedString("The ID of the view."),
			"name":       feedDataSourceComputedString("The name of the view."),
			"type":       feedDataSourceComputedString("The type of the view."),
			"visibility": feedDataSourceComputedString("The visibility of the view."),
		},
	}
}
