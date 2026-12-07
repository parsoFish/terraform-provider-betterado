package release

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSource = &releaseDefinitionsDataSource{}

// releaseDefinitionsDataSource is the terraform-plugin-framework data source for
// betterado_release_definitions (list).
type releaseDefinitionsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDefinitionsDataSource returns a new framework data source for betterado_release_definitions.
func NewReleaseDefinitionsDataSource() datasource.DataSource {
	return &releaseDefinitionsDataSource{}
}

// releaseDefinitionsDataModel is the tfsdk model for the data source.
type releaseDefinitionsDataModel struct {
	ID                           types.String            `tfsdk:"id"`
	ProjectID                    types.String            `tfsdk:"project_id"`
	Path                         types.String            `tfsdk:"path"`
	Name                         types.String            `tfsdk:"name"`
	Top                          types.Int64             `tfsdk:"top"`
	ContinuationToken            types.String            `tfsdk:"continuation_token"`
	QueryOrder                   types.String            `tfsdk:"query_order"`
	Expand                       types.Set               `tfsdk:"expand"`
	ArtifactType                 types.String            `tfsdk:"artifact_type"`
	ArtifactSourceID             types.String            `tfsdk:"artifact_source_id"`
	IsExactNameMatch             types.Bool              `tfsdk:"is_exact_name_match"`
	TagFilter                    types.Set               `tfsdk:"tag_filter"`
	PropertyFilters              types.Set               `tfsdk:"property_filters"`
	DefinitionIDFilter           types.Set               `tfsdk:"definition_id_filter"`
	IsDeleted                    types.Bool              `tfsdk:"is_deleted"`
	SearchTextContainsFolderName types.Bool              `tfsdk:"search_text_contains_folder_name"`
	NextContinuationToken        types.String            `tfsdk:"next_continuation_token"`
	ReleaseDefinitions           []releaseDefinitionItem `tfsdk:"release_definitions"`
}

func (d *releaseDefinitionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definitions"
}

func (d *releaseDefinitionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// releaseDefinitionsStrings reads a set of strings, sorted so the request and the id are stable.
func releaseDefinitionsStrings(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var out []string
	diags := set.ElementsAs(ctx, &out, false)
	sort.Strings(out)
	return out, diags
}

// releaseDefinitionsArgs builds the first request of the list from the configuration.
func releaseDefinitionsArgs(ctx context.Context, model releaseDefinitionsDataModel) (releaseapi.GetReleaseDefinitionsArgs, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()
	args := releaseapi.GetReleaseDefinitionsArgs{Project: &projectID}

	if v := model.Path.ValueString(); v != "" {
		args.Path = &v
	}
	if v := model.Name.ValueString(); v != "" {
		args.SearchText = &v
	}
	if !model.Top.IsNull() {
		top := int(model.Top.ValueInt64())
		args.Top = &top
	}
	if v := model.ContinuationToken.ValueString(); v != "" {
		args.ContinuationToken = &v
	}
	if v := model.QueryOrder.ValueString(); v != "" {
		order := releaseapi.ReleaseDefinitionQueryOrder(v)
		args.QueryOrder = &order
	}
	if v := model.ArtifactType.ValueString(); v != "" {
		args.ArtifactType = &v
	}
	if v := model.ArtifactSourceID.ValueString(); v != "" {
		args.ArtifactSourceId = &v
	}
	if !model.IsExactNameMatch.IsNull() {
		args.IsExactNameMatch = model.IsExactNameMatch.ValueBoolPointer()
	}
	if !model.IsDeleted.IsNull() {
		args.IsDeleted = model.IsDeleted.ValueBoolPointer()
	}
	if !model.SearchTextContainsFolderName.IsNull() {
		args.SearchTextContainsFolderName = model.SearchTextContainsFolderName.ValueBoolPointer()
	}

	expand, d := releaseDefinitionsStrings(ctx, model.Expand)
	diags.Append(d...)
	if model.Expand.IsNull() {
		// The nested attributes are computed from the list, so by default every collection is read.
		expand = releaseDefinitionsExpands()[1:]
		sort.Strings(expand)
	}
	if len(expand) > 0 {
		joined := releaseapi.ReleaseDefinitionExpands(strings.Join(expand, ","))
		args.Expand = &joined
	}

	tags, d := releaseDefinitionsStrings(ctx, model.TagFilter)
	diags.Append(d...)
	if len(tags) > 0 {
		args.TagFilter = &tags
	}
	props, d := releaseDefinitionsStrings(ctx, model.PropertyFilters)
	diags.Append(d...)
	if len(props) > 0 {
		args.PropertyFilters = &props
	}
	if !model.DefinitionIDFilter.IsNull() && !model.DefinitionIDFilter.IsUnknown() {
		var ids []int64
		diags.Append(model.DefinitionIDFilter.ElementsAs(ctx, &ids, false)...)
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		strs := make([]string, 0, len(ids))
		for _, id := range ids {
			strs = append(strs, strconv.FormatInt(id, 10))
		}
		if len(strs) > 0 {
			args.DefinitionIdFilter = &strs
		}
	}
	return args, diags
}

// readPages reads the list. With top set the caller is paging, so one page is
// read and its continuation token is returned; otherwise every page is read until the service
// stops returning a token, so a project with many definitions is never silently truncated.
func (d *releaseDefinitionsDataSource) readPages(ctx context.Context, args releaseapi.GetReleaseDefinitionsArgs) ([]releaseapi.ReleaseDefinition, string, error) {
	var defs []releaseapi.ReleaseDefinition
	seen := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		page, err := d.client.ReleaseClient.GetReleaseDefinitions(d.client.Ctx, args)
		if err != nil {
			return nil, "", err
		}
		if page == nil {
			return defs, "", nil
		}
		defs = append(defs, page.Value...)
		token := page.ContinuationToken
		if args.Top != nil || token == "" {
			return defs, token, nil
		}
		if seen[token] {
			return nil, "", fmt.Errorf("the service returned the continuation token %q twice; refusing to loop", token)
		}
		seen[token] = true
		args.ContinuationToken = &token
	}
}

