package memberentitlementmanagement

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
)

// Accepted spellings of the writable enumerations. The licence-type and
// licensing-source lists mirror converter.AccountLicenseType and
// converter.AccountLicensingSource (case-insensitive, "basic" is an alias of
// "express"); the MSDN and rule-option lists are the service's enum values.
var (
	groupEntitlementLicenseTypeValues     = []string{"none", "earlyAdopter", "basic", "express", "professional", "advanced", "stakeholder"}
	groupEntitlementLicensingSourceValues = []string{"none", "account", "msdn", "profile", "auto", "trial"}
	groupEntitlementMsdnLicenseValues     = []string{"none", "eligible", "professional", "platforms", "testProfessional", "premium", "ultimate", "enterprise"}
	groupEntitlementRuleOptionValues      = []string{
		string(licensingrule.RuleOptionValues.ApplyGroupRule),
		string(licensingrule.RuleOptionValues.TestApplyGroupRule),
	}
	groupEntitlementWritableGroupTypes = []string{"projectStakeholder", "projectReader", "projectContributor", "projectAdministrator"}
)

var groupEntitlementUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *GroupEntitlementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computedString := func(desc string, stable bool) schema.StringAttribute {
		attr := schema.StringAttribute{Computed: true, Description: desc}
		if stable {
			attr.PlanModifiers = []planmodifier.String{geStateForUnknown()}
		}
		return attr
	}

	resp.Schema = schema.Schema{
		Description: "Manages a group entitlement within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					geStateForUnknown(),
				},
			},
			"display_name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					geRequiresReplace(),
					geStateForUnknown(),
				},
				Description: "The display name of the group.",
			},
			"origin_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					geRequiresReplace(),
					geStateForUnknown(),
				},
				Description: "The origin ID of the group. Used when origin is set.",
			},
			"origin": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					geRequiresReplace(),
					geStateForUnknown(),
				},
				Description: "The origin of the group, e.g. 'aad' or 'vsts'.",
			},
			"description": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					geRequiresReplace(),
					geStateForUnknown(),
				},
				Description: "The description of the group. Only used when a group with origin 'vsts' is created, so changing it forces a new resource.",
			},
			"account_license_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     geStringDefault(string(licensing.AccountLicenseTypeValues.Express)),
				Validators:  []validator.String{stringvalidator.OneOfCaseInsensitive(groupEntitlementLicenseTypeValues...)},
				Description: "The account license type of the group: none, earlyAdopter, express (alias basic), professional, advanced or stakeholder. Defaults to 'express'. Matching is case-insensitive.",
			},
			"licensing_source": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     geStringDefault(string(licensing.LicensingSourceValues.Account)),
				Validators:  []validator.String{stringvalidator.OneOfCaseInsensitive(groupEntitlementLicensingSourceValues...)},
				Description: "The licensing source of the group: none, account, msdn, profile, auto or trial. Defaults to 'account'. Matching is case-insensitive.",
			},
			"msdn_license_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Validators:  []validator.String{stringvalidator.OneOfCaseInsensitive(groupEntitlementMsdnLicenseValues...)},
				Description: "The MSDN license type, used together with licensing_source 'msdn': none, eligible, professional, platforms, testProfessional, premium, ultimate or enterprise.",
			},
			"rule_option": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{stringvalidator.OneOf(groupEntitlementRuleOptionValues...)},
				Description: "Whether the group licensing rule is applied (applyGroupRule, the service default) or only tested (testApplyGroupRule) when the entitlement is created, updated and deleted. Not read back from the service.",
			},
			"remove_group_membership": schema.BoolAttribute{
				Optional:    true,
				Description: "When true, destroying the resource also removes the group from every group it is a member of. Not read back from the service.",
			},
			"project_entitlements": schema.SetNestedAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
				Description: "Project (and team) membership granted to the members of the group.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"project_id": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.RegexMatches(groupEntitlementUUIDPattern, "must be a UUID")},
							Description: "The ID of the project the group is placed in.",
						},
						"project_name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the project.",
						},
						"group_type": schema.StringAttribute{
							Required:    true,
							Validators:  []validator.String{stringvalidator.OneOf(groupEntitlementWritableGroupTypes...)},
							Description: "The well-known project group the members join: projectStakeholder, projectReader, projectContributor or projectAdministrator.",
						},
						"group_display_name": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the project group.",
						},
						"team_ids": schema.SetAttribute{
							Optional:    true,
							Computed:    true,
							ElementType: types.StringType,
							Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.RegexMatches(groupEntitlementUUIDPattern, "must be a UUID"))},
							Description: "The IDs of the teams in the project the members are added to.",
						},
						"team_names": schema.SetAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The names of the teams the members are added to.",
						},
						"assignment_source": schema.StringAttribute{
							Computed:    true,
							Description: "Whether the project membership is explicit or comes from a group rule.",
						},
						"project_permission_inherited": schema.StringAttribute{
							Computed:    true,
							Description: "Whether the permissions in the project are inherited through a group: notSet, notInherited or inherited.",
						},
					},
				},
			},
			"principal_name": schema.StringAttribute{
				Computed:    true,
				Description: "The principal name of the group.",
				PlanModifiers: []planmodifier.String{
					geStateForUnknown(),
				},
			},
			"descriptor": schema.StringAttribute{
				Computed:    true,
				Description: "The descriptor of the group.",
				PlanModifiers: []planmodifier.String{
					geStateForUnknown(),
				},
			},
			"subject_kind": computedString("The subject kind of the group (always 'group').", true),
			"domain":       computedString("The identity domain the group belongs to.", true),
			"mail_address": computedString("The mail address of the group (empty for groups with origin 'vsts').", true),
			"is_deleted": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the group has been deleted.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"assignment_source":      computedString("Whether the licence is assigned directly or by a group rule: none, unknown or groupRule.", false),
			"license_display_name":   computedString("The display name of the licence, for example 'Basic'.", false),
			"license_status":         computedString("The status of the licence: active, pending, disabled or deleted.", false),
			"license_status_message": computedString("The status message of the licence.", false),
			"status":                 computedString("The status of the group licensing rule: applyPending, applied, incompatible or unableToApply.", false),
			"last_executed":          computedString("The time the group licensing rule last ran, in RFC 3339 format.", false),
			"last_updated":           computedString("The time the group licensing rule was last updated, in RFC 3339 format. Null when the service reports no licensing rule for the group.", false),
			"github_license_type":    computedString("The GitHub licence type of the group's licence rule: `none` or `enterprise`. Null when the service reports none.", false),
		},
	}
}

