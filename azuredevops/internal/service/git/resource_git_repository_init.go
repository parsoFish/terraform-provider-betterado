package git

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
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
		initType:                         b.InitType.ValueString(),
		sourceType:                       b.SourceType.ValueString(),
		sourceURL:                        b.SourceURL.ValueString(),
		serviceConnectionID:              b.ServiceConnectionID.ValueString(),
		userName:                         b.Username.ValueString(),
		password:                         b.Password.ValueString(),
		sourceOverwrite:                  optionalBool(b.SourceOverwrite),
		deleteServiceEndpointAfterImport: optionalBool(b.DeleteServiceEndpointAfterImport),
		sourceRef:                        b.SourceRef.ValueString(),
		tfvcPath:                         b.TfvcPath.ValueString(),
		tfvcImportHistory:                optionalBool(b.TfvcImportHistory),
	}
	if !b.TfvcImportHistoryDurationInDays.IsNull() && !b.TfvcImportHistoryDurationInDays.IsUnknown() {
		meta.tfvcImportHistoryDurationInDays = converter.Int(int(b.TfvcImportHistoryDurationInDays.ValueInt64()))
	}
	if strings.EqualFold(meta.initType, "clean") {
		*meta = repoInitializationMeta{initType: meta.initType}
	}
	return meta, diags
}

// optionalBool maps a configured bool to a pointer and an unset one to nil.
func optionalBool(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.Bool(v.ValueBool())
}

// configPassword reads the write-only initialization.password from the
// configuration: write-only values are never part of the plan.
func configPassword(ctx context.Context, cfg tfsdk.Config) (string, diag.Diagnostics) {
	var initList types.List
	diags := cfg.GetAttribute(ctx, path.Root("initialization"), &initList)
	if diags.HasError() || initList.IsNull() || initList.IsUnknown() || len(initList.Elements()) == 0 {
		return "", diags
	}
	var blocks []initializationModel
	diags.Append(initList.ElementsAs(ctx, &blocks, false)...)
	if diags.HasError() {
		return "", diags
	}
	return blocks[0].Password.ValueString(), diags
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
		ProjectName:        repositoryProjectName(repo),
		IsInMaintenance:    types.BoolValue(converter.ToBool(repo.IsInMaintenance, false)),
		ValidRemoteURLs:    flattenValidRemoteURLs(repo.ValidRemoteUrls),
		ParentRepository:   flattenParentRepository(repo.ParentRepository),
		Initialization:     prev.Initialization,
		ParentRepositoryID: flattenParentRepositoryID(repo, prev.ParentRepositoryID),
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

// flattenParentRepositoryID reports the parent the service names; an equal id keeps the
// configured spelling. The service stores a parent only for a fork, so for any other repository
// (and for a fork whose parent it no longer reports) the value is what was configured, as it was
// in 2.0.2: reading it back as null would replace every repository whose configuration still
// carries the placeholder parent 2.0.2 required. An imported repository has no prior value and
// reports none.
func flattenParentRepositoryID(repo *git.GitRepository, prev types.String) types.String {
	if repo.ParentRepository != nil && repo.ParentRepository.Id != nil {
		id := repo.ParentRepository.Id.String()
		if !prev.IsNull() && !prev.IsUnknown() && strings.EqualFold(prev.ValueString(), id) {
			return prev
		}
		return types.StringValue(id)
	}
	if prev.IsUnknown() {
		return types.StringNull()
	}
	return prev
}

// importParameters builds the import request parameters. For a Git source that
// authenticates with username and password it first creates the service connection
// the import runs through.
func (r *gitRepositoryResource) importParameters(ctx context.Context, initialization *repoInitializationMeta, projectID string) (*git.GitImportRequestParameters, error) {
	if strings.EqualFold(initialization.sourceType, sourceTypeTfvc) {
		return &git.GitImportRequestParameters{
			TfvcSource: &git.GitImportTfvcSource{
				Path:                        converter.String(initialization.tfvcPath),
				ImportHistory:               initialization.tfvcImportHistory,
				ImportHistoryDurationInDays: initialization.tfvcImportHistoryDurationInDays,
			},
		}, nil
	}
	params := &git.GitImportRequestParameters{
		GitSource: &git.GitImportGitSource{
			Url:       &initialization.sourceURL,
			Overwrite: initialization.sourceOverwrite,
		},
	}
	switch {
	case initialization.serviceConnectionID != "":
		endpointID, err := uuid.Parse(initialization.serviceConnectionID)
		if err != nil {
			return nil, fmt.Errorf("invalid service_connection_id %q: %w", initialization.serviceConnectionID, err)
		}
		params.ServiceEndpointId = &endpointID
		params.DeleteServiceEndpointAfterImportIsDone = boolOrDefault(initialization.deleteServiceEndpointAfterImport, false)
	case initialization.userName != "" || initialization.password != "":
		seName := fmt.Sprintf("Repository Import (%s)", uuid.New().String())
		projectUUID, err := uuid.Parse(projectID)
		if err != nil {
			return nil, fmt.Errorf("invalid project id %q: %w", projectID, err)
		}
		se, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(
			ctx,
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
							ProjectReference: &serviceendpoint.ProjectReference{Id: &projectUUID},
							Name:             &seName,
						},
					},
				},
			},
		)
		if err != nil {
			return nil, err
		}
		params.ServiceEndpointId = se.Id
		params.DeleteServiceEndpointAfterImportIsDone = boolOrDefault(initialization.deleteServiceEndpointAfterImport, true)
	}
	return params, nil
}

// boolOrDefault returns a pointer to the configured value, or to the default when unset.
func boolOrDefault(v *bool, def bool) *bool {
	if v == nil {
		return converter.Bool(def)
	}
	return converter.Bool(*v)
}

func (r *gitRepositoryResource) initializeRepository(ctx context.Context, initialization *repoInitializationMeta, repository *git.GitRepository, projectID string) error {
	if initialization == nil {
		return nil
	}
	isImport := strings.EqualFold(initialization.initType, string(RepoInitTypeValues.Import))
	if isImport && (strings.EqualFold(initialization.sourceType, sourceTypeGit) || strings.EqualFold(initialization.sourceType, sourceTypeTfvc)) {
		params, err := r.importParameters(ctx, initialization, projectID)
		if err != nil {
			return err
		}
		importRequest := git.GitImportRequest{Parameters: params, Repository: repository}
		_, importErr := r.client.GitReposClient.CreateImportRequest(ctx, git.CreateImportRequestArgs{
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
			// A cancelled apply still removes the repository it half made: the cleanup does not run
			// on the request's cancellation, only on its own bound.
			cleanup, done := utils.CleanupContext(ctx)
			defer done()
			cleanupErr := r.client.GitReposClient.DeleteRepository(cleanup, git.DeleteRepositoryArgs{
				RepositoryId: repository.Id,
			})
			if cleanupErr != nil {
				// Both failures are reported: the cleanup's must not hide why the import failed.
				return fmt.Errorf("Import repository in Azure DevOps: %+v ; removing the repository it created also failed: %+v", importErr, cleanupErr)
			}
			return fmt.Errorf("Import repository in Azure DevOps: %+v ", importErr)
		}
	}
	if strings.EqualFold(initialization.initType, string(RepoInitTypeValues.Clean)) {
		if err := initializeGitRepository(ctx, r.client, repository, repository.DefaultBranch); err != nil {
			return fmt.Errorf("initializing repository in Azure DevOps: %+v", err)
		}
	}
	return nil
}
