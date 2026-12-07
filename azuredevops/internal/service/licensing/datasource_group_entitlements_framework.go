package licensing

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*GroupEntitlementsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*GroupEntitlementsDataSource)(nil)
)

// groupEntitlementsID is the id of the data source: the list is one document
// per organisation.
const groupEntitlementsID = "group_entitlements"

// GroupEntitlementsDataSource is the betterado_group_entitlements data source:
// every group entitlement of the organisation.
type GroupEntitlementsDataSource struct {
	client *client.AggregatedClient
}

// NewGroupEntitlementsDataSource returns the betterado_group_entitlements data source.
func NewGroupEntitlementsDataSource() datasource.DataSource {
	return &GroupEntitlementsDataSource{}
}

// groupEntitlementsProjectModel is one project placement of a group entitlement.
type groupEntitlementsProjectModel struct {
	ProjectID                  types.String   `tfsdk:"project_id"`
	ProjectName                types.String   `tfsdk:"project_name"`
	GroupType                  types.String   `tfsdk:"group_type"`
	GroupDisplayName           types.String   `tfsdk:"group_display_name"`
	TeamIDs                    []types.String `tfsdk:"team_ids"`
	TeamNames                  []types.String `tfsdk:"team_names"`
	AssignmentSource           types.String   `tfsdk:"assignment_source"`
	ProjectPermissionInherited types.String   `tfsdk:"project_permission_inherited"`
}

// groupEntitlementsItemModel is one group entitlement.
type groupEntitlementsItemModel struct {
	ID                   types.String                    `tfsdk:"id"`
	DisplayName          types.String                    `tfsdk:"display_name"`
	OriginID             types.String                    `tfsdk:"origin_id"`
	Origin               types.String                    `tfsdk:"origin"`
	Description          types.String                    `tfsdk:"description"`
	PrincipalName        types.String                    `tfsdk:"principal_name"`
	Descriptor           types.String                    `tfsdk:"descriptor"`
	SubjectKind          types.String                    `tfsdk:"subject_kind"`
	Domain               types.String                    `tfsdk:"domain"`
	MailAddress          types.String                    `tfsdk:"mail_address"`
	IsDeleted            types.Bool                      `tfsdk:"is_deleted"`
	AccountLicenseType   types.String                    `tfsdk:"account_license_type"`
	LicensingSource      types.String                    `tfsdk:"licensing_source"`
	MsdnLicenseType      types.String                    `tfsdk:"msdn_license_type"`
	GitHubLicenseType    types.String                    `tfsdk:"github_license_type"`
	AssignmentSource     types.String                    `tfsdk:"assignment_source"`
	LicenseDisplayName   types.String                    `tfsdk:"license_display_name"`
	LicenseStatus        types.String                    `tfsdk:"license_status"`
	LicenseStatusMessage types.String                    `tfsdk:"license_status_message"`
	Status               types.String                    `tfsdk:"status"`
	LastExecuted         types.String                    `tfsdk:"last_executed"`
	ProjectEntitlements  []groupEntitlementsProjectModel `tfsdk:"project_entitlements"`
}

// groupEntitlementsDataModel is the state of the data source.
type groupEntitlementsDataModel struct {
	ID           types.String                 `tfsdk:"id"`
	Entitlements []groupEntitlementsItemModel `tfsdk:"entitlements"`
}

func (d *GroupEntitlementsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_entitlements"
}

func (d *GroupEntitlementsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	strList := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads every group entitlement of the Azure DevOps organization: the licence rule and project placement applied to each group.",
		Attributes: map[string]schema.Attribute{
			"id": str("A fixed id: the list is one document per organization."),
			"entitlements": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The group entitlements, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                     str("The id (UUID) of the group entitlement."),
					"display_name":           str("The display name of the group."),
					"origin_id":              str("The origin id of the group."),
					"origin":                 str("The origin of the group, for example aad or vsts."),
					"description":            str("The description of the group."),
					"principal_name":         str("The principal name of the group."),
					"descriptor":             str("The descriptor of the group."),
					"subject_kind":           str("The subject kind of the group."),
					"domain":                 str("The identity domain the group belongs to."),
					"mail_address":           str("The mail address of the group."),
					"account_license_type":   str("The account licence type the group rule gives."),
					"licensing_source":       str("The licensing source of the group rule."),
					"msdn_license_type":      str("The MSDN licence type of the group rule."),
					"github_license_type":    str("The GitHub licence type of the group rule."),
					"assignment_source":      str("Whether the licence is assigned directly or by a group rule."),
					"license_display_name":   str("The display name of the licence, for example Basic."),
					"license_status":         str("The status of the licence."),
					"license_status_message": str("The status message of the licence."),
					"status":                 str("The status of the group licensing rule: applyPending, applied, incompatible or unableToApply."),
					"last_executed":          str("The time the group licensing rule last ran, in RFC 3339 format."),
					"is_deleted":             schema.BoolAttribute{Computed: true, Description: "Whether the group has been deleted."},
					"project_entitlements": schema.ListNestedAttribute{
						Computed:    true,
						Description: "Project (and team) placement granted to the members of the group.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"project_id":                   str("The id of the project."),
							"project_name":                 str("The name of the project."),
							"group_type":                   str("The project group the members join."),
							"group_display_name":           str("The display name of the project group."),
							"team_ids":                     strList("The ids of the teams the members are added to."),
							"team_names":                   strList("The names of the teams the members are added to."),
							"assignment_source":            str("Whether the project placement is explicit or comes from a group rule."),
							"project_permission_inherited": str("Whether the permissions in the project are inherited through a group."),
						}},
					},
				}},
			},
		},
	}
}

