package tfvc

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	tfvcChangesetsMaxIDs     = 1000
	tfvcChangesetsOrderAsc   = "asc"
	tfvcChangesetsOrderDesc  = "desc"
	tfvcChangesetsMaxComment = 100000
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &tfvcChangesetsDataSource{}
	_ datasource.DataSourceWithConfigure = &tfvcChangesetsDataSource{}
)

// NewTfvcChangesetsDataSource returns the betterado_tfvc_changesets data source.
func NewTfvcChangesetsDataSource() datasource.DataSource {
	return &tfvcChangesetsDataSource{}
}

type tfvcChangesetsDataSource struct {
	client *client.AggregatedClient
}

type tfvcChangesetsModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	ItemPath         types.String `tfsdk:"item_path"`
	Author           types.String `tfsdk:"author"`
	FromDate         types.String `tfsdk:"from_date"`
	ToDate           types.String `tfsdk:"to_date"`
	FromID           types.Int64  `tfsdk:"from_id"`
	ToID             types.Int64  `tfsdk:"to_id"`
	FollowRenames    types.Bool   `tfsdk:"follow_renames"`
	ChangesetIDs     types.List   `tfsdk:"changeset_ids"`
	Order            types.String `tfsdk:"order"`
	MaxResults       types.Int64  `tfsdk:"max_results"`
	MaxCommentLength types.Int64  `tfsdk:"max_comment_length"`
	Changesets       types.List   `tfsdk:"changesets"`
}

var tfvcChangesetAttrTypes = map[string]attr.Type{
	"changeset_id":      types.Int64Type,
	"author":            types.ObjectType{AttrTypes: tfvcIdentityAttrTypes},
	"checked_in_by":     types.ObjectType{AttrTypes: tfvcIdentityAttrTypes},
	"comment":           types.StringType,
	"comment_truncated": types.BoolType,
	"created_date":      types.StringType,
}

func (d *tfvcChangesetsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_changesets"
}

func (d *tfvcChangesetsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	identity := func(desc string) schema.SingleNestedAttribute {
		return schema.SingleNestedAttribute{
			Computed:    true,
			Description: desc,
			Attributes: map[string]schema.Attribute{
				"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
				"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
				"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
			},
		}
	}
	search := "It cannot be combined with `changeset_ids`."
	resp.Schema = schema.Schema{
		Description: "Reads the changesets of a Team Foundation Version Control (TFVC) repository: the history of check-ins, " +
			"newest first, optionally narrowed by author, date, id range or the path they touched.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/changesets`, or `changesets` for the whole organisation.",
			},
			"project_id": schema.StringAttribute{
				Optional: true,
				Description: "The ID or name of a project that holds a TFVC repository. Without it the changesets of the whole " +
					"organisation are read. A project that uses Git has no TFVC changesets and the service answers 404.",
				Validators: tfvcNonEmpty(),
			},
			"item_path": schema.StringAttribute{
				Optional:    true,
				Description: "Only the changesets that touched this server path (`$/Project/folder`). " + search,
				Validators:  tfvcServerPathValidators(),
			},
			"author": schema.StringAttribute{
				Optional:    true,
				Description: "Only the changesets of this author (a display name or sign-in name). " + search,
				Validators:  tfvcNonEmpty(),
			},
			"from_date": schema.StringAttribute{
				Optional:    true,
				Description: "Only the changesets created from this time on (RFC 3339). " + search,
				Validators:  tfvcNonEmpty(),
			},
			"to_date": schema.StringAttribute{
				Optional:    true,
				Description: "Only the changesets created up to this time (RFC 3339). " + search,
				Validators:  tfvcNonEmpty(),
			},
			"from_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only the changesets with this ID or a later one. " + search,
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"to_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Only the changesets up to this ID. " + search,
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"follow_renames": schema.BoolAttribute{
				Optional:    true,
				Description: "Follow renames of `item_path`. " + search,
			},
			"changeset_ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Read exactly these changesets, in one request. It cannot be combined with the search attributes or `order`.",
				Validators: []validator.List{
					listvalidator.SizeBetween(1, tfvcChangesetsMaxIDs),
					listvalidator.ValueInt64sAre(int64validator.AtLeast(1)),
				},
			},
			"order": schema.StringAttribute{
				Optional:    true,
				Description: "`desc` (the default) lists the newest changeset first, `asc` the oldest.",
				Validators:  []validator.String{stringvalidator.OneOf(tfvcChangesetsOrderAsc, tfvcChangesetsOrderDesc)},
			},
			"max_results": schema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("The most changesets to read. Defaults to %d.", tfvcDefaultMax),
				Validators:  []validator.Int64{int64validator.Between(1, tfvcMaxResults)},
			},
			"max_comment_length": schema.Int64Attribute{
				Optional:    true,
				Description: "Cut each comment to this many characters; `comment_truncated` says when it was cut.",
				Validators:  []validator.Int64{int64validator.Between(1, tfvcChangesetsMaxComment)},
			},
			"changesets": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The changesets that match.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"changeset_id":      schema.Int64Attribute{Computed: true, Description: "The ID of the changeset."},
						"author":            identity("The identity the changeset is attributed to."),
						"checked_in_by":     identity("The identity that checked the changeset in."),
						"comment":           schema.StringAttribute{Computed: true, Description: "The comment of the changeset."},
						"comment_truncated": schema.BoolAttribute{Computed: true, Description: "Whether `comment` was cut short."},
						"created_date":      schema.StringAttribute{Computed: true, Description: "When the changeset was checked in (RFC 3339)."},
					},
				},
			},
		},
	}
}

func (d *tfvcChangesetsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = tfvcConfigure(req.ProviderData, &resp.Diagnostics)
}

