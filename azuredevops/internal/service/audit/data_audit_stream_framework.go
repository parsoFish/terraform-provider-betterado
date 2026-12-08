package audit

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*AuditStreamDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AuditStreamDataSource)(nil)
)

// AuditStreamDataSource is the terraform-plugin-framework implementation of the
// betterado_audit_stream data source.
type AuditStreamDataSource struct {
	client *client.AggregatedClient
}

// NewAuditStreamDataSource returns a new datasource.DataSource.
func NewAuditStreamDataSource() datasource.DataSource {
	return &AuditStreamDataSource{}
}

type auditStreamDataModel struct {
	ID           types.String `tfsdk:"id"`
	StreamID     types.Int64  `tfsdk:"stream_id"`
	ConsumerType types.String `tfsdk:"consumer_type"`
	DisplayName  types.String `tfsdk:"display_name"`
	Status       types.String `tfsdk:"status"`
	StatusReason types.String `tfsdk:"status_reason"`
	CreatedTime  types.String `tfsdk:"created_time"`
	UpdatedTime  types.String `tfsdk:"updated_time"`
}

func (d *AuditStreamDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_audit_stream"
}

func auditStreamDataString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func (d *AuditStreamDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read an audit stream of the organisation by its id. The connection inputs of the sink are not returned.",
		Attributes: map[string]schema.Attribute{
			"stream_id": schema.Int64Attribute{
				Required:    true,
				Description: "The integer stream ID.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"id":            auditStreamDataString("The stream ID, as text."),
			"consumer_type": auditStreamDataString("The type of sink the stream delivers to."),
			"display_name":  auditStreamDataString("The label of the stream."),
			"status":        auditStreamDataString("The status of the stream: unknown, enabled, disabledByUser, disabledBySystem, deleted or backfilling."),
			"status_reason": auditStreamDataString("The reason for the current status, when the service gives one."),
			"created_time":  auditStreamDataString("When the stream was created, as an RFC 3339 timestamp."),
			"updated_time":  auditStreamDataString("When the stream was last updated, as an RFC 3339 timestamp."),
		},
	}
}

func (d *AuditStreamDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *AuditStreamDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config auditStreamDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := int(config.StreamID.ValueInt64())
	stream, err := d.client.AuditStreamsClient.GetStream(ctx, id)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Audit stream not found", fmt.Sprintf("no audit stream has the id %d: %s", id, err))
			return
		}
		resp.Diagnostics.AddError("Error reading audit stream", err.Error())
		return
	}
	if stream == nil || stream.ID <= 0 {
		resp.Diagnostics.AddError("Audit stream not found", fmt.Sprintf("the service returned no stream for id %d", id))
		return
	}
	state := auditStreamDataModel{
		ID:           types.StringValue(fmt.Sprint(stream.ID)),
		StreamID:     types.Int64Value(int64(stream.ID)),
		ConsumerType: types.StringValue(stream.ConsumerType),
		DisplayName:  types.StringValue(stream.DisplayName),
		Status:       types.StringValue(stream.Status),
		StatusReason: auditStreamNullableString(stream.StatusReason),
		CreatedTime:  auditStreamNullableString(stream.CreatedTime),
		UpdatedTime:  auditStreamNullableString(stream.UpdatedTime),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// auditStreamNullableString is null for an empty value.
func auditStreamNullableString(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}
