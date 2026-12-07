package testplan

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// testRunDataSchemaAttributes returns every attribute of the betterado_test_run
// data source. Everything but project_id and run_id is computed.
func testRunDataSchemaAttributes() map[string]schema.Attribute {
	str := func(desc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	num := func(desc string) schema.Attribute {
		return schema.Int64Attribute{Computed: true, Description: desc}
	}
	return map[string]schema.Attribute{
		"id":         schema.StringAttribute{Computed: true, Description: "The run id."},
		"project_id": schema.StringAttribute{Required: true, Description: "The project id or name."},
		"run_id":     schema.StringAttribute{Required: true, Description: "The numeric id of the test run."},

		"name":           str("Name of the test run."),
		"state":          str("State of the run: Unspecified, NotStarted, InProgress, Completed, Waiting, Aborted or NeedsInvestigation."),
		"total_tests":    num("Total tests in the run."),
		"passed_tests":   num("Number of passed tests in the run."),
		"failed_tests":   num("Number of failed tests in the run: the sum of the run statistics whose outcome is Failed."),
		"started_date":   str("Start time of the run (RFC 3339, UTC)."),
		"completed_date": str("Completion time of the run (RFC 3339, UTC)."),

		"build":               testRunDataRefAttribute("Build associated with the run."),
		"build_configuration": testRunDataBuildConfigurationAttribute(),
		"comment":             str("Comments entered by those analysing the run."),
		"controller":          str("Test run controller."),
		"created_date":        str("Creation time of the run (RFC 3339, UTC)."),
		"custom_fields": schema.ListNestedAttribute{
			Computed:     true,
			Description:  "Custom fields of the run. A value that is not a string is rendered as JSON.",
			NestedObject: schema.NestedAttributeObject{Attributes: testRunDataCustomFieldAttributes()},
		},
		"drop_location":       str("Drop location of the run."),
		"dtl_aut_environment": testRunDataRefAttribute("Lab Management automation environment. Null on Azure DevOps Services."),
		"dtl_environment":     testRunDataRefAttribute("Lab Management test environment. Null on Azure DevOps Services."),
		"dtl_environment_creation_details": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "Lab Management environment creation details. Null on Azure DevOps Services.",
			Attributes: map[string]schema.Attribute{
				"csm_content":       str("Content of the Azure Resource Manager template."),
				"csm_parameters":    str("Parameters of the Azure Resource Manager template."),
				"subscription_name": str("Name of the Azure subscription."),
			},
		},
		"due_date":      str("Due time of the run (RFC 3339, UTC)."),
		"error_message": str("Error message associated with the run."),
		"filter": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "Filter used for discovering the tests of the run.",
			Attributes: map[string]schema.Attribute{
				"source_filter":    str("Filter for the test case sources (test containers)."),
				"test_case_filter": str("Filter for the test cases."),
			},
		},
		"incomplete_tests": num("Number of incomplete tests."),
		"is_automated":     schema.BoolAttribute{Computed: true, Description: "True when the run is automated."},
		"iteration":        str("The iteration (path) the run belongs to."),
		"last_updated_by":  testRunDataIdentityAttribute("Identity that last updated the run."),
		"last_updated_date": str(
			"Time the run was last updated (RFC 3339, UTC).",
		),
		"not_applicable_tests": num("Number of not-applicable tests."),
		"owner":                testRunDataIdentityAttribute("Owner of the run."),
		"phase":                str("Phase of the run."),
		"pipeline_reference": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The pipeline instance the run belongs to.",
			Attributes: map[string]schema.Attribute{
				"pipeline_id":     num("Id of the pipeline."),
				"stage_reference": testRunDataAttemptAttribute("stage_name", "Reference of the stage."),
				"phase_reference": testRunDataAttemptAttribute("phase_name", "Reference of the phase."),
				"job_reference":   testRunDataAttemptAttribute("job_name", "Reference of the job."),
			},
		},
		"plan":               testRunDataRefAttribute("Test plan associated with the run."),
		"post_process_state": str("Post-process state of the run."),
		"project":            testRunDataRefAttribute("Project of the run."),
		"release":            testRunDataReleaseAttribute(),
		"release_environment_uri": str(
			"URI of the release environment associated with the run.",
		),
		"release_uri": str("URI of the release associated with the run."),
		"revision":    num("Revision of the run."),
		"run_statistics": schema.ListNestedAttribute{
			Computed:     true,
			Description:  "Result counts of the run, by outcome.",
			NestedObject: schema.NestedAttributeObject{Attributes: testRunDataStatisticAttributes()},
		},
		"substate": str("Substate of the run."),
		"tags": schema.ListAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "Names of the tags attached to the run.",
		},
		"test_message_log_id": num("Id of the test message log."),
		"test_settings":       testRunDataRefAttribute("Test settings associated with the run."),
		"unanalyzed_tests":    num("Number of tests with a failed outcome that are not yet analysed."),
		"web_access_url":      str("Web access URL of the run."),
	}
}

