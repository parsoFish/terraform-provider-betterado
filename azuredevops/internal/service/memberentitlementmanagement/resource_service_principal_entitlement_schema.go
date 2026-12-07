package memberentitlementmanagement

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
)

var servicePrincipalEntitlementUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func servicePrincipalEntitlementUUIDValidator() validator.String {
	return stringvalidator.RegexMatches(servicePrincipalEntitlementUUIDPattern, "must be a UUID")
}

// servicePrincipalEntitlementAccountLicenseTypes are the values converter.AccountLicenseType accepts.
func servicePrincipalEntitlementAccountLicenseTypes() []string {
	v := licensing.AccountLicenseTypeValues
	return []string{
		string(v.None), string(v.EarlyAdopter), string(v.Express), "basic",
		string(v.Professional), string(v.Advanced), string(v.Stakeholder),
	}
}

// servicePrincipalEntitlementLicensingSources are the values converter.AccountLicensingSource accepts.
func servicePrincipalEntitlementLicensingSources() []string {
	v := licensing.LicensingSourceValues
	return []string{
		string(v.None), string(v.Account), string(v.Msdn), string(v.Profile), string(v.Auto), string(v.Trial),
	}
}

// ── msdn_license_type needs licensing_source = msdn ───────────────────────────

type servicePrincipalEntitlementMsdnSourceValidator struct{}

func (servicePrincipalEntitlementMsdnSourceValidator) Description(_ context.Context) string {
	return "msdn_license_type other than none requires licensing_source to be msdn"
}

func (v servicePrincipalEntitlementMsdnSourceValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (servicePrincipalEntitlementMsdnSourceValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !servicePrincipalEntitlementIsKnown(req.ConfigValue) ||
		strings.EqualFold(req.ConfigValue.ValueString(), string(licensing.MsdnLicenseTypeValues.None)) {
		return
	}
	var source types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("licensing_source"), &source)...)
	if resp.Diagnostics.HasError() || source.IsUnknown() {
		return
	}
	// An unset licensing_source defaults to account.
	effective := string(licensing.LicensingSourceValues.Account)
	if !source.IsNull() {
		effective = source.ValueString()
	}
	if !strings.EqualFold(effective, string(licensing.LicensingSourceValues.Msdn)) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid msdn_license_type",
			"msdn_license_type can only be set to a value other than \"none\" when licensing_source is \"msdn\".")
	}
}

// ── project_entitlements: a removed project replaces the resource ─────────────

type servicePrincipalEntitlementProjectsReplace struct{}

func (servicePrincipalEntitlementProjectsReplace) Description(_ context.Context) string {
	return "forces replacement when a project is removed from the list"
}

func (m servicePrincipalEntitlementProjectsReplace) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

