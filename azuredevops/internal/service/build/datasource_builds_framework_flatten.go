package build

// datasource_builds_framework_flatten.go — maps API builds into the builds list of
// data.betterado_builds. Absent values are null, never an empty string.

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// buildsDataItem is one build in the builds list.
type buildsDataItem struct {
	ID                  types.Int64             `tfsdk:"id"`
	BuildNumber         types.String            `tfsdk:"build_number"`
	BuildNumberRevision types.Int64             `tfsdk:"build_number_revision"`
	Status              types.String            `tfsdk:"status"`
	Result              types.String            `tfsdk:"result"`
	Reason              types.String            `tfsdk:"reason"`
	Priority            types.String            `tfsdk:"priority"`
	SourceBranch        types.String            `tfsdk:"source_branch"`
	SourceVersion       types.String            `tfsdk:"source_version"`
	QueueTime           types.String            `tfsdk:"queue_time"`
	StartTime           types.String            `tfsdk:"start_time"`
	FinishTime          types.String            `tfsdk:"finish_time"`
	LastChangedDate     types.String            `tfsdk:"last_changed_date"`
	DefinitionID        types.Int64             `tfsdk:"definition_id"`
	DefinitionName      types.String            `tfsdk:"definition_name"`
	DefinitionPath      types.String            `tfsdk:"definition_path"`
	ProjectID           types.String            `tfsdk:"project_id"`
	RequestedFor        types.String            `tfsdk:"requested_for"`
	RequestedForID      types.String            `tfsdk:"requested_for_id"`
	RequestedBy         types.String            `tfsdk:"requested_by"`
	RequestedByID       types.String            `tfsdk:"requested_by_id"`
	RepositoryID        types.String            `tfsdk:"repository_id"`
	RepositoryType      types.String            `tfsdk:"repository_type"`
	RepositoryName      types.String            `tfsdk:"repository_name"`
	RepositoryURL       types.String            `tfsdk:"repository_url"`
	Tags                []types.String          `tfsdk:"tags"`
	TriggerInfo         map[string]types.String `tfsdk:"trigger_info"`
	TemplateParameters  map[string]types.String `tfsdk:"template_parameters"`
	Parameters          types.String            `tfsdk:"parameters"`
	KeepForever         types.Bool              `tfsdk:"keep_forever"`
	Deleted             types.Bool              `tfsdk:"deleted"`
	RetainedByRelease   types.Bool              `tfsdk:"retained_by_release"`
}

func buildsTimeValue(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func buildsStringMap(m *map[string]string) map[string]types.String {
	out := map[string]types.String{}
	if m == nil {
		return out
	}
	for k, v := range *m {
		out[k] = types.StringValue(v)
	}
	return out
}

func buildsIdentity(ref *webapi.IdentityRef) (name, id types.String) {
	if ref == nil {
		return types.StringNull(), types.StringNull()
	}
	return types.StringPointerValue(ref.DisplayName), types.StringPointerValue(ref.Id)
}

func buildsIntValue(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// flattenBuildsDataItem maps an API build into one list entry.
func flattenBuildsDataItem(b *build.Build) buildsDataItem {
	item := buildsDataItem{
		ID:                  buildsIntValue(b.Id),
		BuildNumber:         types.StringPointerValue(b.BuildNumber),
		BuildNumberRevision: buildsIntValue(b.BuildNumberRevision),
		Status:              types.StringNull(),
		Result:              types.StringNull(),
		Reason:              types.StringNull(),
		Priority:            types.StringNull(),
		SourceBranch:        types.StringPointerValue(b.SourceBranch),
		SourceVersion:       types.StringPointerValue(b.SourceVersion),
		QueueTime:           buildsTimeValue(b.QueueTime),
		StartTime:           buildsTimeValue(b.StartTime),
		FinishTime:          buildsTimeValue(b.FinishTime),
		LastChangedDate:     buildsTimeValue(b.LastChangedDate),
		DefinitionID:        types.Int64Null(),
		DefinitionName:      types.StringNull(),
		DefinitionPath:      types.StringNull(),
		ProjectID:           types.StringNull(),
		RepositoryID:        types.StringNull(),
		RepositoryType:      types.StringNull(),
		RepositoryName:      types.StringNull(),
		RepositoryURL:       types.StringNull(),
		Tags:                []types.String{},
		TriggerInfo:         buildsStringMap(b.TriggerInfo),
		TemplateParameters:  buildsStringMap(b.TemplateParameters),
		Parameters:          types.StringPointerValue(b.Parameters),
		KeepForever:         types.BoolPointerValue(b.KeepForever),
		Deleted:             types.BoolPointerValue(b.Deleted),
		RetainedByRelease:   types.BoolPointerValue(b.RetainedByRelease),
	}
	if b.Status != nil {
		item.Status = types.StringValue(string(*b.Status))
	}
	if b.Result != nil {
		item.Result = types.StringValue(string(*b.Result))
	}
	if b.Reason != nil {
		item.Reason = types.StringValue(string(*b.Reason))
	}
	if b.Priority != nil {
		item.Priority = types.StringValue(string(*b.Priority))
	}
	if d := b.Definition; d != nil {
		item.DefinitionID = buildsIntValue(d.Id)
		item.DefinitionName = types.StringPointerValue(d.Name)
		item.DefinitionPath = types.StringPointerValue(d.Path)
	}
	if b.Project != nil && b.Project.Id != nil {
		item.ProjectID = types.StringValue(b.Project.Id.String())
	}
	item.RequestedFor, item.RequestedForID = buildsIdentity(b.RequestedFor)
	item.RequestedBy, item.RequestedByID = buildsIdentity(b.RequestedBy)
	if r := b.Repository; r != nil {
		item.RepositoryID = types.StringPointerValue(r.Id)
		item.RepositoryType = types.StringPointerValue(r.Type)
		item.RepositoryName = types.StringPointerValue(r.Name)
		item.RepositoryURL = types.StringPointerValue(r.Url)
	}
	if b.Tags != nil {
		for _, tag := range *b.Tags {
			item.Tags = append(item.Tags, types.StringValue(tag))
		}
	}
	return item
}
