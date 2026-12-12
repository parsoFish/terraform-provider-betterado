package memberentitlementmanagement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/groupentitlementmembers"
)

const (
	// groupEntitlementMembersPageSize is the page size requested from the service.
	groupEntitlementMembersPageSize = 100
	// groupEntitlementMembersMaxPages bounds the paging loop so a service that
	// never ends a listing cannot hang the read.
	groupEntitlementMembersMaxPages = 1000
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*GroupEntitlementMembersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*GroupEntitlementMembersDataSource)(nil)
)

// GroupEntitlementMembersDataSource is the terraform-plugin-framework
// implementation of betterado_group_entitlement_members: the direct members of
// a group entitlement with their licence data.
type GroupEntitlementMembersDataSource struct {
	client *client.AggregatedClient
}

// NewGroupEntitlementMembersDataSource returns a new datasource.DataSource for betterado_group_entitlement_members.
func NewGroupEntitlementMembersDataSource() datasource.DataSource {
	return &GroupEntitlementMembersDataSource{}
}

// groupEntitlementMembersUserModel is the identity of a member.
type groupEntitlementMembersUserModel struct {
	DisplayName   types.String `tfsdk:"display_name"`
	PrincipalName types.String `tfsdk:"principal_name"`
	MailAddress   types.String `tfsdk:"mail_address"`
	Descriptor    types.String `tfsdk:"descriptor"`
	Origin        types.String `tfsdk:"origin"`
	OriginID      types.String `tfsdk:"origin_id"`
	SubjectKind   types.String `tfsdk:"subject_kind"`
	Domain        types.String `tfsdk:"domain"`
}

// groupEntitlementMembersMemberModel is one member and their licence.
type groupEntitlementMembersMemberModel struct {
	ID                 types.String                      `tfsdk:"id"`
	AccountLicenseType types.String                      `tfsdk:"account_license_type"`
	LicensingSource    types.String                      `tfsdk:"licensing_source"`
	MsdnLicenseType    types.String                      `tfsdk:"msdn_license_type"`
	LicenseDisplayName types.String                      `tfsdk:"license_display_name"`
	AssignmentSource   types.String                      `tfsdk:"assignment_source"`
	Status             types.String                      `tfsdk:"status"`
	StatusMessage      types.String                      `tfsdk:"status_message"`
	DateCreated        types.String                      `tfsdk:"date_created"`
	LastAccessedDate   types.String                      `tfsdk:"last_accessed_date"`
	User               *groupEntitlementMembersUserModel `tfsdk:"user"`
}

// groupEntitlementMembersDataModel is the Terraform state model of the data source.
type groupEntitlementMembersDataModel struct {
	ID      types.String                         `tfsdk:"id"`
	GroupID types.String                         `tfsdk:"group_id"`
	Members []groupEntitlementMembersMemberModel `tfsdk:"members"`
}

func (d *GroupEntitlementMembersDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_group_entitlement_members"
}

func (d *GroupEntitlementMembersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	resp.Schema = schema.Schema{
		Description: "Reads the direct members of a group entitlement with their licence data.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The group_id.",
			},
			"group_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "Id of the group entitlement, as exported by betterado_group_entitlement.",
			},
			"members": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The direct members, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                   str("Id of the member's identity."),
					"account_license_type": str("Account licence type of the member, for example express."),
					"licensing_source":     str("Licensing source of the member, for example account."),
					"msdn_license_type":    str("MSDN licence type of the member, for example none."),
					"license_display_name": str("Display name of the licence, for example Basic."),
					"assignment_source":    str("How the licence was assigned, for example groupRule."),
					"status":               str("Status of the member in the organization, for example active."),
					"status_message":       str("Status message of the member."),
					"date_created":         str("When the member was added to the organization (RFC 3339)."),
					"last_accessed_date":   str("When the member last accessed the organization (RFC 3339)."),
					"user": schema.SingleNestedAttribute{
						Computed:    true,
						Description: "The member's identity.",
						Attributes: map[string]schema.Attribute{
							"display_name":   str("Display name of the member."),
							"principal_name": str("Principal name of the member."),
							"mail_address":   str("Mail address of the member."),
							"descriptor":     str("Subject descriptor of the member."),
							"origin":         str("Origin of the member, for example aad or vsts."),
							"origin_id":      str("Id of the member in its origin."),
							"subject_kind":   str("Subject kind of the member, for example user."),
							"domain":         str("Domain of the member."),
						},
					},
				}},
			},
		},
	}
}

