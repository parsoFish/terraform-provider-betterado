package memberentitlementmanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// entitlementReadsMaxPages bounds the pages one search follows, so a service
// that never ends the paging cannot hold a plan forever.
const entitlementReadsMaxPages = 1000

// entitlementReadsSearchFunc reads one page of an entitlement search.
type entitlementReadsSearchFunc func(context.Context, entitlementreads.SearchEntitlementsArgs) (*entitlementreads.EntitlementPage, error)

// entitlementReadsSearchAll follows the continuation tokens of a search and
// returns every row, with the total the service reported on the first page. A
// token the service repeats, or more than entitlementReadsMaxPages pages, is an error.
func entitlementReadsSearchAll(ctx context.Context, search entitlementReadsSearchFunc, args entitlementreads.SearchEntitlementsArgs) ([]entitlementreads.Entitlement, *int, error) {
	rows := make([]entitlementreads.Entitlement, 0)
	var total *int
	seen := map[string]bool{}
	for page := 0; page < entitlementReadsMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		got, err := search(ctx, args)
		if err != nil {
			return nil, nil, err
		}
		if got == nil {
			return nil, nil, fmt.Errorf("the service sent no page")
		}
		if page == 0 {
			total = got.TotalCount
		}
		rows = append(rows, got.Rows()...)

		if got.ContinuationToken == nil || *got.ContinuationToken == "" {
			return rows, total, nil
		}
		token := *got.ContinuationToken
		if seen[token] {
			return nil, nil, fmt.Errorf("the service repeated the continuation token %q", token)
		}
		seen[token] = true
		args.ContinuationToken = &token
	}
	return nil, nil, fmt.Errorf("the search has more than %d pages", entitlementReadsMaxPages)
}

// entitlementReadsStringPointer returns the value of a configured string, nil when null or unknown.
func entitlementReadsStringPointer(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return v.ValueStringPointer()
}

// entitlementReadsMemberModel is the user or service principal an entitlement belongs to.
type entitlementReadsMemberModel struct {
	Descriptor        types.String `tfsdk:"descriptor"`
	DirectoryAlias    types.String `tfsdk:"directory_alias"`
	DisplayName       types.String `tfsdk:"display_name"`
	Domain            types.String `tfsdk:"domain"`
	IsDeletedInOrigin types.Bool   `tfsdk:"is_deleted_in_origin"`
	MailAddress       types.String `tfsdk:"mail_address"`
	MetaType          types.String `tfsdk:"meta_type"`
	Origin            types.String `tfsdk:"origin"`
	OriginID          types.String `tfsdk:"origin_id"`
	PrincipalName     types.String `tfsdk:"principal_name"`
	SubjectKind       types.String `tfsdk:"subject_kind"`
}

type entitlementReadsExtensionModel struct {
	AssignmentSource types.String `tfsdk:"assignment_source"`
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Source           types.String `tfsdk:"source"`
}

type entitlementReadsGroupAssignmentModel struct {
	ID                 types.String                      `tfsdk:"id"`
	GroupDescriptor    types.String                      `tfsdk:"group_descriptor"`
	GroupDisplayName   types.String                      `tfsdk:"group_display_name"`
	LicenseRule        *entitlementReadsAccessLevelModel `tfsdk:"license_rule"`
	GroupSubjectKind   types.String                      `tfsdk:"group_subject_kind"`
	GroupPrincipalName types.String                      `tfsdk:"group_principal_name"`
}

type entitlementReadsProjectEntitlementModel struct {
	AssignmentSource           types.String               `tfsdk:"assignment_source"`
	GroupDisplayName           types.String               `tfsdk:"group_display_name"`
	GroupType                  types.String               `tfsdk:"group_type"`
	ProjectID                  types.String               `tfsdk:"project_id"`
	ProjectName                types.String               `tfsdk:"project_name"`
	ProjectPermissionInherited types.String               `tfsdk:"project_permission_inherited"`
	TeamRefs                   []entitlementReadsRefModel `tfsdk:"team_refs"`
}

// entitlementReadsEntitlementModel is one row of an entitlement search.
type entitlementReadsEntitlementModel struct {
	ID                  types.String                              `tfsdk:"id"`
	DateCreated         types.String                              `tfsdk:"date_created"`
	LastAccessedDate    types.String                              `tfsdk:"last_accessed_date"`
	AccessLevel         *entitlementReadsAccessLevelModel         `tfsdk:"access_level"`
	Member              *entitlementReadsMemberModel              `tfsdk:"member"`
	Extensions          []entitlementReadsExtensionModel          `tfsdk:"extensions"`
	GroupAssignments    []entitlementReadsGroupAssignmentModel    `tfsdk:"group_assignments"`
	ProjectEntitlements []entitlementReadsProjectEntitlementModel `tfsdk:"project_entitlements"`
}