func testRunDataRefAttribute(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: desc,
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, Description: "Id of the referenced resource."},
			"name": schema.StringAttribute{Computed: true, Description: "Name of the referenced resource."},
		},
	}
}

func testRunDataIdentityAttribute(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: desc,
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Computed: true, Description: "Id of the identity."},
			"display_name": schema.StringAttribute{Computed: true, Description: "Display name of the identity."},
			"unique_name":  schema.StringAttribute{Computed: true, Description: "Unique name (sign-in address) of the identity."},
			"descriptor":   schema.StringAttribute{Computed: true, Description: "Descriptor of the identity."},
		},
	}
}

func testRunDataAttemptAttribute(nameKey, desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: desc,
		Attributes: map[string]schema.Attribute{
			nameKey:   schema.StringAttribute{Computed: true, Description: "Name."},
			"attempt": schema.Int64Attribute{Computed: true, Description: "Attempt number."},
		},
	}
}

func testRunDataBuildConfigurationAttribute() schema.SingleNestedAttribute {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	num := func(desc string) schema.Attribute { return schema.Int64Attribute{Computed: true, Description: desc} }
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: "Build configuration details of the run.",
		Attributes: map[string]schema.Attribute{
			"id":                  num("Id of the build configuration."),
			"branch_name":         str("Branch the build was generated for."),
			"build_definition_id": num("Id of the build definition."),
			"build_system":        str("Build system."),
			"creation_date":       str("Build creation time (RFC 3339, UTC)."),
			"flavor":              str("Build flavor, for example Release or Debug."),
			"number":              str("Build number."),
			"platform":            str("Build platform."),
			"project":             testRunDataRefAttribute("Project of the build configuration."),
			"repository_guid":     str("Repository GUID of the build."),
			"repository_type":     str("Repository type, for example TfsGit."),
			"source_version":      str("Source version the build was triggered for."),
			"target_branch_name":  str("Target branch name."),
			"uri":                 str("Build URI."),
		},
	}
}

func testRunDataReleaseAttribute() schema.SingleNestedAttribute {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	num := func(desc string) schema.Attribute { return schema.Int64Attribute{Computed: true, Description: desc} }
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: "Classic release the run belongs to.",
		Attributes: map[string]schema.Attribute{
			"id":                          num("Release id."),
			"name":                        str("Release name."),
			"attempt":                     num("Release attempt number."),
			"creation_date":               str("Release creation time (RFC 3339, UTC)."),
			"definition_id":               num("Release definition id."),
			"environment_creation_date":   str("Environment creation time (RFC 3339, UTC)."),
			"environment_definition_id":   num("Release environment definition id."),
			"environment_definition_name": str("Release environment definition name."),
			"environment_id":              num("Release environment id."),
			"environment_name":            str("Release environment name."),
		},
	}
}

func testRunDataCustomFieldAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"field_name": schema.StringAttribute{Computed: true, Description: "Field name."},
		"value":      schema.StringAttribute{Computed: true, Description: "Field value; a value that is not a string is rendered as JSON."},
	}
}

func testRunDataStatisticAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"count":                 schema.Int64Attribute{Computed: true, Description: "Number of results with this outcome."},
		"outcome":               schema.StringAttribute{Computed: true, Description: "Result outcome, for example Passed or Failed."},
		"state":                 schema.StringAttribute{Computed: true, Description: "State of the run the statistic was taken in."},
		"resolution_state_name": schema.StringAttribute{Computed: true, Description: "Resolution state name of the results."},
	}
}

// testRunDataObjectTypes returns the attribute types of the object a nested
// attribute (single or list) describes, so the flatten code and the schema
// cannot drift apart.
func testRunDataObjectTypes(a schema.Attribute) map[string]attr.Type {
	t := a.GetType()
	if lt, ok := t.(types.ListType); ok {
		t = lt.ElemType
	}
	return t.(types.ObjectType).AttrTypes
}
