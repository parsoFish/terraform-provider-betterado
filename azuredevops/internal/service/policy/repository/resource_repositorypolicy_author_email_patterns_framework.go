package repository

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// authorEmailPatternsSpec describes betterado_repository_policy_author_email_pattern.
var authorEmailPatternsSpec = policybase.Spec{
	TypeSuffix:      "_repository_policy_author_email_pattern",
	TypeID:          AuthorEmailPattern,
	Subject:         "repository policy author email pattern",
	Layout:          repositoryLayout,
	Data:            repositoryDataText,
	DataDescription: "Reads one Commit author email validation repository policy configuration.",
	Noun:            "commit author email validation",
	Fields: []policybase.Field{{
		Attr: "author_email_patterns", Key: "authorEmailPatterns",
		Schema:          requiredStringList(),
		DataDescription: "The email patterns a commit author must match.",
	}},
}

// NewAuthorEmailPatternsResource returns the betterado_repository_policy_author_email_pattern resource.
func NewAuthorEmailPatternsResource() resource.Resource {
	return policybase.NewResource(authorEmailPatternsSpec)
}

// NewAuthorEmailPatternsDataSource returns the betterado_repository_policy_author_email_pattern data source.
func NewAuthorEmailPatternsDataSource() datasource.DataSource {
	return policybase.NewDataSource(authorEmailPatternsSpec)
}
