package security

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/permissionsreport"
)

var (
	_ datasource.DataSource              = &permissionsReportsDataSource{}
	_ datasource.DataSourceWithConfigure = &permissionsReportsDataSource{}

	permissionsReportStatuses = []string{"created", "inProgress", "completedWithErrors", "completedSuccessfully", "deleted"}
)

// permissionsReportsDataSource is the terraform-plugin-framework data source
// for betterado_permissions_reports: the organisation's permissions reports.
type permissionsReportsDataSource struct {
	client *client.AggregatedClient
}

// NewPermissionsReportsDataSource returns a new framework data source for
// betterado_permissions_reports.
func NewPermissionsReportsDataSource() datasource.DataSource {
	return &permissionsReportsDataSource{}
}

type permissionsReportsDataModel struct {
	ID       types.String `tfsdk:"id"`
	ReportID types.String `tfsdk:"report_id"`
	Status   types.String `tfsdk:"status"`
	Reports  types.List   `tfsdk:"reports"`
}

type permissionsReportEntryModel struct {
	ID                    types.String `tfsdk:"id"`
	ReportName            types.String `tfsdk:"report_name"`
	Status                types.String `tfsdk:"status"`
	StatusLastUpdatedTime types.String `tfsdk:"status_last_updated_time"`
	RequestedTime         types.String `tfsdk:"requested_time"`
	Requestor             types.String `tfsdk:"requestor"`
	ReportCreationError   types.String `tfsdk:"error"`
}

var permissionsReportEntryAttrTypes = map[string]attr.Type{
	"id":                       types.StringType,
	"report_name":              types.StringType,
	"status":                   types.StringType,
	"status_last_updated_time": types.StringType,
	"requested_time":           types.StringType,
	"requestor":                types.StringType,
	"error":                    types.StringType,
}

func (d *permissionsReportsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permissions_reports"
}

func (d *permissionsReportsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the permissions reports of the organisation (the reports an organisation administrator requested in the permissions report feature), all of them or one by id. Creating and downloading a report are not covered.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The report id when `report_id` is set, otherwise `permissions-reports`.",
			},
			"report_id": schema.StringAttribute{
				Optional:    true,
				Description: "Read only the report with this id. An unknown id is an error.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Description: "Return only reports in this status: `created`, `inProgress`, `completedWithErrors`, `completedSuccessfully` or `deleted`.",
				Validators: []validator.String{
					stringvalidator.OneOf(permissionsReportStatuses...),
				},
			},
			"reports": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The reports, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                       computedString("The report id."),
						"report_name":              computedString("The name of the report, which typically includes the requestor's display name."),
						"status":                   computedString("The report status: `created`, `inProgress`, `completedWithErrors`, `completedSuccessfully` or `deleted`."),
						"status_last_updated_time": computedString("When the status last changed (ISO 8601)."),
						"requested_time":           computedString("When the report was requested (ISO 8601)."),
						"requestor":                computedString("The user who requested the report."),
						"error":                    computedString("The error when the report creation failed, empty otherwise."),
					},
				},
			},
		},
	}
}

func (d *permissionsReportsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *permissionsReportsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.PermissionsReportClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_permissions_reports Read: provider client not configured")
		return
	}
	var model permissionsReportsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var reports []permissionsreport.Report
	model.ID = types.StringValue("permissions-reports")
	if !model.ReportID.IsNull() {
		id, err := uuid.Parse(model.ReportID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid report_id", err.Error())
			return
		}
		report, err := d.client.PermissionsReportClient.GetPermissionsReport(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading permissions report %s: %s", id, err))
			return
		}
		reports = []permissionsreport.Report{*report}
		model.ID = types.StringValue(id.String())
	} else {
		listed, err := d.client.PermissionsReportClient.ListPermissionsReports(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing permissions reports: %s", err))
			return
		}
		reports = listed
	}

	entries := make([]permissionsReportEntryModel, 0, len(reports))
	for _, rep := range reports {
		status := permissionsReportString(rep.ReportStatus)
		if !model.Status.IsNull() && status != model.Status.ValueString() {
			continue
		}
		id := ""
		if rep.ID != nil {
			id = rep.ID.String()
		}
		entries = append(entries, permissionsReportEntryModel{
			ID:                    types.StringValue(id),
			ReportName:            types.StringValue(permissionsReportString(rep.ReportName)),
			Status:                types.StringValue(status),
			StatusLastUpdatedTime: types.StringValue(permissionsReportString(rep.ReportStatusLastUpdatedTime)),
			RequestedTime:         types.StringValue(permissionsReportString(rep.RequestedTime)),
			Requestor:             types.StringValue(permissionsReportString(rep.Requestor)),
			ReportCreationError:   types.StringValue(permissionsReportString(rep.Error)),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: permissionsReportEntryAttrTypes}, entries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Reports = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func permissionsReportString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
