package feed

// feed_readonly_common.go — helpers shared by the feed permissions, PyPI
// package version and recycle bin data sources.

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// feedReadOnlyTimeLayout is the RFC 3339 form every date attribute is exposed in.
const feedReadOnlyTimeLayout = "2006-01-02T15:04:05Z07:00"

// feedReadOnlyClient extracts the aggregated client handed to a data source by
// the provider; nil provider data (the validate phase) returns nil without a
// diagnostic.
func feedReadOnlyClient(providerData any, diags *diag.Diagnostics) *client.AggregatedClient {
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

func feedReadOnlyString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func feedReadOnlyBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func feedReadOnlyUUID(id *uuid.UUID) types.String {
	if id == nil {
		return types.StringNull()
	}
	return types.StringValue(id.String())
}

func feedReadOnlyTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(feedReadOnlyTimeLayout))
}

// feedReadOnlyBoolPtr returns the configured value of an optional bool, or nil
// when it is not set (so the service default applies).
func feedReadOnlyBoolPtr(b types.Bool) *bool {
	if b.IsNull() || b.IsUnknown() {
		return nil
	}
	v := b.ValueBool()
	return &v
}

// feedReadOnlyJoinID builds a data source id from its non-empty parts.
func feedReadOnlyJoinID(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "/")
}

// feedReadOnlySourceChainModel is one upstream source a package version came
// through.
type feedReadOnlySourceChainModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Location        types.String `tfsdk:"location"`
	DisplayLocation types.String `tfsdk:"display_location"`
	SourceType      types.String `tfsdk:"source_type"`
}

func feedReadOnlySourceChainObjectType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":               types.StringType,
		"name":             types.StringType,
		"location":         types.StringType,
		"display_location": types.StringType,
		"source_type":      types.StringType,
	}}
}

// feedReadOnlySourceChainList wraps models as a list; no sources is an empty
// list, never null.
func feedReadOnlySourceChainList(ctx context.Context, models []feedReadOnlySourceChainModel) (types.List, diag.Diagnostics) {
	if models == nil {
		models = []feedReadOnlySourceChainModel{}
	}
	return types.ListValueFrom(ctx, feedReadOnlySourceChainObjectType(), models)
}

// feedReadOnlySourceChainSchema is the computed source_chain attribute.
func feedReadOnlySourceChainSchema() schema.Attribute {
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
