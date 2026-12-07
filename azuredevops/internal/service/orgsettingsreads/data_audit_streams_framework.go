package orgsettingsreads

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*AuditStreamsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AuditStreamsDataSource)(nil)
)

// NewAuditStreamsDataSource is the constructor for the framework provider.
func NewAuditStreamsDataSource() datasource.DataSource {
	return &AuditStreamsDataSource{}
}

// AuditStreamsDataSource is the terraform-plugin-framework implementation of
// the betterado_audit_streams data source: every audit stream of the
// organisation. The sink inputs (URLs, tokens, connection strings) are never
// returned.
type AuditStreamsDataSource struct {
	client *client.AggregatedClient
}

type orgSettingsReadsAuditStreamsModel struct {
	ID      types.String                       `tfsdk:"id"`
	Streams []orgSettingsReadsAuditStreamEntry `tfsdk:"streams"`
}

type orgSettingsReadsAuditStreamEntry struct {
	StreamID     types.Int64  `tfsdk:"stream_id"`
	ConsumerType types.String `tfsdk:"consumer_type"`
	DisplayName  types.String `tfsdk:"display_name"`
	Status       types.String `tfsdk:"status"`
	StatusReason types.String `tfsdk:"status_reason"`
	CreatedTime  types.String `tfsdk:"created_time"`
	UpdatedTime  types.String `tfsdk:"updated_time"`
}

func (d *AuditStreamsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_audit_streams"
}

func (d *AuditStreamsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the audit streams of the organisation. The inputs of a stream's sink (URLs, tokens, connection strings) are never returned.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The organisation URL the streams were read from.",
			},
			"streams": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The audit streams, ordered by `stream_id`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"stream_id":     schema.Int64Attribute{Computed: true, Description: "The ID of the stream."},
						"consumer_type": schema.StringAttribute{Computed: true, Description: "The kind of sink the stream sends to, for example `Splunk`, `AzureEventHub`, `AzureMonitorLogs` or `EventGrid`."},
						"display_name":  schema.StringAttribute{Computed: true, Description: "The display name of the stream."},
						"status":        schema.StringAttribute{Computed: true, Description: "The status of the stream: `enabled`, `disabledByUser`, `disabledBySystem`, `deleted`, `backfilling` or `unknown`."},
						"status_reason": schema.StringAttribute{Computed: true, Description: "Why the stream has its status, for example that the system disabled it; empty when the service gives none."},
						"created_time":  schema.StringAttribute{Computed: true, Description: "When the stream was created, as the service reports it."},
						"updated_time":  schema.StringAttribute{Computed: true, Description: "When the stream was last updated, as the service reports it."},
					},
				},
			},
		},
	}
}

func (d *AuditStreamsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = orgSettingsReadsConfigure(req, resp)
}

func (d *AuditStreamsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.OrgSettingsReadsClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	found, err := d.client.OrgSettingsReadsClient.ListAuditStreams(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading audit streams", err.Error())
		return
	}

	streams := make([]orgSettingsReadsAuditStreamEntry, 0, len(found))
	for _, s := range found {
		streams = append(streams, orgSettingsReadsAuditStreamEntry{
			StreamID:     types.Int64Value(int64(s.ID)),
			ConsumerType: types.StringValue(s.ConsumerType),
			DisplayName:  types.StringValue(s.DisplayName),
			Status:       types.StringValue(s.Status),
			StatusReason: types.StringValue(s.StatusReason),
			CreatedTime:  types.StringValue(s.CreatedTime),
			UpdatedTime:  types.StringValue(s.UpdatedTime),
		})
	}
	sort.SliceStable(streams, func(i, j int) bool { return streams[i].StreamID.ValueInt64() < streams[j].StreamID.ValueInt64() })

	state := orgSettingsReadsAuditStreamsModel{ID: types.StringValue(d.client.OrganizationURL), Streams: streams}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
