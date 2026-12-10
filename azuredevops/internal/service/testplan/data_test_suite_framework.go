package testplan

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// testSuiteListMaxPages bounds the continuation-token loop of a name lookup.
const testSuiteListMaxPages = 100

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*TestSuiteDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*TestSuiteDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*TestSuiteDataSource)(nil)
)

// TestSuiteDataSource is the terraform-plugin-framework implementation of the
// betterado_test_suite data source.
type TestSuiteDataSource struct {
	client *client.AggregatedClient
}

// NewTestSuiteDataSource returns a new datasource.DataSource for betterado_test_suite.
func NewTestSuiteDataSource() datasource.DataSource {
	return &TestSuiteDataSource{}
}

func (d *TestSuiteDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_suite"
}

func (d *TestSuiteDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads a test suite of a test plan, by its ID or by its name.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("The ID of the suite."),
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"plan_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the test plan the suite belongs to.",
				Validators:  testSuiteNumericIDValidators(),
			},
			"suite_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the suite to read. Set this or name.",
				Validators:  testSuiteNumericIDValidators(),
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the suite to find in the plan. Set this or suite_id.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"suite_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The type of the suite. When set with name it narrows the lookup to that type.",
				Validators: []validator.String{
					stringvalidator.OneOf(suiteTypeStatic, suiteTypeDynamic, suiteTypeRequirement),
				},
			},
			"parent_suite_id":                computedString("The ID of the parent suite."),
			"parent_suite_name":              computedString("The name of the parent suite."),
			"plan_name":                      computedString("The name of the plan the suite belongs to."),
			"query_string":                   computedString("The work item query of a dynamic suite."),
			"requirement_id":                 schema.Int64Attribute{Computed: true, Description: "The ID of the requirement work item of a requirement suite."},
			"inherit_default_configurations": schema.BoolAttribute{Computed: true, Description: "Whether the suite inherits the default configurations of its parent suite."},
			"default_configuration_ids": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the default test configurations of the suite.",
			},
			"default_testers": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the identities assigned as the suite's default testers.",
			},
			"revision":            schema.Int64Attribute{Computed: true, Description: "The revision of the suite."},
			"last_error":          computedString("The last error the service recorded for the suite."),
			"last_populated_date": computedString("When the suite was last populated, an RFC 3339 timestamp."),
			"last_updated_by":     computedString("The ID of the identity that last updated the suite."),
			"last_updated_date":   computedString("When the suite was last updated, an RFC 3339 timestamp."),
			"has_children":        schema.BoolAttribute{Computed: true, Description: "Whether the suite has child suites."},
			"children": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The child suites of the suite, ordered by ID.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":         computedString("The ID of the child suite."),
						"name":       computedString("The name of the child suite."),
						"suite_type": computedString("The type of the child suite."),
					},
				},
			},
		},
	}
}

// ConfigValidators requires exactly one of suite_id and name.
func (d *TestSuiteDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("suite_id"), path.MatchRoot("name")),
	}
}

