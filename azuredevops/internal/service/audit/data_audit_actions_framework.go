package audit

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/audit"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*AuditActionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AuditActionsDataSource)(nil)
)

// NewAuditActionsDataSource is the constructor for the framework provider.
func NewAuditActionsDataSource() datasource.DataSource {
	return &AuditActionsDataSource{}
}

// AuditActionsDataSource is the terraform-plugin-framework implementation of
// the betterado_audit_actions data source: the catalog of actions the audit log
// records, optionally narrowed to one area of Azure DevOps.
type AuditActionsDataSource struct {
	client *client.AggregatedClient
}

type auditActionsDataModel struct {
	ID       types.String       `tfsdk:"id"`
	AreaName types.String       `tfsdk:"area_name"`
	Actions  []auditActionEntry `tfsdk:"actions"`
}

type auditActionEntry struct {
	ActionID types.String `tfsdk:"action_id"`
	Area     types.String `tfsdk:"area"`
	Category types.String `tfsdk:"category"`
}

func (d *AuditActionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_audit_actions"
}

func (d *AuditActionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the actions the audit log of the organisation records, for example to check an action id before it is used in an audit filter or a notification rule. The catalog is the same for every organisation.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The request the catalog was read with: the organisation's audit actions URL, with the area filter when one is set.",
			},
			"area_name": schema.StringAttribute{
				Optional:    true,
				Description: "Narrows the catalog to the actions of one area of Azure DevOps, for example `Git` or `Project` (not case sensitive). The service rejects an area it has no actions for. Omit it to list every action.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"actions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The actions, ordered by `action_id`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"action_id": schema.StringAttribute{Computed: true, Description: "The action id of the audit event, such as `Git.RepositoryCreated`."},
						"area":      schema.StringAttribute{Computed: true, Description: "The area of Azure DevOps the action belongs to, such as `Git`."},
						"category":  schema.StringAttribute{Computed: true, Description: "The kind of action: `create`, `modify`, `remove`, `access`, `execute` or `unknown`."},
					},
				},
			},
		},
	}
}

func (d *AuditActionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *AuditActionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.AuditActionsClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	var config auditActionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := audit.GetActionsArgs{}
	id := d.client.OrganizationURL + "/_apis/audit/actions"
	if !config.AreaName.IsNull() && !config.AreaName.IsUnknown() {
		area := config.AreaName.ValueString()
		args.AreaName = &area
		id += "?areaName=" + area
	}

	found, err := d.client.AuditActionsClient.GetActions(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading audit actions", err.Error())
		return
	}

	actions := make([]auditActionEntry, 0)
	if found != nil {
		for _, a := range *found {
			actions = append(actions, auditActionEntry{
				ActionID: types.StringValue(auditActionsString(a.ActionId)),
				Area:     types.StringValue(auditActionsString(a.Area)),
				Category: types.StringValue(auditActionsCategory(a.Category)),
			})
		}
	}
	sort.SliceStable(actions, func(i, j int) bool { return actions[i].ActionID.ValueString() < actions[j].ActionID.ValueString() })

	state := auditActionsDataModel{ID: types.StringValue(id), AreaName: config.AreaName, Actions: actions}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func auditActionsString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func auditActionsCategory(c *audit.AuditActionCategory) string {
	if c == nil {
		return ""
	}
	return string(*c)
}
