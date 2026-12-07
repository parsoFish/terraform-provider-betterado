package taskagent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// taskDefinitionCoreModel holds the attributes the betterado_task_definition
// resource and data source share. Every one is read from the service.
type taskDefinitionCoreModel struct {
	ID                  types.String `tfsdk:"id"`
	TaskID              types.String `tfsdk:"task_id"`
	Version             types.String `tfsdk:"version"`
	Name                types.String `tfsdk:"name"`
	FriendlyName        types.String `tfsdk:"friendly_name"`
	Description         types.String `tfsdk:"description"`
	Category            types.String `tfsdk:"category"`
	Author              types.String `tfsdk:"author"`
	DefinitionType      types.String `tfsdk:"definition_type"`
	HelpURL             types.String `tfsdk:"help_url"`
	HelpMarkdown        types.String `tfsdk:"help_markdown"`
	ReleaseNotes        types.String `tfsdk:"release_notes"`
	IconURL             types.String `tfsdk:"icon_url"`
	MinimumAgentVersion types.String `tfsdk:"minimum_agent_version"`
	InstanceNameFormat  types.String `tfsdk:"instance_name_format"`
	ServerOwned         types.Bool   `tfsdk:"server_owned"`
	ContentsUploaded    types.Bool   `tfsdk:"contents_uploaded"`
	Preview             types.Bool   `tfsdk:"preview"`
	Deprecated          types.Bool   `tfsdk:"deprecated"`
	Disabled            types.Bool   `tfsdk:"disabled"`
	RunsOn              types.List   `tfsdk:"runs_on"`
	Visibility          types.List   `tfsdk:"visibility"`
}

// taskDefinitionCoreStrings and friends list the shared attributes once, so the
// resource and the data source schemas cannot drift apart.
var (
	taskDefinitionCoreStrings = map[string]string{
		"name":                  "The name of the task.",
		"friendly_name":         "The friendly name of the task.",
		"description":           "The description of the task.",
		"category":              "The category of the task.",
		"author":                "The author of the task.",
		"definition_type":       "The definition type: `task` or `metaTask`.",
		"help_url":              "The help URL of the task.",
		"help_markdown":         "The help text of the task, in markdown.",
		"release_notes":         "The release notes of the task.",
		"icon_url":              "The URL of the icon of the task.",
		"minimum_agent_version": "The minimum agent version the task runs on.",
		"instance_name_format":  "The format of the name of a step that runs the task.",
	}
	taskDefinitionCoreBools = map[string]string{
		"server_owned":      "Whether the task is owned by the service (built in) rather than uploaded.",
		"contents_uploaded": "Whether the package of the task was uploaded.",
		"preview":           "Whether the task is a preview.",
		"deprecated":        "Whether the task is deprecated.",
		"disabled":          "Whether the task is disabled.",
	}
	taskDefinitionCoreLists = map[string]string{
		"runs_on":    "The kinds of agent the task runs on, for example `Agent` and `DeploymentGroup`.",
		"visibility": "Where the task is visible, for example `Build` and `Release`.",
	}
)

// taskDefinitionVersionString renders a task version as "major.minor.patch".
func taskDefinitionVersionString(v *taskagent.TaskVersion) string {
	if v == nil {
		return ""
	}
	n := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	return fmt.Sprintf("%d.%d.%d", n(v.Major), n(v.Minor), n(v.Patch))
}

// taskDefinitionVersionLess orders task versions by major, minor, patch.
func taskDefinitionVersionLess(a, b *taskagent.TaskVersion) bool {
	n := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	if a == nil || b == nil {
		return a == nil && b != nil
	}
	if n(a.Major) != n(b.Major) {
		return n(a.Major) < n(b.Major)
	}
	if n(a.Minor) != n(b.Minor) {
		return n(a.Minor) < n(b.Minor)
	}
	return n(a.Patch) < n(b.Patch)
}