// entitlementReadsSearchInputs are the optional query attributes both searches share.
func entitlementReadsSearchInputs(selectDescription string) map[string]schema.Attribute {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	return map[string]schema.Attribute{
		"filter": schema.StringAttribute{
			Optional:    true,
			Description: "Filter expression, for example \"licenseId eq 'Account-Express'\" or \"name eq 'Fabrikam'\". The service rejects an expression it does not know.",
			Validators:  nonEmpty,
		},
		"order_by": schema.StringAttribute{
			Optional:    true,
			Description: "Property and direction to sort on, for example \"name desc\".",
			Validators:  nonEmpty,
		},
		"select": schema.StringAttribute{
			Optional:    true,
			Description: selectDescription,
			Validators:  nonEmpty,
		},
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "Fixed identifier of the search.",
		},
		"total_count": schema.Int64Attribute{
			Computed:    true,
			Description: "Number of entitlements the search matched, as the service reports it.",
		},
	}
}

// entitlementReadsEntitlementAttributes is the nested schema of one entitlement.
func entitlementReadsEntitlementAttributes() map[string]schema.Attribute {
	str := func(description string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	return map[string]schema.Attribute{
		"id":                 str("Id of the entitlement (the id of the user)."),
		"date_created":       str("When the entitlement was created, as the service sends it."),
		"last_accessed_date": str("When the member last used the organisation, as the service sends it; 0001-01-01T00:00:00Z means never."),
		"access_level": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The licence the member holds.",
			Attributes:  entitlementReadsAccessLevelAttributes(),
		},
		"member": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The user or service principal the entitlement belongs to.",
			Attributes: map[string]schema.Attribute{
				"descriptor":           str("Descriptor of the member."),
				"directory_alias":      str("Directory alias of the member."),
				"display_name":         str("Display name of the member."),
				"domain":               str("Domain of the member, for example the tenant id."),
				"is_deleted_in_origin": schema.BoolAttribute{Computed: true, Description: "Whether the member was deleted in its origin directory."},
				"mail_address":         str("Mail address of the member."),
				"meta_type":            str("Meta type of the member."),
				"origin":               str("Origin directory of the member, for example aad or msa."),
				"origin_id":            str("Id of the member in its origin directory."),
				"principal_name":       str("Principal name of the member."),
				"subject_kind":         str("Kind of the member, for example user."),
			},
		},
		"extensions": schema.ListNestedAttribute{
			Computed:    true,
			Description: "Extensions assigned to the member; populated only when select includes extensions.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"assignment_source": str("How the extension was assigned."),
				"id":                str("Id of the extension."),
				"name":              str("Name of the extension."),
				"source":            str("Where the extension licence comes from."),
			}},
		},
		"group_assignments": schema.ListNestedAttribute{
			Computed:    true,
			Description: "Group entitlements the member's licence comes from; populated only when select includes groupRules.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"id":                   str("Id of the group entitlement."),
				"group_descriptor":     str("Descriptor of the group."),
				"group_display_name":   str("Display name of the group."),
				"group_principal_name": str("Principal name of the group."),
				"group_subject_kind":   str("Kind of the group, for example group."),
				"license_rule": schema.SingleNestedAttribute{
					Computed:    true,
					Description: "The licence the group entitlement grants.",
					Attributes:  entitlementReadsAccessLevelAttributes(),
				},
			}},
		},
		"project_entitlements": schema.ListNestedAttribute{
			Computed:    true,
			Description: "Projects the member belongs to; populated only when select includes projects.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"assignment_source":            str("How the member was put in the project."),
				"group_display_name":           str("Display name of the project group the member is in."),
				"group_type":                   str("Type of the project group, for example projectContributor."),
				"project_id":                   str("Id of the project."),
				"project_name":                 str("Name of the project."),
				"project_permission_inherited": str("Whether the project permission is inherited, for example notSet or inherited."),
				"team_refs": schema.ListNestedAttribute{
					Computed:     true,
					Description:  "Teams of the project the member is in.",
					NestedObject: schema.NestedAttributeObject{Attributes: entitlementReadsRefAttributes("team")},
				},
			}},
		},
	}
}