func (d *TestSuiteDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testSuiteDataModel is the state model of the betterado_test_suite data source.
type testSuiteDataModel struct {
	ID                           types.String `tfsdk:"id"`
	ProjectID                    types.String `tfsdk:"project_id"`
	PlanID                       types.String `tfsdk:"plan_id"`
	SuiteID                      types.String `tfsdk:"suite_id"`
	Name                         types.String `tfsdk:"name"`
	SuiteType                    types.String `tfsdk:"suite_type"`
	ParentSuiteID                types.String `tfsdk:"parent_suite_id"`
	ParentSuiteName              types.String `tfsdk:"parent_suite_name"`
	PlanName                     types.String `tfsdk:"plan_name"`
	QueryString                  types.String `tfsdk:"query_string"`
	RequirementID                types.Int64  `tfsdk:"requirement_id"`
	InheritDefaultConfigurations types.Bool   `tfsdk:"inherit_default_configurations"`
	DefaultConfigurationIDs      types.Set    `tfsdk:"default_configuration_ids"`
	DefaultTesters               types.Set    `tfsdk:"default_testers"`
	Revision                     types.Int64  `tfsdk:"revision"`
	LastError                    types.String `tfsdk:"last_error"`
	LastPopulatedDate            types.String `tfsdk:"last_populated_date"`
	LastUpdatedBy                types.String `tfsdk:"last_updated_by"`
	LastUpdatedDate              types.String `tfsdk:"last_updated_date"`
	HasChildren                  types.Bool   `tfsdk:"has_children"`
	Children                     types.List   `tfsdk:"children"`
}

func (d *TestSuiteDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testSuiteDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	planID, err := testSuiteParseID("plan_id", model.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", err.Error())
		return
	}

	var suiteID int
	if testSuiteKnown(model.SuiteID) {
		suiteID, err = testSuiteParseID("suite_id", model.SuiteID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid suite_id", err.Error())
			return
		}
	} else {
		suiteID, err = testSuiteFindByName(ctx, d.client, projectID, planID, model.Name.ValueString(), model.SuiteType.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error finding test suite", err.Error())
			return
		}
	}

	suite, err := testSuiteFetch(ctx, d.client, projectID, planID, suiteID)
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			resp.Diagnostics.AddError("Test suite not found",
				fmt.Sprintf("plan %d of project %s has no suite %d", planID, projectID, suiteID))
			return
		}
		resp.Diagnostics.AddError("Error reading test suite", err.Error())
		return
	}
	if suite == nil {
		resp.Diagnostics.AddError("Test suite not found",
			fmt.Sprintf("plan %d of project %s has no suite %d", planID, projectID, suiteID))
		return
	}

	var flat testSuiteModel
	flattenTestSuite(&flat, suite)
	state := testSuiteDataFromModel(&model, &flat)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// testSuiteFindByName lists the plan's suites and returns the ID of the one
// named name (and of suiteType, when given). Zero or several matches are errors.
func testSuiteFindByName(ctx context.Context, c *client.AggregatedClient, projectID string, planID int, name, suiteType string) (int, error) {
	var matches []int
	token := ""
	for page := 0; page < testSuiteListMaxPages; page++ {
		args := testplan.GetTestSuitesForPlanArgs{Project: &projectID, PlanId: &planID}
		if token != "" {
			args.ContinuationToken = &token
		}
		result, err := c.TestPlanClient.GetTestSuitesForPlan(ctx, args)
		if err != nil {
			return 0, fmt.Errorf("listing the suites of plan %d: %w", planID, err)
		}
		if result == nil {
			break
		}
		for _, suite := range result.Value {
			if suite.Id == nil || suite.Name == nil || *suite.Name != name {
				continue
			}
			if suiteType != "" && (suite.SuiteType == nil || string(*suite.SuiteType) != suiteType) {
				continue
			}
			matches = append(matches, *suite.Id)
		}
		token = result.ContinuationToken
		if token == "" {
			break
		}
	}
	switch len(matches) {
	case 0:
		return 0, fmt.Errorf("plan %d has no suite named %q", planID, name)
	case 1:
		return matches[0], nil
	default:
		ids := make([]string, 0, len(matches))
		for _, id := range matches {
			ids = append(ids, strconv.Itoa(id))
		}
		return 0, fmt.Errorf("plan %d has %d suites named %q (IDs %v); set suite_id, or suite_type to tell them apart", planID, len(matches), name, ids)
	}
}

// testSuiteDataFromModel copies a flattened suite into the data source model,
// keeping the configured lookup inputs.
func testSuiteDataFromModel(in *testSuiteDataModel, flat *testSuiteModel) testSuiteDataModel {
	return testSuiteDataModel{
		ID:                           flat.ID,
		ProjectID:                    in.ProjectID,
		PlanID:                       flat.PlanID,
		SuiteID:                      flat.ID,
		Name:                         flat.Name,
		SuiteType:                    flat.SuiteType,
		ParentSuiteID:                flat.ParentSuiteID,
		ParentSuiteName:              flat.ParentSuiteName,
		PlanName:                     flat.PlanName,
		QueryString:                  flat.QueryString,
		RequirementID:                flat.RequirementID,
		InheritDefaultConfigurations: flat.InheritDefaultConfigurations,
		DefaultConfigurationIDs:      flat.DefaultConfigurationIDs,
		DefaultTesters:               flat.DefaultTesters,
		Revision:                     flat.Revision,
		LastError:                    flat.LastError,
		LastPopulatedDate:            flat.LastPopulatedDate,
		LastUpdatedBy:                flat.LastUpdatedBy,
		LastUpdatedDate:              flat.LastUpdatedDate,
		HasChildren:                  flat.HasChildren,
		Children:                     flat.Children,
	}
}