// taskDefinitionLatest returns the highest-versioned definition.
func taskDefinitionLatest(defs []taskagent.TaskDefinition) (taskagent.TaskDefinition, bool) {
	if len(defs) == 0 {
		return taskagent.TaskDefinition{}, false
	}
	sorted := append([]taskagent.TaskDefinition(nil), defs...)
	sort.SliceStable(sorted, func(i, j int) bool { return taskDefinitionVersionLess(sorted[i].Version, sorted[j].Version) })
	return sorted[len(sorted)-1], true
}

// taskDefinitionStringList turns an optional list of strings into a list value:
// null when the service sent none.
func taskDefinitionStringList(ctx context.Context, in *[]string) (types.List, diag.Diagnostics) {
	if in == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, *in)
}

// taskDefinitionCoreFromAPI maps the shared attributes of a task definition.
func taskDefinitionCoreFromAPI(ctx context.Context, taskID uuid.UUID, def *taskagent.TaskDefinition) (taskDefinitionCoreModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	version := taskDefinitionVersionString(def.Version)
	runsOn, d := taskDefinitionStringList(ctx, def.RunsOn)
	diags.Append(d...)
	visibility, d := taskDefinitionStringList(ctx, def.Visibility)
	diags.Append(d...)
	return taskDefinitionCoreModel{
		ID:                  types.StringValue(taskID.String() + "/" + version),
		TaskID:              types.StringValue(taskID.String()),
		Version:             types.StringValue(version),
		Name:                orgExtrasString(def.Name),
		FriendlyName:        orgExtrasString(def.FriendlyName),
		Description:         orgExtrasString(def.Description),
		Category:            orgExtrasString(def.Category),
		Author:              orgExtrasString(def.Author),
		DefinitionType:      orgExtrasString(def.DefinitionType),
		HelpURL:             orgExtrasString(def.HelpUrl),
		HelpMarkdown:        orgExtrasString(def.HelpMarkDown),
		ReleaseNotes:        orgExtrasString(def.ReleaseNotes),
		IconURL:             orgExtrasString(def.IconUrl),
		MinimumAgentVersion: orgExtrasString(def.MinimumAgentVersion),
		InstanceNameFormat:  orgExtrasString(def.InstanceNameFormat),
		ServerOwned:         orgExtrasFlag(def.ServerOwned),
		ContentsUploaded:    orgExtrasFlag(def.ContentsUploaded),
		Preview:             orgExtrasFlag(def.Preview),
		Deprecated:          orgExtrasFlag(def.Deprecated),
		Disabled:            orgExtrasFlag(def.Disabled),
		RunsOn:              runsOn,
		Visibility:          visibility,
	}, diags
}

// taskDefinitionSplitID splits the "<task id>/<version>" id of a task definition.
func taskDefinitionSplitID(id string) (uuid.UUID, string, error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || parts[1] == "" {
		return uuid.Nil, "", fmt.Errorf("the id %q is not <task id>/<version>, for example 4ab0c6a4-0d68-4a0c-8e2a-d3f4a1d8f3a7/1.0.0", id)
	}
	taskID, err := uuid.Parse(parts[0])
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("the task id %q of %q is not a UUID: %w", parts[0], id, err)
	}
	return taskID, parts[1], nil
}

// taskDefinitionStringsOf converts a slice of arbitrary JSON values to strings:
// strings stay as they are, anything else is rendered as its JSON.
func taskDefinitionStringsOf(in *[]interface{}) ([]string, error) {
	if in == nil {
		return nil, nil
	}
	out := make([]string, 0, len(*in))
	for _, item := range *in {
		if s, ok := item.(string); ok {
			out = append(out, s)
			continue
		}
		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, fmt.Errorf("encoding a demand: %w", err)
		}
		out = append(out, string(encoded))
	}
	return out, nil
}

// taskDefinitionUUIDPattern accepts a task id in its canonical, dashed form.
const taskDefinitionUUIDPattern = `^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`

// taskDefinitionVersionPattern accepts "major.minor.patch".
const taskDefinitionVersionPattern = `^[0-9]+\.[0-9]+\.[0-9]+$`

// orgExtrasFlag reads a flag the service leaves out when it is false.
func orgExtrasFlag(p *bool) types.Bool {
	return types.BoolValue(p != nil && *p)
}
