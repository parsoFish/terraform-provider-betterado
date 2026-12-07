package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// gitPushesDefaultMax is how many pushes are read when max_results is not set.
	gitPushesDefaultMax = 100
	// gitPushesMaxResults is the most max_results may ask for.
	gitPushesMaxResults = 5000
	// gitPushesPageSize is how many pushes one request asks the service for.
	gitPushesPageSize = 100
	// gitPushesMaxCommits is the most commits_per_push may ask for.
	gitPushesMaxCommits = 1000
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitPushesDataSource{}
	_ datasource.DataSourceWithConfigure = &gitPushesDataSource{}
)

// NewGitPushesDataSource returns the betterado_git_pushes data source.
func NewGitPushesDataSource() datasource.DataSource {
	return &gitPushesDataSource{}
}

type gitPushesDataSource struct {
	client *client.AggregatedClient
}

type gitPushesModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	RepositoryID   types.String `tfsdk:"repository_id"`
	PushID         types.Int64  `tfsdk:"push_id"`
	FromDate       types.String `tfsdk:"from_date"`
	ToDate         types.String `tfsdk:"to_date"`
	PusherID       types.String `tfsdk:"pusher_id"`
	RefName        types.String `tfsdk:"ref_name"`
	MaxResults     types.Int64  `tfsdk:"max_results"`
	CommitsPerPush types.Int64  `tfsdk:"commits_per_push"`
	Pushes         types.List   `tfsdk:"pushes"`
}

var (
	gitPushesRefUpdateAttrTypes = map[string]attr.Type{
		"name":          types.StringType,
		"old_object_id": types.StringType,
		"new_object_id": types.StringType,
	}
	gitPushesCommitAttrTypes = map[string]attr.Type{
		"commit_id":   types.StringType,
		"comment":     types.StringType,
		"author_name": types.StringType,
		"author_date": types.StringType,
	}
	gitPushesItemAttrTypes = map[string]attr.Type{
		"push_id":     types.Int64Type,
		"date":        types.StringType,
		"pushed_by":   types.ObjectType{AttrTypes: gitPullRequestIdentityAttrTypes},
		"ref_updates": types.ListType{ElemType: types.ObjectType{AttrTypes: gitPushesRefUpdateAttrTypes}},
		"commits":     types.ListType{ElemType: types.ObjectType{AttrTypes: gitPushesCommitAttrTypes}},
	}
)

func (d *gitPushesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pushes"
}

func (d *gitPushesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Reads the push history of a Git repository: who pushed when, which refs the push updated and, on request, " +
			"the commits it carried. Newest first.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<repository_id>/pushes`, or `<repository_id>/pushes/<push_id>` for one push.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the repository.",
				Validators:  nonEmpty,
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the repository.",
				Validators:  nonEmpty,
			},
			"push_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Read this one push. It cannot be combined with the search attributes `from_date`, `to_date`, `pusher_id`, `ref_name` or `max_results`.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"from_date": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pushes from this time on (RFC 3339).",
				Validators:  nonEmpty,
			},
			"to_date": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pushes up to this time (RFC 3339).",
				Validators:  nonEmpty,
			},
			"pusher_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pushes of this identity (its ID, a GUID).",
				Validators:  nonEmpty,
			},
			"ref_name": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pushes that updated this ref, as a full name such as `refs/heads/main`.",
				Validators:  nonEmpty,
			},
			"max_results": schema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("The most pushes to read. Defaults to %d.", gitPushesDefaultMax),
				Validators:  []validator.Int64{int64validator.Between(1, gitPushesMaxResults)},
			},
			"commits_per_push": schema.Int64Attribute{
				Optional: true,
				Description: "Read up to this many commits of each push. It costs one request per push. Without it `commits` is empty, " +
					"and a push that carried more commits lists only this many.",
				Validators: []validator.Int64{int64validator.Between(1, gitPushesMaxCommits)},
			},
			"pushes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The pushes that match.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"push_id": schema.Int64Attribute{Computed: true, Description: "The ID of the push."},
						"date":    schema.StringAttribute{Computed: true, Description: "When the push happened (RFC 3339)."},
						"pushed_by": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that pushed.",
							Attributes: map[string]schema.Attribute{
								"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
								"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
								"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
							},
						},
						"ref_updates": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The refs the push updated.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"name":          schema.StringAttribute{Computed: true, Description: "The full name of the ref."},
									"old_object_id": schema.StringAttribute{Computed: true, Description: "The object the ref pointed to before the push; all zeros for a new ref."},
									"new_object_id": schema.StringAttribute{Computed: true, Description: "The object the ref points to after the push; all zeros for a deleted ref."},
								},
							},
						},
						"commits": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The commits of the push, newest first; empty unless `commits_per_push` is set.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"commit_id":   schema.StringAttribute{Computed: true, Description: "The ID (SHA-1) of the commit."},
									"comment":     schema.StringAttribute{Computed: true, Description: "The message of the commit; it may be truncated."},
									"author_name": schema.StringAttribute{Computed: true, Description: "The name of the author."},
									"author_date": schema.StringAttribute{Computed: true, Description: "When the commit was authored (RFC 3339)."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *gitPushesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

// gitPushesTime reads an optional RFC 3339 attribute.
func gitPushesTime(name string, v types.String, diags *diag.Diagnostics) *azuredevops.Time {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(v.ValueString()))
	if err != nil {
		diags.AddAttributeError(path.Root(name), "Invalid value", fmt.Sprintf("%s must be an RFC 3339 time such as 2026-01-31T10:00:00Z, got %q.", name, v.ValueString()))
		return nil
	}
	return &azuredevops.Time{Time: t}
}

