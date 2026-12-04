package build

// datasource_builds_framework_schema.go — schema of data.betterado_builds: the filters
// (GetBuilds query parameters) and the computed builds list.

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// buildsRFC3339Validator rejects a string that is not an RFC 3339 timestamp.
type buildsRFC3339Validator struct{}

func (buildsRFC3339Validator) Description(_ context.Context) string {
	return "value must be an RFC 3339 timestamp, for example 2026-01-02T03:04:05Z"
}

func (v buildsRFC3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (buildsRFC3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp",
			fmt.Sprintf("Attribute %s must be an RFC 3339 timestamp, got %q: %v", req.Path, req.ConfigValue.ValueString(), err))
	}
}

// The enum filters accept the values the SDK defines for them.
func buildsReasonValues() []string {
	v := build.BuildReasonValues
	return buildsStrings(v.None, v.Manual, v.IndividualCI, v.BatchedCI, v.Schedule, v.ScheduleForced, v.UserCreated,
		v.ValidateShelveset, v.CheckInShelveset, v.PullRequest, v.BuildCompletion, v.ResourceTrigger, v.Triggered, v.All)
}

func buildsStatusValues() []string {
	v := build.BuildStatusValues
	return buildsStrings(v.None, v.InProgress, v.Completed, v.Cancelling, v.Postponed, v.NotStarted, v.All)
}

func buildsResultValues() []string {
	v := build.BuildResultValues
	return buildsStrings(v.None, v.Succeeded, v.PartiallySucceeded, v.Failed, v.Canceled)
}

func buildsDeletedValues() []string {
	v := build.QueryDeletedOptionValues
	return buildsStrings(v.ExcludeDeleted, v.IncludeDeleted, v.OnlyDeleted)
}

func buildsQueryOrderValues() []string {
	v := build.BuildQueryOrderValues
	return buildsStrings(v.FinishTimeAscending, v.FinishTimeDescending, v.QueueTimeDescending, v.QueueTimeAscending,
		v.StartTimeDescending, v.StartTimeAscending)
}

func buildsStrings[T ~string](values ...T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

func buildsNonEmpty() []validator.String { return []validator.String{stringvalidator.LengthAtLeast(1)} }

func buildsIDSetAttribute(description string) schema.SetAttribute {
	return schema.SetAttribute{
		Optional:    true,
		ElementType: types.Int64Type,
		Description: description,
		Validators:  []validator.Set{setvalidator.ValueInt64sAre(int64validator.AtLeast(1))},
	}
}

func buildsDataSourceSchema() schema.Schema {
	return schema.Schema{
		Description: "Lists the builds of an Azure DevOps project, newest first by default, narrowed by the filters. " +
			"Every page the service returns is read, up to `top` builds when it is set.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID the builds were listed for.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project to list builds for.",
			},
			"definition_ids":  buildsIDSetAttribute("Only builds of these build definitions."),
			"queue_ids":       buildsIDSetAttribute("Only builds that ran against these agent queues."),
			"build_ids":       buildsIDSetAttribute("Only the builds with these IDs."),
			"build_number":    schema.StringAttribute{Optional: true, Validators: buildsNonEmpty(), Description: "Only builds with this build number. End it with `*` to match a prefix."},
			"min_time":        schema.StringAttribute{Optional: true, Validators: []validator.String{buildsRFC3339Validator{}}, Description: "Only builds that finished, started or were queued at or after this RFC 3339 time, depending on `query_order`."},
			"max_time":        schema.StringAttribute{Optional: true, Validators: []validator.String{buildsRFC3339Validator{}}, Description: "Only builds that finished, started or were queued at or before this RFC 3339 time, depending on `query_order`."},
			"requested_for":   schema.StringAttribute{Optional: true, Validators: buildsNonEmpty(), Description: "Only builds requested for this user (display name, unique name or ID)."},
			"reason_filter":   schema.StringAttribute{Optional: true, Validators: []validator.String{stringvalidator.OneOf(buildsReasonValues()...)}, Description: "Only builds with this reason, for example `manual`, `individualCI`, `pullRequest` or `schedule`."},
			"status_filter":   schema.StringAttribute{Optional: true, Validators: []validator.String{stringvalidator.OneOf(buildsStatusValues()...)}, Description: "Only builds with this status: " + buildsList(buildsStatusValues()) + "."},
			"result_filter":   schema.StringAttribute{Optional: true, Validators: []validator.String{stringvalidator.OneOf(buildsResultValues()...)}, Description: "Only builds with this result: " + buildsList(buildsResultValues()) + "."},
			"deleted_filter":  schema.StringAttribute{Optional: true, Validators: []validator.String{stringvalidator.OneOf(buildsDeletedValues()...)}, Description: "Whether to exclude, include or return only deleted builds: " + buildsList(buildsDeletedValues()) + "."},
			"query_order":     schema.StringAttribute{Optional: true, Validators: []validator.String{stringvalidator.OneOf(buildsQueryOrderValues()...)}, Description: "The order of the builds: " + buildsList(buildsQueryOrderValues()) + "."},
			"branch_name":     schema.StringAttribute{Optional: true, Validators: buildsNonEmpty(), Description: "Only builds of this branch, for example `refs/heads/main`."},
			"repository_id":   schema.StringAttribute{Optional: true, Validators: buildsNonEmpty(), Description: "Only builds of this repository. Set `repository_type` with it."},
			"repository_type": schema.StringAttribute{Optional: true, Validators: buildsNonEmpty(), Description: "Only builds of repositories of this type, for example `TfsGit` or `GitHub`."},
			"tag_filters": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only builds that carry every one of these tags.",
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The most builds to return. Unset, every matching build is returned.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"max_builds_per_definition": schema.Int64Attribute{
				Optional:    true,
				Description: "The most builds to return for any one build definition.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"builds": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The matching builds, in the order the service returned them. Empty when none match.",
				NestedObject: schema.NestedAttributeObject{Attributes: buildsItemAttributes()},
			},
		},
	}
}

