package extensionmanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

var (
	_ datasource.DataSource              = (*extensionAuditLogDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*extensionAuditLogDataSource)(nil)
)

// extensionAuditLogDataSource is the implementation of the
// betterado_extension_audit_log data source.
type extensionAuditLogDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionAuditLogDataSource returns the betterado_extension_audit_log data source.
func NewExtensionAuditLogDataSource() datasource.DataSource {
	return &extensionAuditLogDataSource{}
}

var extensionAuditLogEntryType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"audit_action":            types.StringType,
	"audit_date":              types.StringType,
	"comment":                 types.StringType,
	"updated_by_id":           types.StringType,
	"updated_by_display_name": types.StringType,
}}

type extensionAuditLogModel struct {
	ID            types.String `tfsdk:"id"`
	PublisherName types.String `tfsdk:"publisher_name"`
	ExtensionName types.String `tfsdk:"extension_name"`
	Entries       types.List   `tfsdk:"entries"`
}

func (d *extensionAuditLogDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension_audit_log"
}

func (d *extensionAuditLogDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the audit log (install and update history) of an installed Azure DevOps extension. A built-in extension has no history and yields no entries.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true, Description: "`publisher_name/extension_name`."},
			"publisher_name": extensionDataRequiredSegment("The publisher of the extension."),
			"extension_name": extensionDataRequiredSegment("The name of the extension."),
			"entries": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The audit entries in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"audit_action":            schema.StringAttribute{Computed: true, Description: "The change that was made, for example `I` (install) or `U` (update)."},
					"audit_date":              schema.StringAttribute{Computed: true, Description: "When the change was made (RFC 3339)."},
					"comment":                 schema.StringAttribute{Computed: true, Description: "Extra information about the change; empty when the service gave none."},
					"updated_by_id":           schema.StringAttribute{Computed: true, Description: "The id of the identity that made the change."},
					"updated_by_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity that made the change."},
				}},
			},
		},
	}
}

func (d *extensionAuditLogDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionDataSourceConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *extensionAuditLogDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionAuditLogModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, ok := extensionDataSourceAPI(d.client, resp)
	if !ok {
		return
	}
	publisher, extension := model.PublisherName.ValueString(), model.ExtensionName.ValueString()
	auditLog, err := api.GetAuditLog(ctx, &extensionmgmtdata.ExtensionArgs{PublisherName: &publisher, ExtensionName: &extension})
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension audit log", fmt.Sprintf("Reading the audit log of %s/%s. Error: %v", publisher, extension, err))
		return
	}
	elems := []attr.Value{}
	if auditLog != nil && auditLog.Entries != nil {
		for _, entry := range *auditLog.Entries {
			var byID, byName string
			if entry.UpdatedBy != nil {
				byID, byName = extensionIdentityParts(entry.UpdatedBy.Id, entry.UpdatedBy.DisplayName)
			}
			obj, diags := types.ObjectValue(extensionAuditLogEntryType.AttrTypes, map[string]attr.Value{
				"audit_action":            types.StringValue(extensionStringValue(entry.AuditAction)),
				"audit_date":              types.StringValue(extensionTimeString(entry.AuditDate)),
				"comment":                 types.StringValue(extensionStringValue(entry.Comment)),
				"updated_by_id":           types.StringValue(byID),
				"updated_by_display_name": types.StringValue(byName),
			})
			resp.Diagnostics.Append(diags...)
			elems = append(elems, obj)
		}
	}
	list, diags := types.ListValue(extensionAuditLogEntryType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(publisher + extensionDataIDSeparator + extension)
	model.Entries = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
