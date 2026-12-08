package memberentitlementmanagement

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = (*groupEntitlementDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*groupEntitlementDataSource)(nil)
)

// groupEntitlementDataSource implements the betterado_group_entitlement data source.
type groupEntitlementDataSource struct {
	client *client.AggregatedClient
}

// NewGroupEntitlementDataSource returns the betterado_group_entitlement data source.
func NewGroupEntitlementDataSource() datasource.DataSource {
	return &groupEntitlementDataSource{}
}

// groupEntitlementDataModel is the state of the data source: the id to look up
// and everything the service reports about the entitlement.
type groupEntitlementDataModel struct {
	ID                   types.String `tfsdk:"id"`
	DisplayName          types.String `tfsdk:"display_name"`
	OriginID             types.String `tfsdk:"origin_id"`
	Origin               types.String `tfsdk:"origin"`
	Description          types.String `tfsdk:"description"`
	AccountLicenseType   types.String `tfsdk:"account_license_type"`
	LicensingSource      types.String `tfsdk:"licensing_source"`
	MsdnLicenseType      types.String `tfsdk:"msdn_license_type"`
	ProjectEntitlements  types.Set    `tfsdk:"project_entitlements"`
	PrincipalName        types.String `tfsdk:"principal_name"`
	Descriptor           types.String `tfsdk:"descriptor"`
	SubjectKind          types.String `tfsdk:"subject_kind"`
	Domain               types.String `tfsdk:"domain"`
	MailAddress          types.String `tfsdk:"mail_address"`
	IsDeleted            types.Bool   `tfsdk:"is_deleted"`
	AssignmentSource     types.String `tfsdk:"assignment_source"`
	LicenseDisplayName   types.String `tfsdk:"license_display_name"`
	LicenseStatus        types.String `tfsdk:"license_status"`
	LicenseStatusMessage types.String `tfsdk:"license_status_message"`
	Status               types.String `tfsdk:"status"`
	LastExecuted         types.String `tfsdk:"last_executed"`
}

func (d *groupEntitlementDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_entitlement"
}

func (d *groupEntitlementDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	teamSet := func(desc string) schema.SetAttribute {
		return schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads a group entitlement (the licence rule and project membership applied to a group) of an Azure DevOps organization by its id.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The id (UUID) of the group entitlement; for a group created by `betterado_group_entitlement` it is the id of that resource.",
			},
			"display_name":           computed("The display name of the group."),
			"origin_id":              computed("The origin ID of the group."),
			"origin":                 computed("The origin of the group, e.g. 'aad' or 'vsts'."),
			"description":            computed("The description of the group."),
			"account_license_type":   computed("The account license type of the group."),
			"licensing_source":       computed("The licensing source of the group."),
			"msdn_license_type":      computed("The MSDN license type."),
			"principal_name":         computed("The principal name of the group."),
			"descriptor":             computed("The descriptor of the group."),
			"subject_kind":           computed("The subject kind of the group."),
			"domain":                 computed("The identity domain the group belongs to."),
			"mail_address":           computed("The mail address of the group."),
			"assignment_source":      computed("Whether the licence is assigned directly or by a group rule."),
			"license_display_name":   computed("The display name of the licence, for example 'Basic'."),
			"license_status":         computed("The status of the licence."),
			"license_status_message": computed("The status message of the licence."),
			"status":                 computed("The status of the group licensing rule: applyPending, applied, incompatible or unableToApply."),
			"last_executed":          computed("The time the group licensing rule last ran, in RFC 3339 format."),
			"is_deleted":             schema.BoolAttribute{Computed: true, Description: "Whether the group has been deleted."},
			"project_entitlements": schema.SetNestedAttribute{
				Computed:    true,
				Description: "Project (and team) membership granted to the members of the group.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"project_id":                   computed("The ID of the project."),
					"project_name":                 computed("The name of the project."),
					"group_type":                   computed("The project group the members join."),
					"group_display_name":           computed("The display name of the project group."),
					"team_ids":                     teamSet("The IDs of the teams the members are added to."),
					"team_names":                   teamSet("The names of the teams the members are added to."),
					"assignment_source":            computed("Whether the project membership is explicit or comes from a group rule."),
					"project_permission_inherited": computed("Whether the permissions in the project are inherited through a group."),
				}},
			},
		},
	}
}

func (d *groupEntitlementDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *groupEntitlementDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg groupEntitlementDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	id, err := uuid.Parse(cfg.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid group entitlement ID", fmt.Sprintf("%q is not a UUID: %v", cfg.ID.ValueString(), err))
		return
	}

	ge, err := d.client.MemberEntitleManagementClient.GetGroupEntitlement(d.client.Ctx,
		memberentitlementmanagement.GetGroupEntitlementArgs{GroupId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Group entitlement not found", fmt.Sprintf("No group entitlement with id %s exists.", id))
			return
		}
		resp.Diagnostics.AddError("Error reading group entitlement", err.Error())
		return
	}
	if ge == nil || ge.Id == nil {
		resp.Diagnostics.AddError("Group entitlement not found", fmt.Sprintf("No group entitlement with id %s exists.", id))
		return
	}

	// Reuse the resource flatten on a fully-null model, then copy the read-only part.
	model := groupEntitlementImportModel(id.String())
	resp.Diagnostics.Append(flattenGroupEntitlementFramework(&model, ge)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := groupEntitlementDataModel{
		ID:                   types.StringValue(id.String()),
		DisplayName:          model.DisplayName,
		OriginID:             model.OriginID,
		Origin:               model.Origin,
		Description:          model.Description,
		AccountLicenseType:   model.AccountLicenseType,
		LicensingSource:      model.LicensingSource,
		MsdnLicenseType:      model.MsdnLicenseType,
		ProjectEntitlements:  model.ProjectEntitlements,
		PrincipalName:        model.PrincipalName,
		Descriptor:           model.Descriptor,
		SubjectKind:          model.SubjectKind,
		Domain:               model.Domain,
		MailAddress:          model.MailAddress,
		IsDeleted:            model.IsDeleted,
		AssignmentSource:     model.AssignmentSource,
		LicenseDisplayName:   model.LicenseDisplayName,
		LicenseStatus:        model.LicenseStatus,
		LicenseStatusMessage: model.LicenseStatusMessage,
		Status:               model.Status,
		LastExecuted:         model.LastExecuted,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
