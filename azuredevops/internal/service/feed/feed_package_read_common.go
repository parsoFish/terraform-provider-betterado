package feed

// feed_package_read_common.go — helpers shared by the read-only package data
// sources (data.betterado_feed_package and the protocol-specific
// *_package_version data sources) and the npm dist-tag resource.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/packagingshared"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// feedPackageClientFromProviderData extracts the aggregated client handed to a
// resource or data source by the provider; nil provider data (the validate
// phase) returns nil without a diagnostic.
func feedPackageClientFromProviderData(providerData any, diags *diag.Diagnostics) *client.AggregatedClient {
	if providerData == nil {
		return nil
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData))
		return nil
	}
	return agg
}

// feedPackageSourceChainModel is one upstream source an ingested package
// version came through.
type feedPackageSourceChainModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Location        types.String `tfsdk:"location"`
	DisplayLocation types.String `tfsdk:"display_location"`
	SourceType      types.String `tfsdk:"source_type"`
}

func feedPackageSourceChainObjectType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":               types.StringType,
		"name":             types.StringType,
		"location":         types.StringType,
		"display_location": types.StringType,
		"source_type":      types.StringType,
	}}
}

// feedPackageSourceChainList converts the API's source chain; a package that
// was published directly has none, which is an empty list.
func feedPackageSourceChainList(ctx context.Context, chain *[]packagingshared.UpstreamSourceInfo) (types.List, diag.Diagnostics) {
	models := []feedPackageSourceChainModel{}
	if chain != nil {
		for _, src := range *chain {
			m := feedPackageSourceChainModel{
				ID:              types.StringNull(),
				Name:            feedPackageStringOrNull(src.Name),
				Location:        feedPackageStringOrNull(src.Location),
				DisplayLocation: feedPackageStringOrNull(src.DisplayLocation),
				SourceType:      types.StringNull(),
			}
			if src.Id != nil {
				m.ID = types.StringValue(src.Id.String())
			}
			if src.SourceType != nil {
				m.SourceType = types.StringValue(string(*src.SourceType))
			}
			models = append(models, m)
		}
	}
	return types.ListValueFrom(ctx, feedPackageSourceChainObjectType(), models)
}

func feedPackageStringOrNull(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func feedPackageTimeOrNull(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format("2006-01-02T15:04:05Z07:00"))
}

func feedPackageBoolOrNull(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

// feedPackageBoolPtr returns the configured value of an optional bool, or nil
// when it is not set (so the service default applies).
func feedPackageBoolPtr(b types.Bool) *bool {
	if b.IsNull() || b.IsUnknown() {
		return nil
	}
	v := b.ValueBool()
	return &v
}

// feedPackageJoinID builds a data source id from its non-empty parts.
func feedPackageJoinID(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "/")
}

// feedPackageSourceChainSchema is the computed source_chain attribute of the
// package version data sources.
func feedPackageSourceChainSchema() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The upstream sources the version was ingested through; the first is the immediate source. Empty for a version that was published to the feed directly.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"id":               schema.StringAttribute{Computed: true, Description: "The id of the upstream source."},
				"name":             schema.StringAttribute{Computed: true, Description: "The display name of the upstream source."},
				"location":         schema.StringAttribute{Computed: true, Description: "The locator used to connect to the upstream source."},
				"display_location": schema.StringAttribute{Computed: true, Description: "The user-friendly locator of the upstream source."},
				"source_type":      schema.StringAttribute{Computed: true, Description: "The source type, such as public or internal."},
			},
		},
	}
}
