package pipelines

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoBuild "github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The Pipelines v2 route (_apis/pipelines/{id}) answers PATCH with "The requested resource does
// not support http method 'PATCH'": a pipeline cannot be updated through it. Every pipeline is
// backed by a build definition with the same id (deletePipeline relies on the same fact), so an
// update is a read-modify-write of that definition.

// pipelineWait bounds how long Update waits for the pipeline route to serve what the definition
// write produced: the pause between reads and the total time.
type pipelineWait struct {
	timeout  time.Duration
	interval time.Duration
}

// pipelineReadAfterWrite is the wait Update uses.
var pipelineReadAfterWrite pipelineWait // zero values: the retry package's defaults

const (
	// pipelineStaleRevisionTypeKey is the TypeKey the service returns when an update carries an
	// out-of-date definition revision.
	pipelineStaleRevisionTypeKey = "CannotUpdateStaleDefinitionException"

	// pipelineYAMLFilenameKey is the key of the YAML path inside a yaml build definition's process.
	pipelineYAMLFilenameKey = "yamlFilename"
)

// isPipelineConcurrencyConflict reports whether err is the service rejecting an update because
// the revision it carried is out of date: HTTP 409 or 412, or the stale-definition TypeKey.
// Validation, permission and every other failure is not a conflict and must not be retried.
func isPipelineConcurrencyConflict(err error) bool {
	var wrapped azuredevops.WrappedError
	if errors.As(err, &wrapped) {
		return pipelineWrappedErrorIsConflict(wrapped)
	}
	var wrappedPtr *azuredevops.WrappedError
	if errors.As(err, &wrappedPtr) && wrappedPtr != nil {
		return pipelineWrappedErrorIsConflict(*wrappedPtr)
	}
	return false
}

func pipelineWrappedErrorIsConflict(wrapped azuredevops.WrappedError) bool {
	if wrapped.StatusCode != nil &&
		(*wrapped.StatusCode == http.StatusConflict || *wrapped.StatusCode == http.StatusPreconditionFailed) {
		return true
	}
	return wrapped.TypeKey != nil && *wrapped.TypeKey == pipelineStaleRevisionTypeKey
}

// pipelineApplyPlanToDefinition writes the planned name, folder and (when it changed) YAML path
// onto the pipeline's backing build definition.
func pipelineApplyPlanToDefinition(def *adoBuild.BuildDefinition, state, plan pipelineModel) error {
	name := plan.Name.ValueString()
	folder := plan.Folder.ValueString()
	def.Name = &name
	def.Path = &folder

	if plan.YAMLPath.IsNull() || plan.YAMLPath.IsUnknown() || plan.YAMLPath.Equal(state.YAMLPath) {
		return nil
	}
	process, ok := def.Process.(map[string]interface{})
	if !ok {
		return fmt.Errorf("the backing build definition has no yaml process, so yaml_path cannot be changed in place")
	}
	// Copy the process so the definition returned by the read is not modified through the alias.
	updated := make(map[string]interface{}, len(process))
	for key, value := range process {
		updated[key] = value
	}
	updated[pipelineYAMLFilenameKey] = plan.YAMLPath.ValueString()
	def.Process = updated
	return nil
}

// updatePipeline updates the pipeline through its backing build definition. A revision conflict is
// the one error worth retrying: it re-reads the definition and resubmits once. Every other error is
// returned as it came; a failed retry reports both attempts. The service is eventually consistent
// after the write, so the returned state is read from the pipeline route only once it serves the
// written revision.
func updatePipeline(ctx context.Context, build adoBuild.Client, pipelines adoPipelines.Client, project string, pipelineID int, state, plan pipelineModel, wait pipelineWait) (*adoPipelines.Pipeline, error) {
	attempt := func() (*adoBuild.BuildDefinition, error) {
		def, err := build.GetDefinition(ctx, adoBuild.GetDefinitionArgs{Project: &project, DefinitionId: &pipelineID})
		if err != nil {
			return nil, fmt.Errorf("reading the build definition behind pipeline %d: %w", pipelineID, err)
		}
		if err := pipelineApplyPlanToDefinition(def, state, plan); err != nil {
			return nil, err
		}
		return build.UpdateDefinition(ctx, adoBuild.UpdateDefinitionArgs{Definition: def, Project: &project, DefinitionId: &pipelineID})
	}

	written, err := attempt()
	if err != nil {
		if !isPipelineConcurrencyConflict(err) {
			return nil, err
		}
		var retryErr error
		written, retryErr = attempt()
		if retryErr != nil {
			return nil, fmt.Errorf("updating pipeline %d failed after a revision conflict (first attempt: %v): %w", pipelineID, err, retryErr)
		}
	}
	if written == nil {
		return nil, fmt.Errorf("updating pipeline %d: the service returned no definition", pipelineID)
	}

	return waitForPipeline(ctx, pipelines, project, pipelineID, wait.timeout, wait.interval,
		func(p *adoPipelines.Pipeline) bool { return pipelineReflectsWrite(p, written, plan) })
}

// pipelineReflectsWrite reports whether a pipeline read shows the write that produced the definition.
func pipelineReflectsWrite(p *adoPipelines.Pipeline, written *adoBuild.BuildDefinition, plan pipelineModel) bool {
	if p.Name == nil || *p.Name != plan.Name.ValueString() {
		return false
	}
	if p.Folder == nil || *p.Folder != plan.Folder.ValueString() {
		return false
	}
	if written.Revision != nil && (p.Revision == nil || *p.Revision < *written.Revision) {
		return false
	}
	if path, ok := pipelineConfiguredPath(p); ok && !plan.YAMLPath.IsNull() && !plan.YAMLPath.IsUnknown() {
		return pipelinePathsEquivalent(path, plan.YAMLPath.ValueString())
	}
	return true
}

// waitForPipeline reads the pipeline until reflects accepts it, the timeout passes or ctx ends.
func waitForPipeline(ctx context.Context, pipelines adoPipelines.Client, project string, pipelineID int, timeout, interval time.Duration, reflects func(*adoPipelines.Pipeline) bool) (*adoPipelines.Pipeline, error) {
	pipeline, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("pipeline %d to show the update", pipelineID),
		Timeout:  timeout,
		Interval: interval,
	}, func(ctx context.Context) (*adoPipelines.Pipeline, bool, error) {
		pipeline, err := pipelines.GetPipeline(ctx, adoPipelines.GetPipelineArgs{Project: &project, PipelineId: &pipelineID})
		if err != nil {
			return nil, false, fmt.Errorf("reading pipeline %d after update: %w", pipelineID, err)
		}
		return pipeline, reflects(pipeline), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("pipeline %d still shows its old state %s after the update was accepted", pipelineID, t.Timeout)
		})
	}
	return pipeline, nil
}