// gitPushesCriteria is the search the configuration asks for. Reading one push by push_id and searching
// are two ways to read, so the combination is refused here.
func gitPushesCriteria(config gitPushesModel, diags *diag.Diagnostics) *git.GitPushSearchCriteria {
	if !config.PushID.IsNull() {
		for name, set := range map[string]bool{
			"from_date": !config.FromDate.IsNull(), "to_date": !config.ToDate.IsNull(), "pusher_id": !config.PusherID.IsNull(),
			"ref_name": !config.RefName.IsNull(), "max_results": !config.MaxResults.IsNull(),
		} {
			if set {
				diags.AddAttributeError(path.Root(name), "Conflicting attributes", "push_id reads one push and cannot be combined with "+name+".")
			}
		}
		return nil
	}
	criteria := &git.GitPushSearchCriteria{
		FromDate:          gitPushesTime("from_date", config.FromDate, diags),
		ToDate:            gitPushesTime("to_date", config.ToDate, diags),
		PusherId:          gitPullRequestsGUID("pusher_id", config.PusherID, diags),
		IncludeRefUpdates: converter.Bool(true),
	}
	if !config.RefName.IsNull() {
		criteria.RefName = converter.String(config.RefName.ValueString())
	}
	return criteria
}

func gitPushesObjectString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// gitPushesCommits reads the commits of one push.
func (d *gitPushesDataSource) commits(ctx context.Context, config gitPushesModel, pushID int) (types.List, diag.Diagnostics) {
	elem := types.ObjectType{AttrTypes: gitPushesCommitAttrTypes}
	if config.CommitsPerPush.IsNull() {
		return types.ListValue(elem, []attr.Value{})
	}
	found, err := d.client.GitReposClient.GetPushCommits(ctx, git.GetPushCommitsArgs{
		Project:      converter.String(config.ProjectID.ValueString()),
		RepositoryId: converter.String(config.RepositoryID.ValueString()),
		PushId:       converter.Int(pushID),
		Top:          converter.Int(int(config.CommitsPerPush.ValueInt64())),
	})
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Error reading push commits", fmt.Sprintf("Reading the commits of push %d: %v", pushID, err))
		return types.ListNull(elem), diags
	}
	items := make([]attr.Value, 0)
	if found != nil {
		for _, commit := range *found {
			name, date := types.StringNull(), types.StringNull()
			if commit.Author != nil {
				name = gitPushesObjectString(commit.Author.Name)
				date = gitPullRequestTime(commit.Author.Date)
			}
			obj, diags := types.ObjectValue(gitPushesCommitAttrTypes, map[string]attr.Value{
				"commit_id":   gitPushesObjectString(commit.CommitId),
				"comment":     gitPushesObjectString(commit.Comment),
				"author_name": name,
				"author_date": date,
			})
			if diags.HasError() {
				return types.ListNull(elem), diags
			}
			items = append(items, obj)
		}
	}
	return types.ListValue(elem, items)
}

