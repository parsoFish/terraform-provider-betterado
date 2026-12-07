package licensing

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*GroupLicensingRulesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*GroupLicensingRulesDataSource)(nil)
)

// GroupLicensingRulesDataSource is the betterado_group_licensing_rules data
// source: the licensing rules of several groups in one lookup.
type GroupLicensingRulesDataSource struct {
	client *client.AggregatedClient
}

// NewGroupLicensingRulesDataSource returns the betterado_group_licensing_rules data source.
func NewGroupLicensingRulesDataSource() datasource.DataSource {
	return &GroupLicensingRulesDataSource{}
}

// groupLicensingRulesDataModel is the state of the data source.
type groupLicensingRulesDataModel struct {
	ID                 types.String         `tfsdk:"id"`
	SubjectDescriptors types.Set            `tfsdk:"subject_descriptors"`
	Rules              []licensingRuleModel `tfsdk:"rules"`
}

func (d *GroupLicensingRulesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_licensing_rules"
}

func (d *GroupLicensingRulesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	ruleAttrs := licensingRuleAttributes()
	ruleAttrs["subject_descriptor"] = schema.StringAttribute{Computed: true, Description: "The descriptor of the group the rule belongs to."}
	resp.Schema = schema.Schema{
		Description: "Reads the licensing rules of several Azure DevOps groups in one lookup. Groups without a rule are left out of `rules`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A hash of the descriptors asked for."},
			"subject_descriptors": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The descriptors of the groups to look up.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"rules": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The rules the service holds for the groups asked for, in the order it returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: ruleAttrs},
			},
		},
	}
}

func (d *GroupLicensingRulesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := licensingDataSourceClient(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *GroupLicensingRulesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg groupLicensingRulesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}

	var descriptors []string
	resp.Diagnostics.Append(cfg.SubjectDescriptors.ElementsAs(ctx, &descriptors, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A set has no order; sort so the request, and the hashed id, are stable.
	descriptors = licensingSortedStrings(descriptors)

	keys := make([]licensingrule.GraphSubjectLookupKey, 0, len(descriptors))
	for i := range descriptors {
		keys = append(keys, licensingrule.GraphSubjectLookupKey{Descriptor: &descriptors[i]})
	}
	found, err := d.client.LicensingRuleClient.LookupGroupLicensingRules(d.client.Ctx, licensingrule.LookupGroupLicensingRulesArgs{
		Lookup: &licensingrule.GraphSubjectLookup{LookupKeys: &keys},
	})
	if err != nil {
		resp.Diagnostics.AddError("Error looking up group licensing rules", err.Error())
		return
	}

	rules := make([]licensingRuleModel, 0)
	if found != nil {
		for i := range *found {
			rule := &(*found)[i]
			if rule.SubjectDescriptor == nil || *rule.SubjectDescriptor == "" {
				// A group without a rule can come back as an empty entry that names no group.
				continue
			}
			rules = append(rules, licensingFlattenRule(*rule.SubjectDescriptor, rule))
		}
	}

	state := groupLicensingRulesDataModel{
		ID:                 types.StringValue(licensingHashStrings(descriptors)),
		SubjectDescriptors: cfg.SubjectDescriptors,
		Rules:              rules,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