// tfvcChangesetsCriteria is the search the configuration asks for. Reading named changesets and searching
// are two ways to read, so the combination is refused.
func tfvcChangesetsCriteria(config tfvcChangesetsModel, diags *diag.Diagnostics) *git.TfvcChangesetSearchCriteria {
	criteria := &git.TfvcChangesetSearchCriteria{
		ItemPath:      tfvcOptionalString(config.ItemPath),
		Author:        tfvcOptionalString(config.Author),
		FromDate:      tfvcParseTime("from_date", config.FromDate, diags),
		ToDate:        tfvcParseTime("to_date", config.ToDate, diags),
		FromId:        tfvcOptionalInt(config.FromID),
		ToId:          tfvcOptionalInt(config.ToID),
		FollowRenames: tfvcOptionalBool(config.FollowRenames),
	}
	if criteria.FromId != nil && criteria.ToId != nil && *criteria.FromId > *criteria.ToId {
		diags.AddAttributeError(path.Root("from_id"), "Invalid range", "from_id must not be greater than to_id.")
	}
	return criteria
}

// tfvcChangesetsRejectSearchWithIDs refuses the search attributes next to changeset_ids.
func tfvcChangesetsRejectSearchWithIDs(config tfvcChangesetsModel, diags *diag.Diagnostics) {
	for name, set := range map[string]bool{
		"item_path": !config.ItemPath.IsNull(), "author": !config.Author.IsNull(), "from_date": !config.FromDate.IsNull(),
		"to_date": !config.ToDate.IsNull(), "from_id": !config.FromID.IsNull(), "to_id": !config.ToID.IsNull(),
		"follow_renames": !config.FollowRenames.IsNull(), "order": !config.Order.IsNull(), "max_results": !config.MaxResults.IsNull(),
	} {
		if set {
			diags.AddAttributeError(path.Root(name), "Conflicting attributes", "changeset_ids reads the named changesets and cannot be combined with "+name+".")
		}
	}
}

// changesets reads the changesets the configuration asks for.
func (d *tfvcChangesetsDataSource) changesets(ctx context.Context, config tfvcChangesetsModel, criteria *git.TfvcChangesetSearchCriteria) ([]git.TfvcChangesetRef, error) {
	project := tfvcProject(config.ProjectID)
	maxComment := tfvcOptionalInt(config.MaxCommentLength)
	if !config.ChangesetIDs.IsNull() {
		var ids []int64
		if diags := config.ChangesetIDs.ElementsAs(ctx, &ids, false); diags.HasError() {
			return nil, fmt.Errorf("reading changeset_ids: %v", diags)
		}
		wanted := make([]int, len(ids))
		for i, id := range ids {
			wanted[i] = int(id)
		}
		found, err := d.client.TfvcClient.GetBatchedChangesets(ctx, tfvc.GetBatchedChangesetsArgs{
			ChangesetsRequestData: &git.TfvcChangesetsRequestData{ChangesetIds: &wanted, CommentLength: maxComment},
		})
		if err != nil || found == nil {
			return nil, err
		}
		return *found, nil
	}
	orderBy := "id " + tfvcChangesetsOrderDesc
	if !config.Order.IsNull() {
		orderBy = "id " + config.Order.ValueString()
	}
	limit := tfvcMaxLimit(config.MaxResults)
	changesets := make([]git.TfvcChangesetRef, 0)
	for len(changesets) < limit {
		top := min(tfvcPageSize, limit-len(changesets))
		found, err := d.client.TfvcClient.GetChangesets(ctx, tfvc.GetChangesetsArgs{
			Project:          project,
			Skip:             converter.Int(len(changesets)),
			Top:              converter.Int(top),
			Orderby:          &orderBy,
			MaxCommentLength: maxComment,
			SearchCriteria:   criteria,
		})
		if err != nil {
			return nil, err
		}
		if found == nil {
			break
		}
		changesets = append(changesets, *found...)
		if len(*found) < top {
			break
		}
	}
	return changesets, nil
}

func tfvcChangesetObject(c git.TfvcChangesetRef, diags *diag.Diagnostics) attr.Value {
	obj, d := types.ObjectValue(tfvcChangesetAttrTypes, map[string]attr.Value{
		"changeset_id":      tfvcInt64(c.ChangesetId),
		"author":            tfvcIdentityRef(c.Author, diags),
		"checked_in_by":     tfvcIdentityRef(c.CheckedInBy, diags),
		"comment":           tfvcString(c.Comment),
		"comment_truncated": tfvcFlag(c.CommentTruncated),
		"created_date":      tfvcTime(c.CreatedDate),
	})
	diags.Append(d...)
	return obj
}

func (d *tfvcChangesetsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config tfvcChangesetsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !config.ChangesetIDs.IsNull() {
		tfvcChangesetsRejectSearchWithIDs(config, &resp.Diagnostics)
	}
	criteria := tfvcChangesetsCriteria(config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := d.changesets(ctx, config, criteria)
	if err != nil {
		resp.Diagnostics.AddError("Error reading TFVC changesets", fmt.Sprintf("Reading the changesets: %v", err))
		return
	}
	// The batch route answers in the order it likes; the data source lists them the way the search does.
	if !config.ChangesetIDs.IsNull() {
		slices.SortFunc(found, func(a, b git.TfvcChangesetRef) int {
			return converter.ToInt(b.ChangesetId, 0) - converter.ToInt(a.ChangesetId, 0)
		})
	}

	items := make([]attr.Value, 0, len(found))
	for _, c := range found {
		items = append(items, tfvcChangesetObject(c, &resp.Diagnostics))
	}
	if resp.Diagnostics.HasError() {
		return
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: tfvcChangesetAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Changesets = list
	config.ID = types.StringValue(tfvcListID(config.ProjectID, "changesets"))
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
