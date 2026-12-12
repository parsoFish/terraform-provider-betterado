package repository

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// filePathPatternsSpec describes betterado_repository_policy_file_path_pattern.
var filePathPatternsSpec = policybase.Spec{
	TypeSuffix:      "_repository_policy_file_path_pattern",
	TypeID:          FilePathPattern,
	Subject:         "repository policy file path pattern",
	Layout:          repositoryLayout,
	Data:            repositoryDataText,
	DataDescription: "Reads one File name restriction repository policy configuration.",
	Noun:            "file name restriction",
	Fields: []policybase.Field{{
		Attr: "filepath_patterns", Key: "filenamePatterns",
		Schema:          requiredStringList(),
		DataDescription: "The file path patterns the policy restricts.",
	}},
}

// NewFilePathPatternsResource returns the betterado_repository_policy_file_path_pattern resource.
func NewFilePathPatternsResource() resource.Resource {
	return policybase.NewResource(filePathPatternsSpec)
}

// NewFilePathPatternsDataSource returns the betterado_repository_policy_file_path_pattern data source.
func NewFilePathPatternsDataSource() datasource.DataSource {
	return policybase.NewDataSource(filePathPatternsSpec)
}