// releaseDefinitionsID computes the data source id from the filters. A configuration that uses
// none of the newer filters hashes exactly what it always did, so existing ids do not change.
func releaseDefinitionsID(model releaseDefinitionsDataModel, args releaseapi.GetReleaseDefinitionsArgs) string {
	key := model.ProjectID.ValueString() + ":" + model.Path.ValueString() + ":" + model.Name.ValueString()
	var extras []string
	add := func(name, value string) { extras = append(extras, name+"="+value) }
	if args.Top != nil {
		add("top", strconv.Itoa(*args.Top))
	}
	if args.ContinuationToken != nil {
		add("continuation_token", *args.ContinuationToken)
	}
	if args.QueryOrder != nil {
		add("query_order", string(*args.QueryOrder))
	}
	if !model.Expand.IsNull() && args.Expand != nil {
		add("expand", string(*args.Expand))
	}
	if args.ArtifactType != nil {
		add("artifact_type", *args.ArtifactType)
	}
	if args.ArtifactSourceId != nil {
		add("artifact_source_id", *args.ArtifactSourceId)
	}
	if args.IsExactNameMatch != nil {
		add("is_exact_name_match", strconv.FormatBool(*args.IsExactNameMatch))
	}
	if args.TagFilter != nil {
		add("tag_filter", strings.Join(*args.TagFilter, ","))
	}
	if args.PropertyFilters != nil {
		add("property_filters", strings.Join(*args.PropertyFilters, ","))
	}
	if args.DefinitionIdFilter != nil {
		add("definition_id_filter", strings.Join(*args.DefinitionIdFilter, ","))
	}
	if args.IsDeleted != nil {
		add("is_deleted", strconv.FormatBool(*args.IsDeleted))
	}
	if args.SearchTextContainsFolderName != nil {
		add("search_text_contains_folder_name", strconv.FormatBool(*args.SearchTextContainsFolderName))
	}
	if len(extras) > 0 {
		key += ":" + strings.Join(extras, ";")
	}
	h := sha1.New()
	h.Write([]byte(key)) //nolint:errcheck
	return "release-definitions#" + base64.URLEncoding.EncodeToString(h.Sum(nil))
}

func (d *releaseDefinitionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definitions data source Read: provider client not configured")
		return
	}

	var model releaseDefinitionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	args, diags := releaseDefinitionsArgs(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	defs, nextToken, err := d.readPages(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release definitions for project %s: %+v", projectID, err))
		return
	}

	items := make([]releaseDefinitionItem, 0, len(defs))
	for _, def := range defs {
		item, err := flattenReleaseDefinitionItem(def)
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release definitions for project %s: %+v", projectID, err))
			return
		}
		items = append(items, item)
	}
	model.ReleaseDefinitions = items
	model.NextContinuationToken = types.StringNull()
	if nextToken != "" {
		model.NextContinuationToken = types.StringValue(nextToken)
	}

	// Ensure optional computed fields are set.
	if model.Path.IsNull() || model.Path.IsUnknown() {
		model.Path = types.StringValue(model.Path.ValueString())
	}
	if model.Name.IsNull() || model.Name.IsUnknown() {
		model.Name = types.StringValue(model.Name.ValueString())
	}
	model.ID = types.StringValue(releaseDefinitionsID(model, args))

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
