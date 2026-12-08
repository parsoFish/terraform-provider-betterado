package branch

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// buildValidationPolicySettings is the shape of the service's settings object.
type buildValidationPolicySettings struct {
	BuildDefinitionID       int      `json:"buildDefinitionId"`
	PolicyDisplayName       string   `json:"displayName"`
	ManualQueueOnly         bool     `json:"manualQueueOnly"`
	QueueOnSourceUpdateOnly bool     `json:"queueOnSourceUpdateOnly"`
	ValidDuration           int      `json:"validDuration"`
	FilenamePatterns        []string `json:"filenamePatterns"`
}

// buildValidationSpec describes betterado_branch_policy_build_validation.
var buildValidationSpec = policybase.Spec{
	TypeSuffix:      "_branch_policy_build_validation",
	TypeID:          BuildValidation,
	Subject:         "branch policy build validation",
	Layout:          branchSettingsLayout,
	Data:            branchDataText,
	DataDescription: "Reads one Build validation branch policy configuration.",
	Noun:            "build validation",
	Wire:            func() any { return &buildValidationPolicySettings{} },
	Fields: []policybase.Field{
		{Attr: "build_definition_id", Key: "buildDefinitionId", Schema: rschema.Int64Attribute{Required: true}},
		{Attr: "display_name", Key: "displayName", Schema: rschema.StringAttribute{Required: true}},
		{Attr: "manual_queue_only", Key: "manualQueueOnly", Schema: boolSetting(false)},
		{Attr: "queue_on_source_update_only", Key: "queueOnSourceUpdateOnly", Schema: boolSetting(true)},
		{
			Attr: "valid_duration", Key: "validDuration",
			Schema: rschema.Int64Attribute{Optional: true, Computed: true, Default: policybase.StaticInt64(720)},
		},
		{Attr: "filename_patterns", Key: "filenamePatterns", Schema: stringListSetting()},
	},
}

// NewBuildValidationResource returns the betterado_branch_policy_build_validation resource.
func NewBuildValidationResource() resource.Resource {
	return policybase.NewResource(buildValidationSpec)
}

// NewBuildValidationDataSource returns the betterado_branch_policy_build_validation data source.
func NewBuildValidationDataSource() datasource.DataSource {
	return policybase.NewDataSource(buildValidationSpec)
}