func (d *GroupEntitlementMembersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *GroupEntitlementMembersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model groupEntitlementMembersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	groupID, err := uuid.Parse(model.GroupID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("group_id"), "Invalid group_id", fmt.Sprintf("group_id %q is not a UUID: %s", model.GroupID.ValueString(), err))
		return
	}

	members, err := d.readAll(ctx, groupID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading group entitlement members", fmt.Sprintf("Group entitlement %s: %s", groupID, err))
		return
	}

	model.ID = model.GroupID
	model.Members = groupEntitlementMembersFlatten(members)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readAll follows the continuation token until the service has no further page.
func (d *GroupEntitlementMembersDataSource) readAll(ctx context.Context, groupID uuid.UUID) ([]memberentitlementmanagement.UserEntitlement, error) {
	var (
		all   []memberentitlementmanagement.UserEntitlement
		token *string
	)
	maxResults := groupEntitlementMembersPageSize
	for page := 0; page < groupEntitlementMembersMaxPages; page++ {
		got, err := d.client.GroupEntitlementMembersClient.GetGroupMembers(ctx, groupentitlementmembers.GetGroupMembersArgs{
			GroupId:     &groupID,
			MaxResults:  &maxResults,
			PagingToken: token,
		})
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		if got.Members != nil {
			all = append(all, *got.Members...)
		}
		next := got.ContinuationToken
		if next == nil || *next == "" {
			return all, nil
		}
		if token != nil && *token == *next {
			return nil, fmt.Errorf("the member listing returned the continuation token %q twice", *next)
		}
		token = next
	}
	return nil, fmt.Errorf("the member listing did not end after %d pages", groupEntitlementMembersMaxPages)
}

// groupEntitlementMembersTime renders an API timestamp as RFC 3339, or null when absent.
func groupEntitlementMembersTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// groupEntitlementMembersFlatten maps the API members to the state model.
func groupEntitlementMembersFlatten(in []memberentitlementmanagement.UserEntitlement) []groupEntitlementMembersMemberModel {
	out := make([]groupEntitlementMembersMemberModel, 0, len(in))
	for i := range in {
		m := &in[i]
		item := groupEntitlementMembersMemberModel{
			DateCreated:      groupEntitlementMembersTime(m.DateCreated),
			LastAccessedDate: groupEntitlementMembersTime(m.LastAccessedDate),
		}
		if m.Id != nil {
			item.ID = types.StringValue(m.Id.String())
		}
		if level := m.AccessLevel; level != nil {
			item.AccountLicenseType = types.StringPointerValue(groupEntitlementMembersString(level.AccountLicenseType))
			item.LicensingSource = types.StringPointerValue(groupEntitlementMembersString(level.LicensingSource))
			item.MsdnLicenseType = types.StringPointerValue(groupEntitlementMembersString(level.MsdnLicenseType))
			item.AssignmentSource = types.StringPointerValue(groupEntitlementMembersString(level.AssignmentSource))
			item.Status = types.StringPointerValue(groupEntitlementMembersString(level.Status))
			item.LicenseDisplayName = types.StringPointerValue(level.LicenseDisplayName)
			item.StatusMessage = types.StringPointerValue(level.StatusMessage)
		}
		if u := m.User; u != nil {
			item.User = &groupEntitlementMembersUserModel{
				DisplayName:   types.StringPointerValue(u.DisplayName),
				PrincipalName: types.StringPointerValue(u.PrincipalName),
				MailAddress:   types.StringPointerValue(u.MailAddress),
				Descriptor:    types.StringPointerValue(u.Descriptor),
				Origin:        types.StringPointerValue(u.Origin),
				OriginID:      types.StringPointerValue(u.OriginId),
				SubjectKind:   types.StringPointerValue(u.SubjectKind),
				Domain:        types.StringPointerValue(u.Domain),
			}
		}
		out = append(out, item)
	}
	return out
}

// groupEntitlementMembersString converts an optional string-typed enum.
func groupEntitlementMembersString[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	s := string(*v)
	return &s
}
