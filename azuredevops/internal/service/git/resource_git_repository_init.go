package git

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ---- Helpers ----------------------------------------------------------------

func expandInitialization(ctx context.Context, initList types.List) (*repoInitializationMeta, diag.Diagnostics) {
	var diags diag.Diagnostics
	if initList.IsNull() || initList.IsUnknown() || len(initList.Elements()) == 0 {
		return &repoInitializationMeta{}, diags
	}
	var blocks []initializationModel
	diags.Append(initList.ElementsAs(ctx, &blocks, false)...)
	if diags.HasError() {
		return nil, diags
	}
	b := blocks[0]
	meta := &repoInitializationMeta{
		initType:            b.InitType.ValueString(),
		sourceType:          b.SourceType.ValueString(),
		sourceURL:           b.SourceURL.ValueString(),
		serviceConnectionID: b.ServiceConnectionID.ValueString(),
		userName:            b.Username.ValueString(),
		password:            b.Password.ValueString(),
	}
	if strings.EqualFold(meta.initType, "clean") {
		meta.sourceType = ""
		meta.sourceURL = ""
		meta.serviceConnectionID = ""
		meta.userName = ""
		meta.password = ""
	}
	return meta, diags
}

func flattenGitRepositoryFramework(repo *git.GitRepository, prev gitRepositoryModel) gitRepositoryModel {
	m := gitRepositoryModel{
		ID:                 types.StringValue(repo.Id.String()),
		Name:               types.StringValue(converter.ToString(repo.Name, "")),
		DefaultBranch:      types.StringValue(converter.ToString(repo.DefaultBranch, "")),
		Disabled:           types.BoolValue(converter.ToBool(repo.IsDisabled, false)),
		IsFork:             types.BoolValue(converter.ToBool(repo.IsFork, false)),
		RemoteURL:          types.StringValue(converter.ToString(repo.RemoteUrl, "")),
		SSHURL:             types.StringValue(converter.ToString(repo.SshUrl, "")),
		URL:                types.StringValue(converter.ToString(repo.Url, "")),
		WebURL:             types.StringValue(converter.ToString(repo.WebUrl, "")),
		Initialization:     prev.Initialization,
		ParentRepositoryID: prev.ParentRepositoryID,
	}
	if repo.Project != nil && repo.Project.Id != nil {
		m.ProjectID = types.StringValue(repo.Project.Id.String())
	} else {
		m.ProjectID = prev.ProjectID
	}
	if repo.Size != nil {
		m.Size = types.Int64Value(int64(*repo.Size))
	} else {
		m.Size = types.Int64Value(0)
	}
	return m
}

func (r *gitRepositoryResource) initializeRepository(initialization *repoInitializationMeta, repository *git.GitRepository, projectID string) error {
	if initialization == nil {
		return nil
	}
	if strings.EqualFold(initialization.initType, string(RepoInitTypeValues.Import)) && strings.EqualFold(initialization.sourceType, "Git") {
		importRequest := git.GitImportRequest{
			Parameters: &git.GitImportRequestParameters{
				GitSource: &git.GitImportGitSource{Url: &initialization.sourceURL},
			},
			Repository: repository,
		}
		if initialization.serviceConnectionID != "" {
			importRequest.Parameters.ServiceEndpointId = converter.UUID(initialization.serviceConnectionID)
			importRequest.Parameters.DeleteServiceEndpointAfterImportIsDone = converter.Bool(false)
		} else if initialization.userName != "" || initialization.password != "" {
			seName := fmt.Sprintf("Repository Import (%s)", uuid.New().String())
			se, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(
				r.client.Ctx,
				serviceendpoint.CreateServiceEndpointArgs{
					Endpoint: &serviceendpoint.ServiceEndpoint{
						Authorization: &serviceendpoint.EndpointAuthorization{
							Parameters: &map[string]string{
								"username": initialization.userName,
								"password": initialization.password,
							},
							Scheme: converter.String("UsernamePassword"),
						},
						Name:  &seName,
						Type:  converter.String("git"),
						Url:   &initialization.sourceURL,
						Owner: converter.String("library"),
						ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
							{
								ProjectReference: &serviceendpoint.ProjectReference{
									Id: converter.ToPtr(uuid.MustParse(projectID)),
								},
								Name: &seName,
							},
						},
					},
				},
			)
			if err != nil {
				return err
			}
			importRequest.Parameters.ServiceEndpointId = se.Id
			importRequest.Parameters.DeleteServiceEndpointAfterImportIsDone = converter.Bool(true)
		}
		_, importErr := r.client.GitReposClient.CreateImportRequest(r.client.Ctx, git.CreateImportRequestArgs{
			ImportRequest: &importRequest,
			Project:       &projectID,
			RepositoryId:  repository.Name,
		})
		if importErr != nil {
			var wrapperError *azuredevops.WrappedError
			if errors.As(importErr, &wrapperError) {
				if wrapperError.StatusCode != nil && *wrapperError.StatusCode == http.StatusBadRequest {
					return fmt.Errorf("Import repository in Azure DevOps: %+v \nImport request cannot be processed due to one of the following reasons:\n\n\tClone URL is incorrect.\n\tClone URL requires authorization.\n", importErr)
				}
			}
			cleanupErr := r.client.GitReposClient.DeleteRepository(r.client.Ctx, git.DeleteRepositoryArgs{
				RepositoryId: repository.Id,
			})
			if cleanupErr != nil {
				return fmt.Errorf("Creating repository in Azure DevOps: %+v", cleanupErr)
			}
			return fmt.Errorf("Import repository in Azure DevOps: %+v ", importErr)
		}
	}
	if strings.EqualFold(initialization.initType, string(RepoInitTypeValues.Clean)) {
		if err := initializeGitRepository(r.client, repository, repository.DefaultBranch); err != nil {
			return fmt.Errorf("initializing repository in Azure DevOps: %+v", err)
		}
	}
	return nil
}
