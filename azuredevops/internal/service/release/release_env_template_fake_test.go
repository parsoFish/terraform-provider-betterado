//go:build all || resource_release_definition_environment_template || data_release_definition_environment_template

package release

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseenvtemplate"
)

// releaseEnvTemplateFake is an in-memory releaseenvtemplate.Client. Each hook
// replaces the default behaviour; calls are recorded.
type releaseEnvTemplateFake struct {
	put     func(*releaseapi.ReleaseDefinitionEnvironmentTemplate) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error)
	get     func() (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error)
	list    func() (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error)
	deleted func() error

	puts     []*releaseapi.ReleaseDefinitionEnvironmentTemplate
	getCalls int
	deletes  []uuid.UUID
}

func (f *releaseEnvTemplateFake) CreateTemplate(_ context.Context, args releaseenvtemplate.CreateTemplateArgs) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	f.puts = append(f.puts, args.Template)
	return f.put(args.Template)
}

func (f *releaseEnvTemplateFake) GetTemplate(_ context.Context, _ releaseenvtemplate.GetTemplateArgs) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	f.getCalls++
	return f.get()
}

func (f *releaseEnvTemplateFake) ListTemplates(_ context.Context, _ releaseenvtemplate.ListTemplatesArgs) (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	return f.list()
}

func (f *releaseEnvTemplateFake) DeleteTemplate(_ context.Context, args releaseenvtemplate.DeleteTemplateArgs) error {
	f.deletes = append(f.deletes, *args.TemplateID)
	return f.deleted()
}

func (f *releaseEnvTemplateFake) UndeleteTemplate(context.Context, releaseenvtemplate.UndeleteTemplateArgs) (*releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
	return nil, errors.New("not used")
}

func releaseEnvTemplateNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String("VS402945: template does not exist")}
}

func releaseEnvTemplateTestResource(fake *releaseEnvTemplateFake) *releaseEnvTemplateResource {
	return &releaseEnvTemplateResource{client: &client.AggregatedClient{Ctx: context.Background(), ReleaseEnvTemplateClient: fake}}
}

func releaseEnvTemplateServerReply(id uuid.UUID, in *releaseapi.ReleaseDefinitionEnvironmentTemplate) *releaseapi.ReleaseDefinitionEnvironmentTemplate {
	iconTask := uuid.MustParse("497d490f-eea7-4f2b-ab94-48d9c1acdcb1")
	out := *in
	out.Id = &id
	out.CanDelete = converter.Bool(true)
	out.IsDeleted = converter.Bool(false)
	out.IconTaskId = &iconTask
	out.IconUri = converter.String("https://example.invalid/icon.png")
	return &out
}
