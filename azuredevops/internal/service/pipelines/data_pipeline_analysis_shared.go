package pipelines

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// pipelineAnalysisClientFromProviderData returns the provider's aggregated client, or nil (and no
// diagnostic) while the provider is not yet configured, as the framework asks of Configure.
func pipelineAnalysisClientFromProviderData(providerData any, diags *diag.Diagnostics) *client.AggregatedClient {
	if providerData == nil {
		return nil
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", providerData))
		return nil
	}
	return agg
}

// pipelineAnalysisUUIDValidator rejects a string that is not a UUID.
type pipelineAnalysisUUIDValidator struct{}

func (pipelineAnalysisUUIDValidator) Description(_ context.Context) string {
	return "value must be a UUID"
}

func (v pipelineAnalysisUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (pipelineAnalysisUUIDValidator) ValidateString(_ context.Context, req schemavalidator.StringRequest, resp *schemavalidator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID", fmt.Sprintf("%q is not a UUID: %v", req.ConfigValue.ValueString(), err))
	}
}

// pipelineRepositorySourceAttributes are the inputs that name a repository (and the branch of it)
// for the Pipelines repository-analysis routes. repositoryType and repositoryId are required by
// every one of them. The service refuses a missing branch on the configurations route, so only
// there is branch required.
func pipelineRepositorySourceAttributes(branchRequired bool) map[string]schema.Attribute {
	branch := schema.StringAttribute{
		MarkdownDescription: "The branch to analyse.",
		Validators:          []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
	}
	if branchRequired {
		branch.Required = true
	} else {
		branch.Optional = true
	}
	return map[string]schema.Attribute{
		"project_id": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "The ID or name of the project.",
			Validators:          []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
		},
		"repository_type": schema.StringAttribute{
			Required: true,
			MarkdownDescription: "The type of the repository: `TfsGit` for Azure Repos (the service rejects `azureReposGit`), " +
				"or `GitHub`, `Bitbucket` and the like, which also need `service_connection_id`.",
			Validators: []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
		},
		"repository_id": schema.StringAttribute{
			Required: true,
			MarkdownDescription: "The vendor-specific identifier of the repository: the repository ID for `TfsGit`, " +
				"`owner/name` for GitHub.",
			Validators: []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
		},
		"branch": branch,
		"service_connection_id": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "The ID of the service connection to query. Leave unset for `TfsGit`, which needs none.",
			Validators:          []schemavalidator.String{pipelineAnalysisUUIDValidator{}},
		},
	}
}

// pipelineRepositorySource is the configured repository of an analysis data source.
type pipelineRepositorySource struct {
	ProjectID           string
	RepositoryType      string
	RepositoryID        string
	Branch              *string
	ServiceConnectionID *uuid.UUID
}

// pipelineRepositorySourceFrom reads the configured values; a service connection that is not a
// UUID is an error (the schema validator has already refused it at plan time).
func pipelineRepositorySourceFrom(projectID, repositoryType, repositoryID, branch, serviceConnectionID types.String) (pipelineRepositorySource, error) {
	source := pipelineRepositorySource{
		ProjectID:      projectID.ValueString(),
		RepositoryType: repositoryType.ValueString(),
		RepositoryID:   repositoryID.ValueString(),
	}
	if !branch.IsNull() && !branch.IsUnknown() {
		b := branch.ValueString()
		source.Branch = &b
	}
	if !serviceConnectionID.IsNull() && !serviceConnectionID.IsUnknown() {
		id, err := uuid.Parse(serviceConnectionID.ValueString())
		if err != nil {
			return pipelineRepositorySource{}, fmt.Errorf("service_connection_id %q is not a UUID: %w", serviceConnectionID.ValueString(), err)
		}
		source.ServiceConnectionID = &id
	}
	return source, nil
}

// id is the data source ID of an analysis: the parts that select the answer.
func (s pipelineRepositorySource) id(kind string) string {
	branch := ""
	if s.Branch != nil {
		branch = *s.Branch
	}
	return fmt.Sprintf("%s/%s/%s/%s/%s", s.ProjectID, kind, s.RepositoryType, s.RepositoryID, branch)
}
