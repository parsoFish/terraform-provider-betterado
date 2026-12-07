//go:build all || taskagent_org_extras

package taskagent

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
)

var taskDefinitionTestID = uuid.MustParse("4ab0c6a4-0d68-4a0c-8e2a-d3f4a1d8f3a7")

// taskDefinitionTestAPI is a task definition as the service returns it.
func taskDefinitionTestAPI(name string, major, minor, patch int) *taskagent.TaskDefinition {
	id := taskDefinitionTestID
	return &taskagent.TaskDefinition{
		Id: &id, Name: converter.String(name), FriendlyName: converter.String(name + " task"),
		Description: converter.String("runs " + name), Category: converter.String("Utility"), Author: converter.String("Contoso"),
		DefinitionType: converter.String("task"), MinimumAgentVersion: converter.String("2.144.0"),
		InstanceNameFormat: converter.String(name + " $(message)"), IconUrl: converter.String("https://tasks.contoso.example/icon"),
		ServerOwned: converter.Bool(false), ContentsUploaded: converter.Bool(true), Preview: converter.Bool(false),
		Deprecated: converter.Bool(false), Disabled: converter.Bool(false),
		Version:    &taskagent.TaskVersion{Major: converter.Int(major), Minor: converter.Int(minor), Patch: converter.Int(patch), IsTest: converter.Bool(false)},
		RunsOn:     &[]string{"Agent", "DeploymentGroup"},
		Visibility: &[]string{"Build", "Release"},
	}
}

// orgExtrasStrings returns the elements of a list of strings.
func orgExtrasStrings(t *testing.T, l types.List) []string {
	t.Helper()
	out := make([]string, 0, len(l.Elements()))
	for _, e := range l.Elements() {
		s, ok := e.(types.String)
		require.True(t, ok)
		out = append(out, s.ValueString())
	}
	return out
}