func (d *GroupEntitlementsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := licensingDataSourceClient(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *GroupEntitlementsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}
	found, err := d.client.MemberEntitleManagementClient.GetGroupEntitlements(d.client.Ctx, memberentitlementmanagement.GetGroupEntitlementsArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading group entitlements", fmt.Sprintf("listing the group entitlements of the organization: %s", err))
		return
	}
	state := groupEntitlementsDataModel{
		ID:           types.StringValue(groupEntitlementsID),
		Entitlements: groupEntitlementsFlatten(found),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// groupEntitlementsFlatten maps the API list to the state list; a nil list is empty.
func groupEntitlementsFlatten(found *[]memberentitlementmanagement.GroupEntitlement) []groupEntitlementsItemModel {
	out := make([]groupEntitlementsItemModel, 0)
	if found == nil {
		return out
	}
	for i := range *found {
		out = append(out, groupEntitlementsFlattenOne(&(*found)[i]))
	}
	return out
}

func groupEntitlementsFlattenOne(ge *memberentitlementmanagement.GroupEntitlement) groupEntitlementsItemModel {
	item := groupEntitlementsItemModel{
		ID:                   types.StringNull(),
		DisplayName:          types.StringNull(),
		OriginID:             types.StringNull(),
		Origin:               types.StringNull(),
		Description:          types.StringNull(),
		PrincipalName:        types.StringNull(),
		Descriptor:           types.StringNull(),
		SubjectKind:          types.StringNull(),
		Domain:               types.StringNull(),
		MailAddress:          types.StringNull(),
		IsDeleted:            types.BoolNull(),
		AccountLicenseType:   types.StringNull(),
		LicensingSource:      types.StringNull(),
		MsdnLicenseType:      types.StringNull(),
		GitHubLicenseType:    types.StringNull(),
		AssignmentSource:     types.StringNull(),
		LicenseDisplayName:   types.StringNull(),
		LicenseStatus:        types.StringNull(),
		LicenseStatusMessage: types.StringNull(),
		Status:               licensingStringOf(ge.Status),
		LastExecuted:         licensingTimeString(ge.LastExecuted),
		ProjectEntitlements:  []groupEntitlementsProjectModel{},
	}
	if ge.Id != nil {
		item.ID = types.StringValue(ge.Id.String())
	}
	if g := ge.Group; g != nil {
		item.DisplayName = types.StringPointerValue(g.DisplayName)
		item.OriginID = types.StringPointerValue(g.OriginId)
		item.Origin = types.StringPointerValue(g.Origin)
		item.Description = types.StringPointerValue(g.Description)
		item.PrincipalName = types.StringPointerValue(g.PrincipalName)
		item.Descriptor = types.StringPointerValue(g.Descriptor)
		item.SubjectKind = types.StringPointerValue(g.SubjectKind)
		item.Domain = types.StringPointerValue(g.Domain)
		item.MailAddress = types.StringPointerValue(g.MailAddress)
		item.IsDeleted = types.BoolPointerValue(g.IsDeleted)
	}
	if lr := ge.LicenseRule; lr != nil {
		item.AccountLicenseType = licensingStringOf(lr.AccountLicenseType)
		item.LicensingSource = licensingStringOf(lr.LicensingSource)
		item.MsdnLicenseType = licensingStringOf(lr.MsdnLicenseType)
		item.GitHubLicenseType = licensingStringOf(lr.GitHubLicenseType)
		item.AssignmentSource = licensingStringOf(lr.AssignmentSource)
		item.LicenseDisplayName = types.StringPointerValue(lr.LicenseDisplayName)
		item.LicenseStatus = licensingStringOf(lr.Status)
		item.LicenseStatusMessage = types.StringPointerValue(lr.StatusMessage)
	}
	if ge.ProjectEntitlements != nil {
		for _, pe := range *ge.ProjectEntitlements {
			item.ProjectEntitlements = append(item.ProjectEntitlements, groupEntitlementsFlattenProject(pe))
		}
	}
	return item
}

func groupEntitlementsFlattenProject(pe memberentitlementmanagement.ProjectEntitlement) groupEntitlementsProjectModel {
	out := groupEntitlementsProjectModel{
		ProjectID:                  types.StringNull(),
		ProjectName:                types.StringNull(),
		GroupType:                  types.StringNull(),
		GroupDisplayName:           types.StringNull(),
		TeamIDs:                    []types.String{},
		TeamNames:                  []types.String{},
		AssignmentSource:           licensingStringOf(pe.AssignmentSource),
		ProjectPermissionInherited: licensingStringOf(pe.ProjectPermissionInherited),
	}
	if pe.ProjectRef != nil {
		if pe.ProjectRef.Id != nil {
			out.ProjectID = types.StringValue(pe.ProjectRef.Id.String())
		}
		out.ProjectName = types.StringPointerValue(pe.ProjectRef.Name)
	}
	if pe.Group != nil {
		out.GroupType = licensingStringOf(pe.Group.GroupType)
		out.GroupDisplayName = types.StringPointerValue(pe.Group.DisplayName)
	}
	if pe.TeamRefs != nil {
		for _, t := range *pe.TeamRefs {
			if t.Id != nil {
				out.TeamIDs = append(out.TeamIDs, types.StringValue(t.Id.String()))
			}
			if t.Name != nil {
				out.TeamNames = append(out.TeamNames, types.StringValue(*t.Name))
			}
		}
	}
	return out
}
