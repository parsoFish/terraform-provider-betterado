package extensionmanagement

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// This file holds the helpers shared by the read-only Extension Management
// data sources betterado_extensions, betterado_extension_states and
// betterado_extension_scopes. Every name carries the extensionReads prefix.

// extensionReadsClient resolves the aggregated client a data source was
// configured with, or reports why it could not.
func extensionReadsClient(req datasource.ConfigureRequest, d *diag.Diagnostics) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		d.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return nil
	}
	return agg
}

// extensionReadsTime renders an API timestamp as RFC 3339, or null when absent.
func extensionReadsTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// extensionReadsIssueModel is one installation issue of an installed extension.
type extensionReadsIssueModel struct {
	Message types.String `tfsdk:"message"`
	Source  types.String `tfsdk:"source"`
	Type    types.String `tfsdk:"type"`
}

// extensionReadsIssueAttributes is the nested schema of an installation issue.
func extensionReadsIssueAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"message": schema.StringAttribute{
			Computed:    true,
			Description: "The error message.",
		},
		"source": schema.StringAttribute{
			Computed:    true,
			Description: "Source of the installation issue, for example Demands.",
		},
		"type": schema.StringAttribute{
			Computed:    true,
			Description: "Installation issue type: Warning or Error.",
		},
	}
}

// extensionReadsFlattenIssues maps installation issues to their model; absent
// issues yield an empty (never null) list.
func extensionReadsFlattenIssues(issues *[]extensionmanagement.InstalledExtensionStateIssue) []extensionReadsIssueModel {
	out := make([]extensionReadsIssueModel, 0)
	if issues == nil {
		return out
	}
	for _, issue := range *issues {
		item := extensionReadsIssueModel{
			Message: types.StringPointerValue(issue.Message),
			Source:  types.StringPointerValue(issue.Source),
			Type:    types.StringNull(),
		}
		if issue.Type != nil {
			item.Type = types.StringValue(string(*issue.Type))
		}
		out = append(out, item)
	}
	return out
}

// extensionReadsFlags renders the extension state flags as returned by the
// service ("none", or a comma separated set such as "builtIn, trusted").
func extensionReadsFlags(flags *extensionmanagement.ExtensionStateFlags) types.String {
	if flags == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*flags))
}

// extensionReadsBool returns a pointer to an optional bool, or nil when it is
// null or unknown so the service default applies.
func extensionReadsBool(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.Bool(v.ValueBool())
}
