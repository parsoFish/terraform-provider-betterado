package release

import (
	"context"
	"crypto/sha1" //nolint:gosec // an identifier, not a security boundary
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &releasesDataSource{}
	_ datasource.DataSourceWithConfigure = &releasesDataSource{}
)

const (
	// releasesPageSize is the page size requested from the service when the
	// configuration does not ask for fewer releases.
	releasesPageSize = 100
	// releasesMaxPages bounds the continuation loop so a service that keeps
	// returning a token cannot hold a plan forever.
	releasesMaxPages = 1000
)

// releasesDataSource is the terraform-plugin-framework data source for
// betterado_releases: the release instances of a project, filtered.
type releasesDataSource struct {
	client *client.AggregatedClient
}

// NewReleasesDataSource returns a new framework data source for betterado_releases.
func NewReleasesDataSource() datasource.DataSource {
	return &releasesDataSource{}
}

// releasesItem is one release in the result list.
type releasesItem struct {
	ID                    types.Int64  `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Status                types.String `tfsdk:"status"`
	Reason                types.String `tfsdk:"reason"`
	Description           types.String `tfsdk:"description"`
	KeepForever           types.Bool   `tfsdk:"keep_forever"`
	CreatedOn             types.String `tfsdk:"created_on"`
	CreatedBy             types.String `tfsdk:"created_by"`
	ModifiedOn            types.String `tfsdk:"modified_on"`
	ModifiedBy            types.String `tfsdk:"modified_by"`
	ReleaseDefinitionID   types.Int64  `tfsdk:"release_definition_id"`
	ReleaseDefinitionName types.String `tfsdk:"release_definition_name"`
	ReleaseDefinitionPath types.String `tfsdk:"release_definition_path"`
	Tags                  types.List   `tfsdk:"tags"`
}

// releasesDataSourceModel is the tfsdk model for the data source.
type releasesDataSourceModel struct {
	ID                      types.String   `tfsdk:"id"`
	ProjectID               types.String   `tfsdk:"project_id"`
	DefinitionID            types.Int64    `tfsdk:"definition_id"`
	DefinitionEnvironmentID types.Int64    `tfsdk:"definition_environment_id"`
	SearchText              types.String   `tfsdk:"search_text"`
	CreatedBy               types.String   `tfsdk:"created_by"`
	Status                  types.String   `tfsdk:"status"`
	MinCreatedTime          types.String   `tfsdk:"min_created_time"`
	MaxCreatedTime          types.String   `tfsdk:"max_created_time"`
	QueryOrder              types.String   `tfsdk:"query_order"`
	Top                     types.Int64    `tfsdk:"top"`
	ArtifactTypeID          types.String   `tfsdk:"artifact_type_id"`
	SourceID                types.String   `tfsdk:"source_id"`
	ArtifactVersionID       types.String   `tfsdk:"artifact_version_id"`
	SourceBranchFilter      types.String   `tfsdk:"source_branch_filter"`
	IsDeleted               types.Bool     `tfsdk:"is_deleted"`
	TagFilter               types.List     `tfsdk:"tag_filter"`
	ReleaseIDFilter         types.List     `tfsdk:"release_id_filter"`
	Path                    types.String   `tfsdk:"path"`
	Releases                []releasesItem `tfsdk:"releases"`
}

func (d *releasesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_releases"
}

func (d *releasesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	atLeastOne := []validator.Int64{int64validator.AtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Reads the releases of an Azure DevOps project, optionally filtered. Every filter is optional; without one, all releases of the project are returned.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID computed from the project and the filters.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
			},
			"definition_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only releases of this release definition.",
				Validators:  atLeastOne,
			},
			"definition_environment_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only releases that have this release definition stage (environment).",
				Validators:  atLeastOne,
			},
			"search_text": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases whose name contains this text.",
			},
			"created_by": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases created by this identity (a unique name such as an e-mail address).",
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases with this status: `draft`, `active` or `abandoned`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(releaseapi.ReleaseStatusValues.Draft),
					string(releaseapi.ReleaseStatusValues.Active),
					string(releaseapi.ReleaseStatusValues.Abandoned),
				)},
			},
			"min_created_time": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases created at or after this time (RFC 3339).",
				Validators:  []validator.String{releasesRFC3339Validator{}},
			},
			"max_created_time": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases created at or before this time (RFC 3339).",
				Validators:  []validator.String{releasesRFC3339Validator{}},
			},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "The order of the result by creation date: `descending` (the service default) or `ascending`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(releaseapi.ReleaseQueryOrderValues.Descending),
					string(releaseapi.ReleaseQueryOrderValues.Ascending),
				)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of releases to return. Without it every matching release is returned.",
				Validators:  atLeastOne,
			},
			"artifact_type_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases with an artifact of this type, for example `Build`, `Git` or `GitHub`.",
			},
			"source_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases whose artifact has this unique source identifier, for example `<project id>:<build definition id>` for a build artifact.",
			},
			"artifact_version_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases with this artifact version, for example the build ID of a build artifact.",
			},
			"source_branch_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases whose artifact comes from this source branch.",
			},
			"is_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "When true, return the soft-deleted releases instead.",
			},
			"tag_filter": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only releases that carry these tags.",
			},
			"release_id_filter": schema.ListAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Only releases with these IDs.",
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Description: "Only releases whose definition is under this folder path.",
			},
			"releases": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The releases matching the filters.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                      schema.Int64Attribute{Computed: true, Description: "The ID of the release."},
						"name":                    schema.StringAttribute{Computed: true, Description: "The name of the release."},
						"status":                  schema.StringAttribute{Computed: true, Description: "The status of the release: `draft`, `active` or `abandoned`."},
						"reason":                  schema.StringAttribute{Computed: true, Description: "Why the release was created, for example `manual` or `continuousIntegration`."},
						"description":             schema.StringAttribute{Computed: true, Description: "The description of the release."},
						"keep_forever":            schema.BoolAttribute{Computed: true, Description: "Whether the release is excluded from retention policies."},
						"created_on":              schema.StringAttribute{Computed: true, Description: "When the release was created (RFC 3339)."},
						"created_by":              schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the release."},
						"modified_on":             schema.StringAttribute{Computed: true, Description: "When the release was last modified (RFC 3339)."},
						"modified_by":             schema.StringAttribute{Computed: true, Description: "The display name of the identity that last modified the release."},
						"release_definition_id":   schema.Int64Attribute{Computed: true, Description: "The ID of the release definition the release belongs to."},
						"release_definition_name": schema.StringAttribute{Computed: true, Description: "The name of the release definition the release belongs to."},
						"release_definition_path": schema.StringAttribute{Computed: true, Description: "The folder path of the release definition the release belongs to."},
						"tags": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The tags of the release.",
						},
					},
				},
			},
		},
	}
}

func (d *releasesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *releasesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_releases data source Read: provider client not configured")
		return
	}

	var model releasesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args, diags := expandReleasesArgs(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	releases, err := d.listReleases(ctx, args, model.Top)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading releases of project %s: %+v", model.ProjectID.ValueString(), err))
		return
	}

	items, diags := flattenReleases(ctx, releases)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Releases = items
	model.ID = types.StringValue(releasesID(&model))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listReleases follows the service's continuation token until every matching
// release (or `top` of them) has been read.
func (d *releasesDataSource) listReleases(ctx context.Context, args releaseapi.GetReleasesArgs, top types.Int64) ([]releaseapi.Release, error) {
	limit := 0
	if !top.IsNull() && !top.IsUnknown() {
		limit = int(top.ValueInt64())
	}

	var all []releaseapi.Release
	for page := 0; page < releasesMaxPages; page++ {
		pageSize := releasesPageSize
		if limit > 0 && limit-len(all) < pageSize {
			pageSize = limit - len(all)
		}
		args.Top = &pageSize

		result, err := d.client.ReleaseClient.GetReleases(ctx, args)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return all, nil
		}
		all = append(all, result.Value...)
		if limit > 0 && len(all) >= limit {
			return all[:limit], nil
		}
		if result.ContinuationToken == "" {
			return all, nil
		}
		token, err := strconv.Atoi(result.ContinuationToken)
		if err != nil {
			return nil, fmt.Errorf("the service returned a continuation token that is not a number: %q", result.ContinuationToken)
		}
		if args.ContinuationToken != nil && *args.ContinuationToken == token {
			return nil, fmt.Errorf("the service returned the continuation token %d twice", token)
		}
		args.ContinuationToken = &token
	}
	return nil, fmt.Errorf("more than %d pages of releases; narrow the filters or set top", releasesMaxPages)
}

// expandReleasesArgs maps the configured filters to the SDK arguments.
func expandReleasesArgs(ctx context.Context, model *releasesDataSourceModel) (releaseapi.GetReleasesArgs, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()
	args := releaseapi.GetReleasesArgs{Project: &projectID}

	args.DefinitionId = releasesInt(model.DefinitionID)
	args.DefinitionEnvironmentId = releasesInt(model.DefinitionEnvironmentID)
	args.SearchText = releasesString(model.SearchText)
	args.CreatedBy = releasesString(model.CreatedBy)
	if s := releasesString(model.Status); s != nil {
		status := releaseapi.ReleaseStatus(*s)
		args.StatusFilter = &status
	}
	for _, f := range []struct {
		in  types.String
		out **azuredevops.Time
		key string
	}{
		{model.MinCreatedTime, &args.MinCreatedTime, "min_created_time"},
		{model.MaxCreatedTime, &args.MaxCreatedTime, "max_created_time"},
	} {
		s := releasesString(f.in)
		if s == nil {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, *s)
		if err != nil {
			diags.AddError("Invalid "+f.key, fmt.Sprintf("%s %q is not an RFC 3339 time: %v", f.key, *s, err))
			continue
		}
		*f.out = &azuredevops.Time{Time: parsed}
	}
	if s := releasesString(model.QueryOrder); s != nil {
		order := releaseapi.ReleaseQueryOrder(*s)
		args.QueryOrder = &order
	}
	args.ArtifactTypeId = releasesString(model.ArtifactTypeID)
	args.SourceId = releasesString(model.SourceID)
	args.ArtifactVersionId = releasesString(model.ArtifactVersionID)
	args.SourceBranchFilter = releasesString(model.SourceBranchFilter)
	if !model.IsDeleted.IsNull() && !model.IsDeleted.IsUnknown() {
		deleted := model.IsDeleted.ValueBool()
		args.IsDeleted = &deleted
	}
	args.Path = releasesString(model.Path)

	if !model.TagFilter.IsNull() && !model.TagFilter.IsUnknown() {
		var tags []string
		diags.Append(model.TagFilter.ElementsAs(ctx, &tags, false)...)
		if len(tags) > 0 {
			args.TagFilter = &tags
		}
	}
	if !model.ReleaseIDFilter.IsNull() && !model.ReleaseIDFilter.IsUnknown() {
		var ids []int64
		diags.Append(model.ReleaseIDFilter.ElementsAs(ctx, &ids, false)...)
		if len(ids) > 0 {
			asInts := make([]int, len(ids))
			for i, id := range ids {
				asInts[i] = int(id)
			}
			args.ReleaseIdFilter = &asInts
		}
	}
	return args, diags
}

// flattenReleases maps the API releases to the nested result list; fields the
// service leaves out read as empty values, never null.
func flattenReleases(ctx context.Context, releases []releaseapi.Release) ([]releasesItem, diag.Diagnostics) {
	var diags diag.Diagnostics
	items := make([]releasesItem, 0, len(releases))
	for _, r := range releases {
		tags := []string{}
		if r.Tags != nil {
			tags = *r.Tags
		}
		tagList, d := types.ListValueFrom(ctx, types.StringType, tags)
		diags.Append(d...)

		item := releasesItem{
			ID:                    types.Int64Value(0),
			Name:                  types.StringValue(releaseWorkItemsStringOrEmpty(r.Name)),
			Status:                types.StringValue(""),
			Reason:                types.StringValue(""),
			Description:           types.StringValue(releaseWorkItemsStringOrEmpty(r.Description)),
			KeepForever:           types.BoolValue(r.KeepForever != nil && *r.KeepForever),
			CreatedOn:             types.StringValue(releasesTime(r.CreatedOn)),
			CreatedBy:             types.StringValue(releasesIdentityName(r.CreatedBy)),
			ModifiedOn:            types.StringValue(releasesTime(r.ModifiedOn)),
			ModifiedBy:            types.StringValue(releasesIdentityName(r.ModifiedBy)),
			ReleaseDefinitionID:   types.Int64Value(0),
			ReleaseDefinitionName: types.StringValue(""),
			ReleaseDefinitionPath: types.StringValue(""),
			Tags:                  tagList,
		}
		if r.Id != nil {
			item.ID = types.Int64Value(int64(*r.Id))
		}
		if r.Status != nil {
			item.Status = types.StringValue(string(*r.Status))
		}
		if r.Reason != nil {
			item.Reason = types.StringValue(string(*r.Reason))
		}
		if def := r.ReleaseDefinition; def != nil {
			if def.Id != nil {
				item.ReleaseDefinitionID = types.Int64Value(int64(*def.Id))
			}
			item.ReleaseDefinitionName = types.StringValue(releaseWorkItemsStringOrEmpty(def.Name))
			item.ReleaseDefinitionPath = types.StringValue(releaseWorkItemsStringOrEmpty(def.Path))
		}
		items = append(items, item)
	}
	return items, diags
}

// releasesID is a stable identifier over the project and every filter.
func releasesID(model *releasesDataSourceModel) string {
	h := sha1.New() //nolint:gosec // an identifier, not a security boundary
	fmt.Fprint(h, strings.Join([]string{
		model.ProjectID.String(),
		model.DefinitionID.String(), model.DefinitionEnvironmentID.String(), model.SearchText.String(), model.CreatedBy.String(),
		model.Status.String(), model.MinCreatedTime.String(), model.MaxCreatedTime.String(), model.QueryOrder.String(), model.Top.String(),
		model.ArtifactTypeID.String(), model.SourceID.String(), model.ArtifactVersionID.String(), model.SourceBranchFilter.String(),
		model.IsDeleted.String(), model.TagFilter.String(), model.ReleaseIDFilter.String(), model.Path.String(),
	}, "|"))
	return "releases#" + base64.URLEncoding.EncodeToString(h.Sum(nil))
}

func releasesInt(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := int(v.ValueInt64())
	return &i
}

func releasesString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	s := v.ValueString()
	return &s
}

func releasesTime(t *azuredevops.Time) string {
	if t == nil {
		return ""
	}
	return t.Time.Format(time.RFC3339)
}

func releasesIdentityName(ref *webapi.IdentityRef) string {
	if ref == nil {
		return ""
	}
	return releaseWorkItemsStringOrEmpty(ref.DisplayName)
}

// releasesRFC3339Validator rejects a string that is not an RFC 3339 time.
type releasesRFC3339Validator struct{}

func (releasesRFC3339Validator) Description(_ context.Context) string {
	return "value must be an RFC 3339 time, for example 2026-01-31T09:30:00Z"
}

func (v releasesRFC3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v releasesRFC3339Validator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid time", fmt.Sprintf("%s, got %q", v.Description(ctx), req.ConfigValue.ValueString()))
	}
}