// gitPushesItem maps one push, with its commits when they are asked for.
func (d *gitPushesDataSource) item(ctx context.Context, config gitPushesModel, push git.GitPush) (attr.Value, diag.Diagnostics) {
	id := types.Int64Null()
	if push.PushId != nil {
		id = types.Int64Value(int64(*push.PushId))
	}
	refElem := types.ObjectType{AttrTypes: gitPushesRefUpdateAttrTypes}
	refs := make([]attr.Value, 0)
	if push.RefUpdates != nil {
		for _, ref := range *push.RefUpdates {
			obj, diags := types.ObjectValue(gitPushesRefUpdateAttrTypes, map[string]attr.Value{
				"name":          gitPushesObjectString(ref.Name),
				"old_object_id": gitPushesObjectString(ref.OldObjectId),
				"new_object_id": gitPushesObjectString(ref.NewObjectId),
			})
			if diags.HasError() {
				return nil, diags
			}
			refs = append(refs, obj)
		}
	}
	refList, diags := types.ListValue(refElem, refs)
	if diags.HasError() {
		return nil, diags
	}
	commits := types.ListNull(types.ObjectType{AttrTypes: gitPushesCommitAttrTypes})
	if push.PushId != nil {
		var d2 diag.Diagnostics
		commits, d2 = d.commits(ctx, config, *push.PushId)
		if d2.HasError() {
			return nil, d2
		}
	}
	return types.ObjectValue(gitPushesItemAttrTypes, map[string]attr.Value{
		"push_id":     id,
		"date":        gitPullRequestTime(push.Date),
		"pushed_by":   gitPullRequestIdentity(push.PushedBy),
		"ref_updates": refList,
		"commits":     commits,
	})
}

// pushes reads the pushes the configuration asks for.
func (d *gitPushesDataSource) pushes(ctx context.Context, config gitPushesModel, criteria *git.GitPushSearchCriteria) ([]git.GitPush, error) {
	project := converter.String(config.ProjectID.ValueString())
	repo := converter.String(config.RepositoryID.ValueString())
	if !config.PushID.IsNull() {
		push, err := d.client.GitReposClient.GetPush(ctx, git.GetPushArgs{
			Project:           project,
			RepositoryId:      repo,
			PushId:            converter.Int(int(config.PushID.ValueInt64())),
			IncludeRefUpdates: converter.Bool(true),
		})
		if err != nil || push == nil {
			return nil, err
		}
		return []git.GitPush{*push}, nil
	}
	limit := gitPushesDefaultMax
	if !config.MaxResults.IsNull() {
		limit = int(config.MaxResults.ValueInt64())
	}
	pushes := make([]git.GitPush, 0)
	for len(pushes) < limit {
		top := min(gitPushesPageSize, limit-len(pushes))
		found, err := d.client.GitReposClient.GetPushes(ctx, git.GetPushesArgs{
			Project:        project,
			RepositoryId:   repo,
			Skip:           converter.Int(len(pushes)),
			Top:            converter.Int(top),
			SearchCriteria: criteria,
		})
		if err != nil {
			return nil, err
		}
		if found == nil {
			break
		}
		pushes = append(pushes, *found...)
		if len(*found) < top {
			break
		}
	}
	return pushes, nil
}

func (d *gitPushesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitPushesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	criteria := gitPushesCriteria(config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := d.pushes(ctx, config, criteria)
	if err != nil {
		resp.Diagnostics.AddError("Error reading pushes", fmt.Sprintf("Reading the pushes of %s: %v", config.RepositoryID.ValueString(), err))
		return
	}

	items := make([]attr.Value, 0, len(found))
	for _, push := range found {
		item, diags := d.item(ctx, config, push)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, item)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitPushesItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := config
	state.ID = types.StringValue(config.RepositoryID.ValueString() + "/pushes")
	if !config.PushID.IsNull() {
		state.ID = types.StringValue(state.ID.ValueString() + "/" + strconv.FormatInt(config.PushID.ValueInt64(), 10))
	}
	state.Pushes = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
