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
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
)

var userEntitlementUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func userEntitlementUUIDValidator() validator.String {
	return stringvalidator.RegexMatches(userEntitlementUUIDPattern, "must be a UUID")
}

// userEntitlementAccountLicenseTypes are the values converter.AccountLicenseType accepts.
func userEntitlementAccountLicenseTypes() []string {
	v := licensing.AccountLicenseTypeValues
	return []string{
		string(v.None), string(v.EarlyAdopter), string(v.Express), "basic",
		string(v.Professional), string(v.Advanced), string(v.Stakeholder),
	}
}

// userEntitlementLicensingSources are the values converter.AccountLicensingSource accepts.
func userEntitlementLicensingSources() []string {
	v := licensing.LicensingSourceValues
	return []string{
		string(v.None), string(v.Account), string(v.Msdn), string(v.Profile), string(v.Auto), string(v.Trial),
	}
}

// userEntitlementMsdnLicenseTypes lists the values the API accepts for msdn_license_type.
func userEntitlementMsdnLicenseTypes() []string {
	v := licensing.MsdnLicenseTypeValues
	return []string{
		string(v.None), string(v.Eligible), string(v.Professional), string(v.Platforms),
		string(v.TestProfessional), string(v.Premium), string(v.Ultimate), string(v.Enterprise),
	}
}

// userEntitlementGroupTypes lists the project group types a project entitlement can carry.
func userEntitlementGroupTypes() []string {
	v := memberentitlementmanagement.GroupTypeValues
	return []string{
		string(v.ProjectStakeholder), string(v.ProjectReader), string(v.ProjectContributor),
		string(v.ProjectAdministrator), string(v.Custom),
	}
}

// ── Plan modifiers ────────────────────────────────────────────────────────────

// uePlanRequiresReplace is a plan modifier that marks the resource for
// replacement when the configured string attribute value changes. A value the
// configuration leaves to the service (an unknown plan value, which the
// framework sets on every update) carries the prior state value forward and
// never replaces the resource.
type uePlanRequiresReplace struct{}

func ueRequiresReplace() planmodifier.String { return uePlanRequiresReplace{} }
func (m uePlanRequiresReplace) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m uePlanRequiresReplace) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m uePlanRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.IsUnknown() {
		resp.PlanValue = req.StateValue
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	// The service stores the value in one spelling; a configured spelling that
	// only differs in letter case is not a different user.
	if !req.PlanValue.IsNull() && strings.EqualFold(req.PlanValue.ValueString(), req.StateValue.ValueString()) {
		return
	}
	resp.RequiresReplace = true
}

// ueUseStateForUnknown copies the prior state value when the plan value is
// unknown (prevents perpetual diffs for computed-only attributes).
type ueUseStateForUnknown struct{}

func ueStateForUnknown() planmodifier.String { return ueUseStateForUnknown{} }
func (m ueUseStateForUnknown) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m ueUseStateForUnknown) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m ueUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// userEntitlementProjectsReplace forces replacement when a project is removed
// from project_entitlements.
type userEntitlementProjectsReplace struct{}

func (userEntitlementProjectsReplace) Description(_ context.Context) string {
	return "forces replacement when a project is removed from the list"
}

func (m userEntitlementProjectsReplace) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

// The service has no documented operation that removes one project placement
// from an entitlement, so dropping a project recreates the entitlement.
func (userEntitlementProjectsReplace) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !userEntitlementIsKnown(req.StateValue) || !userEntitlementIsKnown(req.PlanValue) {
		return
	}
	var state, plan []userEntitlementProjectModel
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

// ── msdn_license_type needs licensing_source = msdn ───────────────────────────

type userEntitlementMsdnSourceValidator struct{}

func (userEntitlementMsdnSourceValidator) Description(_ context.Context) string {
	return "msdn_license_type other than none requires licensing_source to be msdn"
}

func (v userEntitlementMsdnSourceValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (userEntitlementMsdnSourceValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !userEntitlementIsKnown(req.ConfigValue) ||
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

// ── Resource schema ───────────────────────────────────────────────────────────

func userEntitlementResourceSchema() schema.Schema {
	computedString := func(desc string, stable bool) schema.StringAttribute {
		a := schema.StringAttribute{Computed: true, Description: desc}
		if stable {
			a.PlanModifiers = []planmodifier.String{ueStateForUnknown()}
		}
		return a
	}

	return schema.Schema{
		Description: "Manages a user entitlement within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					ueStateForUnknown(),
				},
			},
			"principal_name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					ueRequiresReplace(),
				},
				Description: "The principal name, i.e. the e-mail address, of the user.",
			},
			"origin_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					ueRequiresReplace(),
				},
				Description: "The origin ID of the user. Used when origin is set.",
			},
			"origin": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					ueRequiresReplace(),
				},
				Description: "The origin of the user, e.g. 'aad' or 'ghb'.",
			},
			"account_license_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  userEntitlementStringDefault(string(licensing.AccountLicenseTypeValues.Express)),
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(userEntitlementAccountLicenseTypes()...),
				},
				Description: "The account license type of the user: `none`, `earlyAdopter`, `express` (alias `basic`), `professional`, `advanced` or `stakeholder`, in any letter case. Defaults to 'express'.",
			},
			"licensing_source": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  userEntitlementStringDefault(string(licensing.LicensingSourceValues.Account)),
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(userEntitlementLicensingSources()...),
				},
				Description: "The licensing source of the user: `none`, `account`, `msdn`, `profile`, `auto` or `trial`, in any letter case. Defaults to 'account'.",
			},
			"msdn_license_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(userEntitlementMsdnLicenseTypes()...),
					userEntitlementMsdnSourceValidator{},
				},
				Description: "The MSDN licence type, used with `licensing_source = \"msdn\"`: `none`, `eligible`, `professional`, `platforms`, `testProfessional`, `premium`, `ultimate` or `enterprise`.",
			},
			"github_license_type":    computedString("The GitHub licence type of the user: `none` or `enterprise`.", false),
			"descriptor":             computedString("The descriptor of the user.", true),
			"display_name":           computedString("The display name of the user.", false),
			"subject_kind":           computedString("The graph subject kind, `user`.", true),
			"domain":                 computedString("The identity domain of the user, for example `Windows Live ID` or the tenant ID.", true),
			"mail_address":           computedString("The mail address of record of the user, which can differ from principal_name.", false),
			"directory_alias":        computedString("The directory alias of the user, for example the AAD mail nickname.", true),
			"meta_type":              computedString("The meta type of the user in its origin, for example `member` or `guest`.", true),
			"date_created":           computedString("When the user was added to the organization, in RFC 3339 format.", true),
			"last_accessed_date":     computedString("When the user last accessed the organization, in RFC 3339 format.", false),
			"assignment_source":      computedString("Whether the licence is assigned directly or by a group rule: `none`, `unknown` or `groupRule`.", false),
			"license_display_name":   computedString("The display name of the licence, for example `Basic`.", false),
			"license_status":         computedString("The status of the account user, for example `active` or `pending`.", false),
			"license_status_message": computedString("The status message of the licence.", false),
			"is_deleted_in_origin": schema.BoolAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
				Description:   "Whether the user was deleted in its origin directory.",
			},
			"account_entitlement": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The licensing view of the user's account entitlement. Null when the licensing service has none.",
				Attributes: map[string]schema.Attribute{
					"rights_level":            schema.StringAttribute{Computed: true, Description: "The service level the licence gives the user in the organization, for example `express`."},
					"rights_reason":           schema.StringAttribute{Computed: true, Description: "Why the user has that service level; empty when the service gives no reason."},
					"origin":                  schema.StringAttribute{Computed: true, Description: "How the entitlement came about, for example `none` or `userHubInvitation`."},
					"assignment_date":         schema.StringAttribute{Computed: true, Description: "When the licence was assigned, in RFC 3339 format."},
					"external_last_sync_date": schema.StringAttribute{Computed: true, Description: "When the entitlement was last synchronised from an external source such as Entra ID or MSDN, in RFC 3339 format. Null when it never was."},
					"last_updated":            schema.StringAttribute{Computed: true, Description: "When the entitlement was last changed, in RFC 3339 format."},
				},
			},
			"group_assignments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The group entitlements that grant this user its licence.",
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
				PlanModifiers: []planmodifier.List{userEntitlementProjectsReplace{}},
				Description: "The projects and project groups the user is placed in. Only the projects listed are managed; " +
					"removing a project from the list recreates the entitlement.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"project_id": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{userEntitlementUUIDValidator()},
							Description: "The ID of the project.",
						},
						"project_name": schema.StringAttribute{Computed: true, Description: "The name of the project."},
						"group_type": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf(userEntitlementGroupTypes()...)},
							Description: "The project group the user joins: `projectStakeholder`, `projectReader`, `projectContributor`, `projectAdministrator` or `custom`.",
						},
						"group_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the project group."},
						"team_ids": schema.SetAttribute{
							Optional:    true,
							Computed:    true,
							ElementType: types.StringType,
							Validators: []validator.Set{
								setvalidator.ValueStringsAre(userEntitlementUUIDValidator()),
							},
							Description: "The IDs of the teams in the project the user joins.",
						},
						"team_names":                   schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The names of the teams the user is in."},
						"assignment_source":            schema.StringAttribute{Computed: true, Description: "Whether the project membership is explicit or comes from a group rule."},
						"project_permission_inherited": schema.StringAttribute{Computed: true, Description: "Whether permissions in the project are inherited through a group: `notSet`, `notInherited` or `inherited`."},
					},
				},
			},
		},
	}
}