// entitlementReadsFlattenEntitlements maps search rows to their model; a row's
// absent lists are empty (never null).
func entitlementReadsFlattenEntitlements(rows []entitlementreads.Entitlement) []entitlementReadsEntitlementModel {
	out := make([]entitlementReadsEntitlementModel, 0, len(rows))
	for _, row := range rows {
		item := entitlementReadsEntitlementModel{
			ID:                  types.StringPointerValue(row.Id),
			DateCreated:         types.StringPointerValue(row.DateCreated),
			LastAccessedDate:    types.StringPointerValue(row.LastAccessedDate),
			AccessLevel:         entitlementReadsFlattenAccessLevel(row.AccessLevel),
			Extensions:          make([]entitlementReadsExtensionModel, 0),
			GroupAssignments:    make([]entitlementReadsGroupAssignmentModel, 0),
			ProjectEntitlements: make([]entitlementReadsProjectEntitlementModel, 0),
		}
		if m := row.Subject(); m != nil {
			item.Member = &entitlementReadsMemberModel{
				Descriptor:        types.StringPointerValue(m.Descriptor),
				DirectoryAlias:    types.StringPointerValue(m.DirectoryAlias),
				DisplayName:       types.StringPointerValue(m.DisplayName),
				Domain:            types.StringPointerValue(m.Domain),
				IsDeletedInOrigin: types.BoolPointerValue(m.IsDeletedInOrigin),
				MailAddress:       types.StringPointerValue(m.MailAddress),
				MetaType:          types.StringPointerValue(m.MetaType),
				Origin:            types.StringPointerValue(m.Origin),
				OriginID:          types.StringPointerValue(m.OriginId),
				PrincipalName:     types.StringPointerValue(m.PrincipalName),
				SubjectKind:       types.StringPointerValue(m.SubjectKind),
			}
		}
		if row.Extensions != nil {
			for _, e := range *row.Extensions {
				item.Extensions = append(item.Extensions, entitlementReadsExtensionModel{
					AssignmentSource: types.StringPointerValue(e.AssignmentSource),
					ID:               types.StringPointerValue(e.Id),
					Name:             types.StringPointerValue(e.Name),
					Source:           types.StringPointerValue(e.Source),
				})
			}
		}
		if row.GroupAssignments != nil {
			for _, g := range *row.GroupAssignments {
				assignment := entitlementReadsGroupAssignmentModel{
					ID:                 types.StringPointerValue(g.Id),
					GroupDescriptor:    types.StringNull(),
					GroupDisplayName:   types.StringNull(),
					GroupPrincipalName: types.StringNull(),
					GroupSubjectKind:   types.StringNull(),
					LicenseRule:        entitlementReadsFlattenAccessLevel(g.LicenseRule),
				}
				if g.Group != nil {
					assignment.GroupDescriptor = types.StringPointerValue(g.Group.Descriptor)
					assignment.GroupDisplayName = types.StringPointerValue(g.Group.DisplayName)
					assignment.GroupPrincipalName = types.StringPointerValue(g.Group.PrincipalName)
					assignment.GroupSubjectKind = types.StringPointerValue(g.Group.SubjectKind)
				}
				item.GroupAssignments = append(item.GroupAssignments, assignment)
			}
		}
		if row.ProjectEntitlements != nil {
			for _, p := range *row.ProjectEntitlements {
				project := entitlementReadsProjectEntitlementModel{
					AssignmentSource:           types.StringPointerValue(p.AssignmentSource),
					GroupDisplayName:           types.StringNull(),
					GroupType:                  types.StringNull(),
					ProjectID:                  types.StringNull(),
					ProjectName:                types.StringNull(),
					ProjectPermissionInherited: types.StringPointerValue(p.ProjectPermissionInherited),
					TeamRefs:                   entitlementReadsFlattenRefs(p.TeamRefs),
				}
				if p.Group != nil {
					project.GroupDisplayName = types.StringPointerValue(p.Group.DisplayName)
					project.GroupType = types.StringPointerValue(p.Group.GroupType)
				}
				if p.ProjectRef != nil {
					project.ProjectID = types.StringPointerValue(p.ProjectRef.Id)
					project.ProjectName = types.StringPointerValue(p.ProjectRef.Name)
				}
				item.ProjectEntitlements = append(item.ProjectEntitlements, project)
			}
		}
		out = append(out, item)
	}
	return out
}

// entitlementReadsTotal maps the reported total to a Terraform number, null when absent.
func entitlementReadsTotal(total *int) types.Int64 {
	if total == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*total))
}
