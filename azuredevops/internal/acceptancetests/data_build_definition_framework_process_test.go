//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccBuildDefinition_Framework_DataSourceProcess reads the classic build options, the process
// parameter schema, the process resources and the process type of a YAML definition through the
// data source, by definition ID and by name, and follows an update and the removal of the options
// and the schema. The definition is the one the resource's own options test writes.
func TestAccBuildDefinition_Framework_DataSourceProcess(t *testing.T) {
	name := testutils.GenerateResourceName()
	fixture := newBuildDefinitionFixture(t)
	res := "betterado_build_definition.extras"
	byID := "data.betterado_build_definition.by_id"
	byName := "data.betterado_build_definition.by_name"

	config := func(phase int) string {
		return hclBuildDefinitionExtras(name, fixture, phase) + bddsAccFieldsDataSources(fixture.ProjectID, "extras")
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuildDefinitionsDestroyed(fixture.ProjectID),
		Steps: []resource.TestStep{
			{
				Config: config(0),
				Check: resource.ComposeTestCheckFunc(append(
					append(
						bddsAccFieldPairs(byID, res, "process_type", "option.#", "process_parameters.#", "process_parameters.0.inputs.#"),
						bddsAccFieldPairs(byName, res, "process_type", "option.#", "process_parameters.#", "process_parameters.0.inputs.#")...,
					),
					// build-164: a YAML pipeline.
					resource.TestCheckResourceAttr(byID, "process_type", "2"),
					// build-125..127: the options.
					resource.TestCheckResourceAttr(byID, "option.#", "2"),
					resource.TestCheckResourceAttr(byID, "option.0.definition_id", linkWorkBuildOptionID),
					resource.TestCheckResourceAttr(byID, "option.0.enabled", "true"),
					resource.TestCheckResourceAttr(byID, "option.0.inputs.branchFilters", `["+refs/heads/main"]`),
					resource.TestCheckResourceAttr(byID, "option.1.definition_id", createBugBuildOptionID),
					resource.TestCheckResourceAttr(byID, "option.1.enabled", "false"),
					// build-128..130: the process parameter schema.
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.name", "env"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.label", "Environment"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.type", "pickList"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.default_value", "dev"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.required", "true"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.group_name", "deploy"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.help_markdown", "pick one"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.options.prod", "Production"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.aliases.0", "environment"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.validation.0.message", "dev or prod"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.1.name", "flag"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.source_definitions.0.selector", "$.items"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.source_definitions.0.target", "env"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.data_source_bindings.0.data_source_name", "Projects"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.data_source_bindings.0.request_verb", "GET"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.data_source_bindings.0.parameters.top", "10"),
					// build-087..089, -159..161: the test pipeline references no resources, so each list is empty.
					resource.TestCheckResourceAttr(byID, "process_resources.endpoints.#", "0"),
					resource.TestCheckResourceAttr(byID, "process_resources.files.#", "0"),
					resource.TestCheckResourceAttr(byID, "process_resources.queues.#", "0"),
					resource.TestCheckResourceAttr(byID, "process_resources.variable_groups.#", "0"),
				)...),
			},
			{Config: config(0), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "option.0.enabled", "false"),
					resource.TestCheckResourceAttr(byID, "option.0.inputs.branchFilters", `["+refs/heads/release"]`),
					resource.TestCheckResourceAttr(byID, "option.1.enabled", "true"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.default_value", "prod"),
					resource.TestCheckResourceAttr(byID, "process_parameters.0.inputs.0.options.test", "Test"),
					resource.TestCheckResourceAttrPair(byName, "option.0.enabled", res, "option.0.enabled"),
					resource.TestCheckResourceAttrPair(byName, "process_parameters.0.inputs.0.default_value", res, "process_parameters.0.inputs.0.default_value"),
				),
			},
			{Config: config(1), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: config(2),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(byID, "option.#", "0"),
					resource.TestCheckResourceAttr(byID, "process_parameters.#", "0"),
					resource.TestCheckResourceAttr(byID, "process_type", "2"),
				),
			},
			{Config: config(2), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