// ── Data source schema ────────────────────────────────────────────────────────

func userEntitlementDataSourceSchema() dsschema.Schema {
	computed := func(desc string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, Description: desc}
	}
	return dsschema.Schema{
		Description: "Reads a user entitlement of the organization by its ID or its principal name.",
		Attributes: map[string]dsschema.Attribute{
			"id": dsschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Validators:  []validator.String{userEntitlementUUIDValidator()},
				Description: "The ID of the user entitlement. Set exactly one of `id`, `principal_name` or `descriptor`.",
			},
			"principal_name": dsschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
				Description: "The principal name, i.e. the e-mail address, of the user. Set exactly one of `id`, `principal_name` or `descriptor`.",
			},
			"origin_id":            computed("The origin ID of the user."),
			"origin":               computed("The origin of the user, e.g. 'aad' or 'msa'."),
			"account_license_type": computed("The account license type."),
			"licensing_source":     computed("The licensing source."),
			"msdn_license_type":    computed("The MSDN licence type."),
			"descriptor": dsschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
				Description: "The descriptor of the user. Set exactly one of `id`, `principal_name` or `descriptor`.",
			},
			"github_license_type":    computed("The GitHub licence type of the user: `none` or `enterprise`."),
			"display_name":           computed("The display name of the user."),
			"subject_kind":           computed("The graph subject kind."),
			"domain":                 computed("The identity domain of the user."),
			"mail_address":           computed("The mail address of record of the user."),
			"directory_alias":        computed("The directory alias of the user."),
			"meta_type":              computed("The meta type of the user in its origin."),
			"date_created":           computed("When the user was added to the organization, in RFC 3339 format."),
			"last_accessed_date":     computed("When the user last accessed the organization, in RFC 3339 format."),
			"assignment_source":      computed("Whether the licence is assigned directly or by a group rule."),
			"license_display_name":   computed("The display name of the licence."),
			"license_status":         computed("The status of the account user."),
			"license_status_message": computed("The status message of the licence."),
			"is_deleted_in_origin":   dsschema.BoolAttribute{Computed: true, Description: "Whether the user was deleted in its origin directory."},
			"account_entitlement": dsschema.SingleNestedAttribute{
				Computed:    true,
				Description: "The licensing view of the user's account entitlement. Null when the licensing service has none.",
				Attributes: map[string]dsschema.Attribute{
					"rights_level":            computed("The service level the licence gives the user in the organization."),
					"rights_reason":           computed("Why the user has that service level; empty when the service gives no reason."),
					"origin":                  computed("How the entitlement came about."),
					"assignment_date":         computed("When the licence was assigned, in RFC 3339 format."),
					"external_last_sync_date": computed("When the entitlement was last synchronised from an external source, in RFC 3339 format."),
					"last_updated":            computed("When the entitlement was last changed, in RFC 3339 format."),
				},
			},
			"group_assignments": dsschema.ListNestedAttribute{
				Computed:    true,
				Description: "The group entitlements that grant this user its licence.",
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
				Description: "The projects and project groups the user is placed in.",
				NestedObject: dsschema.NestedAttributeObject{
					Attributes: map[string]dsschema.Attribute{
						"project_id":                   computed("The ID of the project."),
						"project_name":                 computed("The name of the project."),
						"group_type":                   computed("The project group type."),
						"group_display_name":           computed("The display name of the project group."),
						"team_ids":                     dsschema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The IDs of the teams the user is in."},
						"team_names":                   dsschema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "The names of the teams the user is in."},
						"assignment_source":            computed("Whether the project membership is explicit or comes from a group rule."),
						"project_permission_inherited": computed("Whether permissions in the project are inherited through a group."),
					},
				},
			},
		},
	}
}
