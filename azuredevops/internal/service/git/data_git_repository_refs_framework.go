package git

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitRepositoryRefsDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryRefsDataSource{}
)

const (
	gitRefsMaxTop = 1000
	// gitRefsMaxPages bounds the continuation-token loop so a service that keeps
	// returning a token cannot hold a plan forever.
	gitRefsMaxPages = 1000
)

// NewGitRepositoryRefsDataSource returns the betterado_git_repository_refs data source.
func NewGitRepositoryRefsDataSource() datasource.DataSource {
	return &gitRepositoryRefsDataSource{}
}

// gitRepositoryRefsDataSource lists the refs (branches, tags, other namespaces) of a repository.
type gitRepositoryRefsDataSource struct {
	client *client.AggregatedClient
}

type gitRepositoryRefsDataModel struct {
	ID                 types.String `tfsdk:"id"`
	RepositoryID       types.String `tfsdk:"repository_id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Filter             types.String `tfsdk:"filter"`
	FilterContains     types.String `tfsdk:"filter_contains"`
	Top                types.Int64  `tfsdk:"top"`
	PeelTags           types.Bool   `tfsdk:"peel_tags"`
	IncludeStatuses    types.Bool   `tfsdk:"include_statuses"`
	LatestStatusesOnly types.Bool   `tfsdk:"latest_statuses_only"`
	IncludeMyBranches  types.Bool   `tfsdk:"include_my_branches"`
	Refs               types.List   `tfsdk:"refs"`
}

var gitRefStatusAttrTypes = map[string]attr.Type{
	"state":                   types.StringType,
	"description":             types.StringType,
	"context_name":            types.StringType,
	"context_genre":           types.StringType,
	"target_url":              types.StringType,
	"status_id":               types.Int64Type,
	"created_by_id":           types.StringType,
	"created_by_display_name": types.StringType,
}

var gitRefAttrTypes = map[string]attr.Type{
	"name":                   types.StringType,
	"object_id":              types.StringType,
	"peeled_object_id":       types.StringType,
	"is_locked":              types.BoolType,
	"locked_by_display_name": types.StringType,
	"creator_id":             types.StringType,
	"creator_display_name":   types.StringType,
	"url":                    types.StringType,
	"statuses":               types.ListType{ElemType: types.ObjectType{AttrTypes: gitRefStatusAttrTypes}},
}

func (d *gitRepositoryRefsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_refs"
}

func (d *gitRepositoryRefsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the refs of a Git repository: branches, tags and other ref namespaces, with the object ID each points to.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The repository ID and the filters the listing was read with.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the repository.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project that holds the repository. Required when `repository_id` is a name.",
			},
			"filter": schema.StringAttribute{
				Optional:    true,
				Description: "Return only refs whose name, without the leading `refs/`, starts with this value, for example `heads/release` or `tags/`. Conflicts with `filter_contains` and `include_my_branches`.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("filter_contains"), path.MatchRoot("include_my_branches")),
				},
			},
			"filter_contains": schema.StringAttribute{
				Optional:    true,
				Description: "Return only refs whose name contains this value.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "Return at most this many refs (1 to 1000). When unset, every ref is returned.",
				Validators:  []validator.Int64{int64validator.Between(1, gitRefsMaxTop)},
			},
			"peel_tags": schema.BoolAttribute{
				Optional:    true,
				Description: "Populate `peeled_object_id` of annotated tags with the commit the tag points to.",
			},
			"include_statuses": schema.BoolAttribute{
				Optional:    true,
				Description: "Include up to the first 1000 commit statuses of each ref.",
			},
			"latest_statuses_only": schema.BoolAttribute{
				Optional:    true,
				Description: "Include only the tip commit's status of each ref. Requires `include_statuses`.",
				Validators:  []validator.Bool{boolvalidator.AlsoRequires(path.MatchRoot("include_statuses"))},
			},
			"include_my_branches": schema.BoolAttribute{
				Optional:    true,
				Description: "Return only the branches the calling identity owns or favourites, and the default branch. Conflicts with `filter`.",
			},
			"refs": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The refs found, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":                   schema.StringAttribute{Computed: true, Description: "The full ref name, for example `refs/heads/main`."},
						"object_id":              schema.StringAttribute{Computed: true, Description: "The SHA1 of the object the ref points to."},
						"peeled_object_id":       schema.StringAttribute{Computed: true, Description: "For an annotated tag with `peel_tags`, the SHA1 of the commit it points to; otherwise empty."},
						"is_locked":              schema.BoolAttribute{Computed: true, Description: "True when the ref is locked."},
						"locked_by_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity that locked the ref."},
						"creator_id":             schema.StringAttribute{Computed: true, Description: "The ID of the identity that created the ref."},
						"creator_display_name":   schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the ref."},
						"url":                    schema.StringAttribute{Computed: true, Description: "REST API URL of the ref."},
						"statuses": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The commit statuses of the ref; empty unless `include_statuses` is set.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"state":                   schema.StringAttribute{Computed: true, Description: "The state of the status, for example `succeeded`."},
									"description":             schema.StringAttribute{Computed: true, Description: "The description of the status."},
									"context_name":            schema.StringAttribute{Computed: true, Description: "The name of the status context."},
									"context_genre":           schema.StringAttribute{Computed: true, Description: "The genre of the status context."},
									"target_url":              schema.StringAttribute{Computed: true, Description: "URL with status details."},
									"status_id":               schema.Int64Attribute{Computed: true, Description: "The ID of the status."},
									"created_by_id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity that created the status."},
									"created_by_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the status."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *gitRepositoryRefsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitListingConfigure(req)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *gitRepositoryRefsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		gitListingNotConfigured(&resp.Diagnostics)
		return
	}
	var config gitRepositoryRefsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID := config.RepositoryID.ValueString()
	refs, err := gitRepositoryRefsFetch(ctx, d.client.GitReposClient, gitRepositoryRefsArgs(config))
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Refs not found", gitListingNotFoundHint("List refs", repoID, err))
			return
		}
		resp.Diagnostics.AddError("Error listing refs", fmt.Sprintf("Listing refs of repository %q failed: %v", repoID, err))
		return
	}

	list, diags := flattenGitRepositoryRefs(refs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := config
	state.ID = types.StringValue(fmt.Sprintf("%s:%s:%s", repoID, config.Filter.ValueString(), config.FilterContains.ValueString()))
	state.Refs = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// gitRepositoryRefsArgs builds the request from the configuration; unset options stay nil.
func gitRepositoryRefsArgs(config gitRepositoryRefsDataModel) git.GetRefsArgs {
	repoID := config.RepositoryID.ValueString()
	args := git.GetRefsArgs{
		RepositoryId: &repoID,
		Project:      gitListingProject(config.ProjectID.ValueString()),
	}
	if !config.Filter.IsNull() && !config.Filter.IsUnknown() {
		args.Filter = converter.String(config.Filter.ValueString())
	}
	if !config.FilterContains.IsNull() && !config.FilterContains.IsUnknown() {
		args.FilterContains = converter.String(config.FilterContains.ValueString())
	}
	if !config.Top.IsNull() && !config.Top.IsUnknown() {
		args.Top = converter.Int(int(config.Top.ValueInt64()))
	}
	for _, option := range []struct {
		flag   types.Bool
		target **bool
	}{
		{config.PeelTags, &args.PeelTags},
		{config.IncludeStatuses, &args.IncludeStatuses},
		{config.LatestStatusesOnly, &args.LatestStatusesOnly},
		{config.IncludeMyBranches, &args.IncludeMyBranches},
	} {
		if !option.flag.IsNull() && !option.flag.IsUnknown() {
			*option.target = converter.Bool(option.flag.ValueBool())
		}
	}
	return args
}

// gitRepositoryRefsFetch reads the refs. With Top set it makes one request; without it
// the function follows the continuation token until the service has no more pages.
func gitRepositoryRefsFetch(ctx context.Context, c git.Client, args git.GetRefsArgs) ([]git.GitRef, error) {
	var refs []git.GitRef
	for page := 0; page < gitRefsMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := c.GetRefs(ctx, args)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return refs, nil
		}
		refs = append(refs, result.Value...)
		if args.Top != nil || result.ContinuationToken == "" {
			return refs, nil
		}
		if args.ContinuationToken != nil && *args.ContinuationToken == result.ContinuationToken {
			return nil, fmt.Errorf("the service returned the continuation token %q twice", result.ContinuationToken)
		}
		token := result.ContinuationToken
		args.ContinuationToken = &token
	}
	return nil, fmt.Errorf("more than %d pages of refs: narrow the listing with filter or top", gitRefsMaxPages)
}

func gitRefIdentity(id *string, name *string) (string, string) {
	return converter.ToString(id, ""), converter.ToString(name, "")
}

// flattenGitRepositoryRefs maps API refs to the nested list.
func flattenGitRepositoryRefs(refs []git.GitRef) (types.List, diag.Diagnostics) {
	statusType := types.ObjectType{AttrTypes: gitRefStatusAttrTypes}
	values := make([]attr.Value, 0, len(refs))
	for _, ref := range refs {
		statuses := make([]attr.Value, 0)
		if ref.Statuses != nil {
			for _, status := range *ref.Statuses {
				statuses = append(statuses, flattenGitRefStatus(status))
			}
		}
		creatorID, creatorName := "", ""
		if ref.Creator != nil {
			creatorID, creatorName = gitRefIdentity(ref.Creator.Id, ref.Creator.DisplayName)
		}
		lockedBy := ""
		if ref.IsLockedBy != nil {
			lockedBy = converter.ToString(ref.IsLockedBy.DisplayName, "")
		}
		values = append(values, types.ObjectValueMust(gitRefAttrTypes, map[string]attr.Value{
			"name":                   types.StringValue(converter.ToString(ref.Name, "")),
			"object_id":              types.StringValue(converter.ToString(ref.ObjectId, "")),
			"peeled_object_id":       types.StringValue(converter.ToString(ref.PeeledObjectId, "")),
			"is_locked":              types.BoolValue(converter.ToBool(ref.IsLocked, false)),
			"locked_by_display_name": types.StringValue(lockedBy),
			"creator_id":             types.StringValue(creatorID),
			"creator_display_name":   types.StringValue(creatorName),
			"url":                    types.StringValue(converter.ToString(ref.Url, "")),
			"statuses":               types.ListValueMust(statusType, statuses),
		}))
	}
	return types.ListValue(types.ObjectType{AttrTypes: gitRefAttrTypes}, values)
}

func flattenGitRefStatus(status git.GitStatus) attr.Value {
	state := ""
	if status.State != nil {
		state = string(*status.State)
	}
	contextName, contextGenre := "", ""
	if status.Context != nil {
		contextName = converter.ToString(status.Context.Name, "")
		contextGenre = converter.ToString(status.Context.Genre, "")
	}
	statusID := int64(0)
	if status.Id != nil {
		statusID = int64(*status.Id)
	}
	byID, byName := "", ""
	if status.CreatedBy != nil {
		byID, byName = gitRefIdentity(status.CreatedBy.Id, status.CreatedBy.DisplayName)
	}
	return types.ObjectValueMust(gitRefStatusAttrTypes, map[string]attr.Value{
		"state":                   types.StringValue(state),
		"description":             types.StringValue(converter.ToString(status.Description, "")),
		"context_name":            types.StringValue(contextName),
		"context_genre":           types.StringValue(contextGenre),
		"target_url":              types.StringValue(converter.ToString(status.TargetUrl, "")),
		"status_id":               types.Int64Value(statusID),
		"created_by_id":           types.StringValue(byID),
		"created_by_display_name": types.StringValue(byName),
	})
}