// The service has no documented operation that removes one project placement
// from an entitlement, so dropping a project recreates the entitlement.
func (servicePrincipalEntitlementProjectsReplace) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !servicePrincipalEntitlementIsKnown(req.StateValue) || !servicePrincipalEntitlementIsKnown(req.PlanValue) {
		return
	}
	var state, plan []servicePrincipalEntitlementProjectModel
	resp.Diagnostics.Append(req.StateValue.ElementsAs(ctx, &state, false)...)
	resp.Diagnostics.Append(req.PlanValue.ElementsAs(ctx, &plan, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned := map[string]bool{}
	for _, p := range plan {
		planned[strings.ToLower(p.ProjectID.ValueString())] = true
	}
	for _, s := range state {
		if !planned[strings.ToLower(s.ProjectID.ValueString())] {
			resp.RequiresReplace = true
			return
		}
	}
}

// ── Resource schema ───────────────────────────────────────────────────────────

func servicePrincipalEntitlementResourceSchema() schema.Schema {
	computedString := func(desc string, stable bool) schema.StringAttribute {
		a := schema.StringAttribute{Computed: true, Description: desc}
		if stable {
			a.PlanModifiers = []planmodifier.String{speStateForUnknown()}
		}
		return a
	}

	return schema.Schema{
		Description: "Manages a service principal entitlement within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{speStateForUnknown()},
			},
			"origin_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{speRequiresReplace()},
				Description:   "The AAD object ID of the service principal.",
			},
			"origin": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{speRequiresReplace(), speStateForUnknown()},
				Description:   "The origin of the service principal, e.g. 'aad'.",
			},
			"account_license_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  geStringDefault(string(licensing.AccountLicenseTypeValues.Express)),
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(servicePrincipalEntitlementAccountLicenseTypes()...),
				},
				Description: "The account license type: `none`, `earlyAdopter`, `express` (alias `basic`), `professional`, `advanced` or `stakeholder`, in any letter case. Defaults to 'express'.",
			},
			"licensing_source": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  geStringDefault(string(licensing.LicensingSourceValues.Account)),
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(servicePrincipalEntitlementLicensingSources()...),
				},
				Description: "The licensing source: `none`, `account`, `msdn`, `profile`, `auto` or `trial`, in any letter case. Defaults to 'account'.",
			},
			"msdn_license_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(servicePrincipalEntitlementMsdnLicenseTypes()...),
					servicePrincipalEntitlementMsdnSourceValidator{},
				},
				Description: "The MSDN licence type, used with `licensing_source = \"msdn\"`: `none`, `eligible`, `professional`, `platforms`, `testProfessional`, `premium`, `ultimate` or `enterprise`.",
			},
			"display_name":           computedString("The display name of the service principal.", true),
			"descriptor":             computedString("The descriptor of the service principal.", true),
			"principal_name":         computedString("The principal name of the service principal.", true),
			"subject_kind":           computedString("The graph subject kind, `servicePrincipal`.", true),
			"domain":                 computedString("The identity domain (the tenant) of the service principal.", true),
			"mail_address":           computedString("The mail address of the service principal.", true),
			"directory_alias":        computedString("The directory alias of the service principal.", true),
			"meta_type":              computedString("The meta type of the service principal in its origin.", true),
			"application_id":         computedString("The application (client) ID of the service principal.", true),
			"date_created":           computedString("When the service principal was added to the organization, in RFC 3339 format.", true),
			"last_accessed_date":     computedString("When the service principal last accessed the organization, in RFC 3339 format.", false),
			"assignment_source":      computedString("Whether the licence is assigned directly or by a group rule: `none`, `unknown` or `groupRule`.", false),
			"license_display_name":   computedString("The display name of the licence, for example `Basic`.", false),
			"license_status":         computedString("The status of the account user, for example `active` or `pending`.", false),
			"license_status_message": computedString("The status message of the licence.", false),
			"github_license_type":    computedString("The GitHub licence type of the service principal: `none` or `enterprise`.", false),
			"is_deleted_in_origin": schema.BoolAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
				Description:   "Whether the service principal was deleted in its origin directory.",
			},
			"group_assignments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The group entitlements that grant this service principal its licence.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true, Description: "The ID of the group entitlement."},
						"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the group."},
						"origin":       schema.StringAttribute{Computed: true, Description: "The origin of the group."},
						"origin_id":    schema.StringAttribute{Computed: true, Description: "The origin ID of the group."},
						"descriptor":   schema.StringAttribute{Computed: true, Description: "The descriptor of the group."},
						"status":       schema.StringAttribute{Computed: true, Description: "The status of the group licensing rule."},
					},
				},
			},
			"project_entitlements": schema.ListNestedAttribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.List{servicePrincipalEntitlementProjectsReplace{}},
				Description: "The projects and project groups the service principal is placed in. Only the projects listed are managed; " +
					"removing a project from the list recreates the entitlement.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"project_id": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{servicePrincipalEntitlementUUIDValidator()},
							Description: "The ID of the project.",
						},
						"project_name": schema.StringAttribute{Computed: true, Description: "The name of the project."},
						"group_type": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf(servicePrincipalEntitlementGroupTypes()...)},
							Description: "The project group the service principal joins: `projectStakeholder`, `projectReader`, `projectContributor`, `projectAdministrator` or `custom`.",
						},
						"group_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the project group."},
						"team_ids": schema.SetAttribute{
							Optional:    true,
							Computed:    true,
							ElementType: types.StringType,
							Validators: []validator.Set{
								setvalidator.ValueStringsAre(servicePrincipalEntitlementUUIDValidator()),
							},
							Description: "The IDs of the teams in the project the service principal joins.",
						},
						"team_names":                   schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The names of the teams the service principal is in."},
						"assignment_source":            schema.StringAttribute{Computed: true, Description: "Whether the project membership is explicit or comes from a group rule."},
						"project_permission_inherited": schema.StringAttribute{Computed: true, Description: "Whether permissions in the project are inherited through a group: `notSet`, `notInherited` or `inherited`."},
					},
				},
			},
		},
	}
}