func buildsList(values []string) string {
	out := ""
	for i, v := range values {
		if i > 0 {
			out += ", "
		}
		out += "`" + v + "`"
	}
	return out
}

func buildsItemAttributes() map[string]schema.Attribute {
	str := func(d string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: d} }
	return map[string]schema.Attribute{
		"id":                    schema.Int64Attribute{Computed: true, Description: "The build ID."},
		"build_number":          str("The build number (name) of the build."),
		"build_number_revision": schema.Int64Attribute{Computed: true, Description: "The revision of the build number."},
		"status":                str("The status of the build, for example `inProgress` or `completed`."),
		"result":                str("The result of the build, for example `succeeded` or `failed`. Null until the build completes."),
		"reason":                str("The reason the build was created, for example `manual` or `individualCI`."),
		"priority":              str("The priority of the build."),
		"source_branch":         str("The branch the build ran against."),
		"source_version":        str("The commit the build ran against."),
		"queue_time":            str("When the build was queued, as an RFC 3339 timestamp."),
		"start_time":            str("When the build started, as an RFC 3339 timestamp. Null until it starts."),
		"finish_time":           str("When the build finished, as an RFC 3339 timestamp. Null until it finishes."),
		"last_changed_date":     str("When the build last changed, as an RFC 3339 timestamp."),
		"definition_id":         schema.Int64Attribute{Computed: true, Description: "The ID of the build definition the build belongs to."},
		"definition_name":       str("The name of the build definition."),
		"definition_path":       str("The folder path of the build definition."),
		"project_id":            str("The ID of the project the build belongs to."),
		"requested_for":         str("The display name of the identity the build was queued for."),
		"requested_for_id":      str("The ID of the identity the build was queued for."),
		"requested_by":          str("The display name of the identity that queued the build."),
		"requested_by_id":       str("The ID of the identity that queued the build."),
		"repository_id":         str("The ID of the repository the build ran against."),
		"repository_type":       str("The type of the repository, for example `TfsGit` or `GitHub`."),
		"repository_name":       str("The name of the repository."),
		"repository_url":        str("The URL of the repository."),
		"tags":                  schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The tags of the build."},
		"trigger_info":          schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Source-provider specific information about what triggered the build."},
		"template_parameters":   schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The template parameters the build was queued with."},
		"parameters":            str("The parameters the build was queued with, as a JSON string."),
		"keep_forever":          schema.BoolAttribute{Computed: true, Description: "Whether the build is retained indefinitely."},
		"deleted":               schema.BoolAttribute{Computed: true, Description: "Whether the build has been deleted (listed only with `deleted_filter`)."},
		"retained_by_release":   schema.BoolAttribute{Computed: true, Description: "Whether a release retains the build."},
	}
}
