package taskagent

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// taskGroupExtras holds the read-only attributes of a task group that the
// resource and the data source expose alike. Scalars the service leaves out of
// a response are reported as their zero value ("" or false), the structured
// ones as a JSON document ("" when absent), so each attribute is always known.
type taskGroupExtras struct {
	AgentExecution         types.String
	Comment                types.String
	ContentsUploaded       types.Bool
	ContributionIdentifier types.String
	ContributionVersion    types.String
	CreatedBy              types.String
	CreatedOn              types.String
	DataSourceBindings     types.String
	Deleted                types.Bool
	Demands                types.String
	Deprecated             types.Bool
	Disabled               types.Bool
	Execution              types.String
	Groups                 types.String
	HelpMarkdown           types.String
	HelpURL                types.String
	HostType               types.String
	MinimumAgentVersion    types.String
	ModifiedBy             types.String
	ModifiedOn             types.String
	OutputVariables        types.String
	Owner                  types.String
	PackageLocation        types.String
	PackageType            types.String
	ParentDefinitionID     types.String
	PostJobExecution       types.String
	PreJobExecution        types.String
	Preview                types.Bool
	ReleaseNotes           types.String
	Restrictions           types.String
	Satisfies              types.List
	ServerOwned            types.Bool
	ShowEnvironmentVars    types.Bool
	SourceDefinitions      types.String
	SourceLocation         types.String
	Visibility             types.List
}

// taskGroupExtrasFrom reads the read-only attributes from an API task group.
func taskGroupExtrasFrom(tg *taskagent.TaskGroup) (taskGroupExtras, diag.Diagnostics) {
	var diags diag.Diagnostics
	jsonOf := func(attribute string, present bool, v interface{}) types.String {
		if !present {
			return types.StringValue("")
		}
		s, err := taskGroupJSONString(v)
		if err != nil {
			diags.AddError("Error encoding task group "+attribute, err.Error())
		}
		return types.StringValue(s)
	}

	extras := taskGroupExtras{
		Comment:                types.StringValue(converter.ToString(tg.Comment, "")),
		ContentsUploaded:       types.BoolValue(converter.ToBool(tg.ContentsUploaded, false)),
		ContributionIdentifier: types.StringValue(converter.ToString(tg.ContributionIdentifier, "")),
		ContributionVersion:    types.StringValue(converter.ToString(tg.ContributionVersion, "")),
		CreatedBy:              types.StringValue(taskGroupIdentityName(tg.CreatedBy)),
		CreatedOn:              types.StringValue(taskGroupTimestamp(tg.CreatedOn)),
		Deleted:                types.BoolValue(converter.ToBool(tg.Deleted, false)),
		Deprecated:             types.BoolValue(converter.ToBool(tg.Deprecated, false)),
		Disabled:               types.BoolValue(converter.ToBool(tg.Disabled, false)),
		HelpMarkdown:           types.StringValue(converter.ToString(tg.HelpMarkDown, "")),
		HelpURL:                types.StringValue(converter.ToString(tg.HelpUrl, "")),
		HostType:               types.StringValue(converter.ToString(tg.HostType, "")),
		MinimumAgentVersion:    types.StringValue(converter.ToString(tg.MinimumAgentVersion, "")),
		ModifiedBy:             types.StringValue(taskGroupIdentityName(tg.ModifiedBy)),
		ModifiedOn:             types.StringValue(taskGroupTimestamp(tg.ModifiedOn)),
		Owner:                  types.StringValue(converter.ToString(tg.Owner, "")),
		PackageLocation:        types.StringValue(converter.ToString(tg.PackageLocation, "")),
		PackageType:            types.StringValue(converter.ToString(tg.PackageType, "")),
		ParentDefinitionID:     types.StringValue(taskGroupIDString(tg.ParentDefinitionId)),
		Preview:                types.BoolValue(converter.ToBool(tg.Preview, false)),
		ReleaseNotes:           types.StringValue(converter.ToString(tg.ReleaseNotes, "")),
		ServerOwned:            types.BoolValue(converter.ToBool(tg.ServerOwned, false)),
		ShowEnvironmentVars:    types.BoolValue(converter.ToBool(tg.ShowEnvironmentVariables, false)),
		SourceLocation:         types.StringValue(converter.ToString(tg.SourceLocation, "")),
		Satisfies:              taskGroupStringList(tg.Satisfies),
		Visibility:             taskGroupStringList(tg.Visibility),
	}
	extras.AgentExecution = jsonOf("agent_execution", tg.AgentExecution != nil, tg.AgentExecution)
	extras.DataSourceBindings = jsonOf("data_source_bindings", tg.DataSourceBindings != nil, tg.DataSourceBindings)
	extras.Demands = jsonOf("demands", tg.Demands != nil, tg.Demands)
	extras.Execution = jsonOf("execution", tg.Execution != nil, tg.Execution)
	extras.Groups = jsonOf("groups", tg.Groups != nil, tg.Groups)
	extras.OutputVariables = jsonOf("output_variables", tg.OutputVariables != nil, tg.OutputVariables)
	extras.PostJobExecution = jsonOf("post_job_execution", tg.PostJobExecution != nil, tg.PostJobExecution)
	extras.PreJobExecution = jsonOf("pre_job_execution", tg.PreJobExecution != nil, tg.PreJobExecution)
	extras.Restrictions = jsonOf("restrictions", tg.Restrictions != nil, tg.Restrictions)
	extras.SourceDefinitions = jsonOf("source_definitions", tg.SourceDefinitions != nil, tg.SourceDefinitions)
	return extras, diags
}