// ── ConfigValidators ──────────────────────────────────────────────────────────

// ConfigValidators returns validators that enforce the
// mutual-exclusivity provider 2.0.2 enforced constraints on display_name / origin_id / origin.
//
//   - display_name and origin_id are mutually exclusive (ExactlyOneOf).
//   - origin_id and origin must be supplied together (required-together).
func (r *GroupEntitlementResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		&geIdentityValidator{},
	}
}

// geIdentityValidator enforces the identity-field constraints for group entitlement.
type geIdentityValidator struct{}

func (v *geIdentityValidator) Description(_ context.Context) string {
	return "Validates display_name / origin_id / origin mutual-exclusivity and required-together constraints"
}

func (v *geIdentityValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v *geIdentityValidator) ValidateResource(_ context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var model groupEntitlementModel
	resp.Diagnostics.Append(req.Config.Get(context.Background(), &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hasDisplayName := !model.DisplayName.IsNull() && !model.DisplayName.IsUnknown() && model.DisplayName.ValueString() != ""
	hasOriginID := !model.OriginID.IsNull() && !model.OriginID.IsUnknown() && model.OriginID.ValueString() != ""
	hasOrigin := !model.Origin.IsNull() && !model.Origin.IsUnknown() && model.Origin.ValueString() != ""

	// ExactlyOneOf: display_name or origin_id, but not both
	if hasDisplayName && hasOriginID {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"Exactly one of `display_name` or `origin_id` must be set, not both.",
		)
	}
	if !hasDisplayName && !hasOriginID {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"Exactly one of `display_name` or `origin_id` must be set.",
		)
	}

	// display_name conflicts with origin/origin_id
	if hasDisplayName && hasOriginID {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"`display_name` cannot be set together with `origin_id`.",
		)
	}
	if hasDisplayName && hasOrigin {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"`display_name` cannot be set together with `origin`.",
		)
	}

	// origin_id and origin must be set together
	if hasOriginID && !hasOrigin {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"`origin` must be set when `origin_id` is set.",
		)
	}
	if hasOrigin && !hasOriginID {
		resp.Diagnostics.AddError(
			"Invalid configuration",
			"`origin_id` must be set when `origin` is set.",
		)
	}
}

// ── State model ───────────────────────────────────────────────────────────────

// groupEntitlementModel is the Terraform state model for betterado_group_entitlement.
type groupEntitlementModel struct {
	ID                    types.String `tfsdk:"id"`
	DisplayName           types.String `tfsdk:"display_name"`
	OriginID              types.String `tfsdk:"origin_id"`
	Origin                types.String `tfsdk:"origin"`
	Description           types.String `tfsdk:"description"`
	AccountLicenseType    types.String `tfsdk:"account_license_type"`
	LicensingSource       types.String `tfsdk:"licensing_source"`
	MsdnLicenseType       types.String `tfsdk:"msdn_license_type"`
	RuleOption            types.String `tfsdk:"rule_option"`
	RemoveGroupMembership types.Bool   `tfsdk:"remove_group_membership"`
	ProjectEntitlements   types.Set    `tfsdk:"project_entitlements"`
	PrincipalName         types.String `tfsdk:"principal_name"`
	Descriptor            types.String `tfsdk:"descriptor"`
	SubjectKind           types.String `tfsdk:"subject_kind"`
	Domain                types.String `tfsdk:"domain"`
	MailAddress           types.String `tfsdk:"mail_address"`
	IsDeleted             types.Bool   `tfsdk:"is_deleted"`
	AssignmentSource      types.String `tfsdk:"assignment_source"`
	LicenseDisplayName    types.String `tfsdk:"license_display_name"`
	LicenseStatus         types.String `tfsdk:"license_status"`
	LicenseStatusMessage  types.String `tfsdk:"license_status_message"`
	Status                types.String `tfsdk:"status"`
	LastExecuted          types.String `tfsdk:"last_executed"`
	LastUpdated           types.String `tfsdk:"last_updated"`
	GitHubLicenseType     types.String `tfsdk:"github_license_type"`
}
