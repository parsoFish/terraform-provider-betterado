package memberentitlementmanagement

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// usersSummaryDataSourceID is the fixed id of the (organisation-wide) summary.
const usersSummaryDataSourceID = "users-summary"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*UsersSummaryDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*UsersSummaryDataSource)(nil)
)

// UsersSummaryDataSource is the terraform-plugin-framework implementation of
// the betterado_users_summary data source.
type UsersSummaryDataSource struct {
	client *client.AggregatedClient
}

// NewUsersSummaryDataSource returns a new datasource.DataSource for betterado_users_summary.
func NewUsersSummaryDataSource() datasource.DataSource {
	return &UsersSummaryDataSource{}
}

// usersSummaryLicenseModel counts one licence in the organisation.
type usersSummaryLicenseModel struct {
	AccountLicenseType        types.String `tfsdk:"account_license_type"`
	Assigned                  types.Int64  `tfsdk:"assigned"`
	Available                 types.Int64  `tfsdk:"available"`
	Disabled                  types.Int64  `tfsdk:"disabled"`
	GitHubLicenseType         types.String `tfsdk:"github_license_type"`
	IncludedQuantity          types.Int64  `tfsdk:"included_quantity"`
	IsPurchasable             types.Bool   `tfsdk:"is_purchasable"`
	LicenseName               types.String `tfsdk:"license_name"`
	MsdnExpired               types.Int64  `tfsdk:"msdn_expired"`
	MsdnLicenseType           types.String `tfsdk:"msdn_license_type"`
	Source                    types.String `tfsdk:"source"`
	Total                     types.Int64  `tfsdk:"total"`
	TotalAfterNextBillingDate types.Int64  `tfsdk:"total_after_next_billing_date"`
}

// usersSummaryGroupOptionModel is a project group and the access level a user added to it gets.
type usersSummaryGroupOptionModel struct {
	GroupDisplayName types.String                      `tfsdk:"group_display_name"`
	GroupType        types.String                      `tfsdk:"group_type"`
	AccessLevel      *entitlementReadsAccessLevelModel `tfsdk:"access_level"`
}

// usersSummaryDataModel is the Terraform state model of the data source.
type usersSummaryDataModel struct {
	ID                    types.String                       `tfsdk:"id"`
	Select                types.String                       `tfsdk:"select"`
	Licenses              []usersSummaryLicenseModel         `tfsdk:"licenses"`
	AvailableAccessLevels []entitlementReadsAccessLevelModel `tfsdk:"available_access_levels"`
	DefaultAccessLevel    *entitlementReadsAccessLevelModel  `tfsdk:"default_access_level"`
	GroupOptions          []usersSummaryGroupOptionModel     `tfsdk:"group_options"`
	ProjectRefs           []entitlementReadsRefModel         `tfsdk:"project_refs"`
}

func (d *UsersSummaryDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_users_summary"
}

func (d *UsersSummaryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	intAttr := func(description string) schema.Attribute {
		return schema.Int64Attribute{Computed: true, Description: description}
	}
	strAttr := func(description string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the organisation-wide licence summary: how many licences of each kind are assigned, available and in total, the default access level for new users, and the access level each project group grants.",
		Attributes: map[string]schema.Attribute{
			"id": strAttr("Fixed identifier of the summary."),
			"select": schema.StringAttribute{
				Optional:    true,
				Description: "Comma separated parts of the summary to read: AccessLevels, Licenses, Projects, Groups. The service reads all of them when this is unset.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"licenses": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Licence counts, one entry per licence.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"account_license_type":          strAttr("Account licence type, for example express or advanced."),
					"assigned":                      intAttr("Licences assigned to users."),
					"available":                     intAttr("Licences still available."),
					"disabled":                      intAttr("Licences held by disabled users."),
					"github_license_type":           strAttr("GitHub licence type."),
					"included_quantity":             intAttr("Licences included free of charge."),
					"is_purchasable":                schema.BoolAttribute{Computed: true, Description: "Whether more of this licence can be bought."},
					"license_name":                  strAttr("Display name of the licence, for example Basic."),
					"msdn_expired":                  intAttr("Visual Studio subscription licences that have expired."),
					"msdn_license_type":             strAttr("Visual Studio subscription licence type."),
					"source":                        strAttr("Where the licence comes from, for example account or msdn."),
					"total":                         intAttr("Total licences of this kind."),
					"total_after_next_billing_date": intAttr("Total licences of this kind after the next billing date."),
				}},
			},
			"available_access_levels": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "Access levels that can be assigned.",
				NestedObject: schema.NestedAttributeObject{Attributes: entitlementReadsAccessLevelAttributes()},
			},
			"default_access_level": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Access level a new user gets when none is given.",
				Attributes:  entitlementReadsAccessLevelAttributes(),
			},
			"group_options": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Project groups and the access level a user added to each gets.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"group_display_name": strAttr("Display name of the project group, for example Project Contributors."),
					"group_type":         strAttr("Type of the project group, for example projectContributor."),
					"access_level": schema.SingleNestedAttribute{
						Computed:    true,
						Description: "Access level a user added to the group gets.",
						Attributes:  entitlementReadsAccessLevelAttributes(),
					},
				}},
			},
			"project_refs": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "Projects of the organisation.",
				NestedObject: schema.NestedAttributeObject{Attributes: entitlementReadsRefAttributes("project")},
			},
		},
	}
}