// ── Data source schema ────────────────────────────────────────────────────────

func servicePrincipalEntitlementDataSourceSchema() dsschema.Schema {
	computed := func(desc string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, Description: desc}
	}
	return dsschema.Schema{
		Description: "Reads a service principal entitlement of the organization by its ID.",
		Attributes: map[string]dsschema.Attribute{
			"id": dsschema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{servicePrincipalEntitlementUUIDValidator()},
				Description: "The ID of the service principal entitlement.",
			},
			"origin_id":              computed("The AAD object ID of the service principal."),
			"origin":                 computed("The origin of the service principal, e.g. 'aad'."),
			"account_license_type":   computed("The account license type."),
			"licensing_source":       computed("The licensing source."),
			"msdn_license_type":      computed("The MSDN licence type."),
			"display_name":           computed("The display name of the service principal."),
			"descriptor":             computed("The descriptor of the service principal."),
			"principal_name":         computed("The principal name of the service principal."),
			"subject_kind":           computed("The graph subject kind."),
			"domain":                 computed("The identity domain (the tenant) of the service principal."),
			"mail_address":           computed("The mail address of the service principal."),
			"directory_alias":        computed("The directory alias of the service principal."),
			"meta_type":              computed("The meta type of the service principal in its origin."),
			"application_id":         computed("The application (client) ID of the service principal."),
			"date_created":           computed("When the service principal was added to the organization, in RFC 3339 format."),
			"last_accessed_date":     computed("When the service principal last accessed the organization, in RFC 3339 format."),
			"assignment_source":      computed("Whether the licence is assigned directly or by a group rule."),
			"license_display_name":   computed("The display name of the licence."),
			"license_status":         computed("The status of the account user."),
			"license_status_message": computed("The status message of the licence."),
			"github_license_type":    computed("The GitHub licence type of the service principal."),
			"is_deleted_in_origin":   dsschema.BoolAttribute{Computed: true, Description: "Whether the service principal was deleted in its origin directory."},
			"group_assignments": dsschema.ListNestedAttribute{
				Computed:    true,
				Description: "The group entitlements that grant this service principal its licence.",
				NestedObject: dsschema.NestedAttributeObject{
					Attributes: map[string]dsschema.Attribute{
						"id":           computed("The ID of the group entitlement."),
						"display_name": computed("The display name of the group."),
						"origin":       computed("The origin of the group."),
						"origin_id":    computed("The origin ID of the group."),
						"descriptor":   computed("The descriptor of the group."),
						"status":       computed("The status of the group licensing rule."),
					},
				},
			},
			"project_entitlements": dsschema.ListNestedAttribute{
				Computed:    true,
				Description: "The projects and project groups the service principal is placed in.",
				NestedObject: dsschema.NestedAttributeObject{
					Attributes: map[string]dsschema.Attribute{
						"project_id":                   computed("The ID of the project."),
						"project_name":                 computed("The name of the project."),
						"group_type":                   computed("The project group type."),
						"group_display_name":           computed("The display name of the project group."),
						"team_ids":                     dsschema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The IDs of the teams the service principal is in."},
						"team_names":                   dsschema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The names of the teams the service principal is in."},
						"assignment_source":            computed("Whether the project membership is explicit or comes from a group rule."),
						"project_permission_inherited": computed("Whether permissions in the project are inherited through a group."),
					},
				},
			},
		},
	}
}