// taskGroupJSONString encodes a structured API value as a JSON document.
func taskGroupJSONString(v interface{}) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("marshal: %w", err)
	}
	return string(b), nil
}

// taskGroupStringList is a list of strings, empty when the service sends none.
func taskGroupStringList(values *[]string) types.List {
	elems := []attr.Value{}
	if values != nil {
		for _, v := range *values {
			elems = append(elems, types.StringValue(v))
		}
	}
	return types.ListValueMust(types.StringType, elems)
}

// taskGroupIDString is the string form of an optional id, "" when absent.
func taskGroupIDString(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// taskGroupIdentityName is the display name of an identity, "" when absent.
func taskGroupIdentityName(id *webapi.IdentityRef) string {
	if id == nil {
		return ""
	}
	return converter.ToString(id.DisplayName, "")
}

// taskGroupTimestamp formats an API timestamp as RFC 3339 in UTC, "" when absent.
func taskGroupTimestamp(t *azuredevops.Time) string {
	if t == nil {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339)
}

// applyTo copies the read-only attributes onto the resource model.
func (e taskGroupExtras) applyTo(m *taskGroupModel) {
	m.AgentExecution = e.AgentExecution
	m.Comment = e.Comment
	m.ContentsUploaded = e.ContentsUploaded
	m.ContributionIdentifier = e.ContributionIdentifier
	m.ContributionVersion = e.ContributionVersion
	m.CreatedBy = e.CreatedBy
	m.CreatedOn = e.CreatedOn
	m.DataSourceBindings = e.DataSourceBindings
	m.Deleted = e.Deleted
	m.Demands = e.Demands
	m.Deprecated = e.Deprecated
	m.Disabled = e.Disabled
	m.Execution = e.Execution
	m.Groups = e.Groups
	m.HelpMarkdown = e.HelpMarkdown
	m.HelpURL = e.HelpURL
	m.HostType = e.HostType
	m.MinimumAgentVersion = e.MinimumAgentVersion
	m.ModifiedBy = e.ModifiedBy
	m.ModifiedOn = e.ModifiedOn
	m.OutputVariables = e.OutputVariables
	m.Owner = e.Owner
	m.PackageLocation = e.PackageLocation
	m.PackageType = e.PackageType
	m.ParentDefinitionID = e.ParentDefinitionID
	m.PostJobExecution = e.PostJobExecution
	m.PreJobExecution = e.PreJobExecution
	m.Preview = e.Preview
	m.ReleaseNotes = e.ReleaseNotes
	m.Restrictions = e.Restrictions
	m.Satisfies = e.Satisfies
	m.ServerOwned = e.ServerOwned
	m.SourceDefinitions = e.SourceDefinitions
	m.SourceLocation = e.SourceLocation
	m.Visibility = e.Visibility
	m.ShowEnvironmentVars = e.ShowEnvironmentVars
}

// applyToData copies the read-only attributes onto the data source model.
func (e taskGroupExtras) applyToData(m *taskGroupDataModel) {
	m.AgentExecution = e.AgentExecution
	m.Comment = e.Comment
	m.ContentsUploaded = e.ContentsUploaded
	m.ContributionIdentifier = e.ContributionIdentifier
	m.ContributionVersion = e.ContributionVersion
	m.CreatedBy = e.CreatedBy
	m.CreatedOn = e.CreatedOn
	m.DataSourceBindings = e.DataSourceBindings
	m.Deleted = e.Deleted
	m.Demands = e.Demands
	m.Deprecated = e.Deprecated
	m.Disabled = e.Disabled
	m.Execution = e.Execution
	m.Groups = e.Groups
	m.HelpMarkdown = e.HelpMarkdown
	m.HelpURL = e.HelpURL
	m.HostType = e.HostType
	m.MinimumAgentVersion = e.MinimumAgentVersion
	m.ModifiedBy = e.ModifiedBy
	m.ModifiedOn = e.ModifiedOn
	m.OutputVariables = e.OutputVariables
	m.Owner = e.Owner
	m.PackageLocation = e.PackageLocation
	m.PackageType = e.PackageType
	m.ParentDefinitionID = e.ParentDefinitionID
	m.PostJobExecution = e.PostJobExecution
	m.PreJobExecution = e.PreJobExecution
	m.Preview = e.Preview
	m.ReleaseNotes = e.ReleaseNotes
	m.Restrictions = e.Restrictions
	m.Satisfies = e.Satisfies
	m.ServerOwned = e.ServerOwned
	m.SourceDefinitions = e.SourceDefinitions
	m.SourceLocation = e.SourceLocation
	m.Visibility = e.Visibility
	m.ShowEnvironmentVars = e.ShowEnvironmentVars
}