func (d *UsersSummaryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := entitlementReadsClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *UsersSummaryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model usersSummaryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := entitlementreads.GetUsersSummaryArgs{}
	if !model.Select.IsNull() && !model.Select.IsUnknown() {
		args.Select = model.Select.ValueStringPointer()
	}
	summary, err := d.client.EntitlementReadsClient.GetUsersSummary(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the users summary", err.Error())
		return
	}

	model.ID = types.StringValue(usersSummaryDataSourceID)
	usersSummaryFlatten(&model, summary)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// usersSummaryFlatten copies the service answer into the model. Lists the
// service leaves out are empty (never null); an absent default access level is null.
func usersSummaryFlatten(model *usersSummaryDataModel, in *entitlementreads.UsersSummary) {
	model.Licenses = make([]usersSummaryLicenseModel, 0)
	model.AvailableAccessLevels = make([]entitlementReadsAccessLevelModel, 0)
	model.GroupOptions = make([]usersSummaryGroupOptionModel, 0)
	model.ProjectRefs = entitlementReadsFlattenRefs(nil)
	model.DefaultAccessLevel = nil
	if in == nil {
		return
	}

	if in.Licenses != nil {
		for _, l := range *in.Licenses {
			model.Licenses = append(model.Licenses, usersSummaryLicenseModel{
				AccountLicenseType:        types.StringPointerValue(l.AccountLicenseType),
				Assigned:                  usersSummaryInt(l.Assigned),
				Available:                 usersSummaryInt(l.Available),
				Disabled:                  usersSummaryInt(l.Disabled),
				GitHubLicenseType:         types.StringPointerValue(l.GitHubLicenseType),
				IncludedQuantity:          usersSummaryInt(l.IncludedQuantity),
				IsPurchasable:             types.BoolPointerValue(l.IsPurchasable),
				LicenseName:               types.StringPointerValue(l.LicenseName),
				MsdnExpired:               usersSummaryInt(l.MsdnExpired),
				MsdnLicenseType:           types.StringPointerValue(l.MsdnLicenseType),
				Source:                    types.StringPointerValue(l.Source),
				Total:                     usersSummaryInt(l.Total),
				TotalAfterNextBillingDate: usersSummaryInt(l.TotalAfterNextBillingDate),
			})
		}
	}
	if in.AvailableAccessLevels != nil {
		for i := range *in.AvailableAccessLevels {
			if level := entitlementReadsFlattenAccessLevel(&(*in.AvailableAccessLevels)[i]); level != nil {
				model.AvailableAccessLevels = append(model.AvailableAccessLevels, *level)
			}
		}
	}
	model.DefaultAccessLevel = entitlementReadsFlattenAccessLevel(in.DefaultAccessLevel)
	if in.GroupOptions != nil {
		for _, option := range *in.GroupOptions {
			item := usersSummaryGroupOptionModel{
				GroupDisplayName: types.StringNull(),
				GroupType:        types.StringNull(),
				AccessLevel:      entitlementReadsFlattenAccessLevel(option.AccessLevel),
			}
			if option.Group != nil {
				item.GroupDisplayName = types.StringPointerValue(option.Group.DisplayName)
				item.GroupType = types.StringPointerValue(option.Group.GroupType)
			}
			model.GroupOptions = append(model.GroupOptions, item)
		}
	}
	model.ProjectRefs = entitlementReadsFlattenRefs(in.ProjectRefs)
}

// usersSummaryInt maps an optional count to a Terraform number, null when absent.
func usersSummaryInt(in *int) types.Int64 {
	if in == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*in))
}
