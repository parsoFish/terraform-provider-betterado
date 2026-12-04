package git

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// gitRepositoryFileModel is the Terraform state model.
type gitRepositoryFileModel struct {
	ID                 types.String `tfsdk:"id"`
	RepositoryID       types.String `tfsdk:"repository_id"`
	File               types.String `tfsdk:"file"`
	Content            types.String `tfsdk:"content"`
	ContentBase64      types.String `tfsdk:"content_base64"`
	ContentTemplate    types.Object `tfsdk:"content_template"`
	Branch             types.String `tfsdk:"branch"`
	CommitMessage      types.String `tfsdk:"commit_message"`
	CommitterName      types.String `tfsdk:"committer_name"`
	CommitterEmail     types.String `tfsdk:"committer_email"`
	AuthorName         types.String `tfsdk:"author_name"`
	AuthorEmail        types.String `tfsdk:"author_email"`
	OverwriteOnCreate  types.Bool   `tfsdk:"overwrite_on_create"`
	CommitID           types.String `tfsdk:"commit_id"`
	ObjectID           types.String `tfsdk:"object_id"`
	OriginalObjectID   types.String `tfsdk:"original_object_id"`
	IsSymlink          types.Bool   `tfsdk:"is_symlink"`
	IsFolder           types.Bool   `tfsdk:"is_folder"`
	GitObjectType      types.String `tfsdk:"git_object_type"`
	ContentMetadata    types.Object `tfsdk:"content_metadata"`
	LastChangeCommitID types.String `tfsdk:"last_change_commit_id"`
	AuthorDate         types.String `tfsdk:"author_date"`
	AuthorImageURL     types.String `tfsdk:"author_image_url"`
	CommitterDate      types.String `tfsdk:"committer_date"`
	CommitterImageURL  types.String `tfsdk:"committer_image_url"`
}

// gitRepositoryFileTemplateAttrTypes is the object type of content_template.
var gitRepositoryFileTemplateAttrTypes = map[string]attr.Type{
	"name": types.StringType,
	"type": types.StringType,
}

const (
	gitRepositoryFileBranchPattern = `^refs/heads/.+`
	gitRepositoryFileNotBlank      = `\S`
)

func (r *gitRepositoryFileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a file within a Git repository in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The repository ID.",
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
			},
			"file": schema.StringAttribute{
				Required:    true,
				Description: "The file path to manage.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(gitRepositoryFileNotBlank), "must not be empty"),
				},
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
			},
			"content": schema.StringAttribute{
				Optional:    true,
				Description: "The file's text content. Exactly one of `content`, `content_base64` and `content_template` must be set.",
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(
						path.MatchRoot("content_base64"),
						path.MatchRoot("content_template"),
					),
				},
			},
			"content_base64": schema.StringAttribute{
				Optional:    true,
				Description: "The file's content as standard base64, for binary files. Exactly one of `content`, `content_base64` and `content_template` must be set.",
				Validators: []validator.String{
					gitRepositoryFileBase64Validator{},
				},
			},
			"content_template": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Creates the file from a server-side template (for example a `gitignore` or the `readme`) instead of inline content. Changing it replaces the file. Exactly one of `content`, `content_base64` and `content_template` must be set.",
				Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{
						Required:    true,
						Description: "The template name, for example `Terraform.gitignore` or `README.md`.",
						Validators: []validator.String{
							stringvalidator.RegexMatches(regexp.MustCompile(gitRepositoryFileNotBlank), "must not be empty"),
						},
					},
					"type": schema.StringAttribute{
						Required:    true,
						Description: "The template type, `gitignore` or `readme`.",
						Validators: []validator.String{
							stringvalidator.RegexMatches(regexp.MustCompile(gitRepositoryFileNotBlank), "must not be empty"),
						},
					},
				},
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.RequiresReplace(),
				},
			},
			"branch": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: `The branch name as a full ref, defaults to "refs/heads/master".`,
				Default:     gitDefaultString("refs/heads/master"),
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(gitRepositoryFileBranchPattern), `must be a full branch ref such as "refs/heads/master"`),
				},
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
			},
			"commit_message": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The commit message when creating or updating the file.",
			},
			"committer_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The committer name.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"committer_email": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The committer email.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"author_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The author name.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"author_email": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The author email.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"overwrite_on_create": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: `Enable overwriting existing files, defaults to "false".`,
				Default:     gitDefaultBool(false),
			},
			"commit_id": schema.StringAttribute{
				Computed:    true,
				Description: "The SHA of the commit the file was read at.",
			},
			"object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The SHA of the file's blob.",
			},
			"original_object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The SHA of the file's blob before the change, when the service reports one.",
			},
			"is_symlink": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the item is a symbolic link.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"is_folder": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the item is a folder.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"git_object_type": schema.StringAttribute{
				Computed:    true,
				Description: "The Git object type of the item, for example `blob`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"content_metadata": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Content type, encoding and binary flags the service reports for the file.",
				Attributes:  gitRepositoryFileMetadataSchemaAttributes(),
			},
			"last_change_commit_id": schema.StringAttribute{
				Computed:    true,
				Description: "The SHA of the commit that last changed the file.",
			},
			"author_date": schema.StringAttribute{
				Computed:    true,
				Description: "The author timestamp of the commit that last changed the file, RFC 3339.",
			},
			"author_image_url": schema.StringAttribute{
				Computed:    true,
				Description: "The avatar URL of the author of the commit that last changed the file.",
			},
			"committer_date": schema.StringAttribute{
				Computed:    true,
				Description: "The committer timestamp of the commit that last changed the file, RFC 3339.",
			},
			"committer_image_url": schema.StringAttribute{
				Computed:    true,
				Description: "The avatar URL of the committer of the commit that last changed the file.",
			},
		},
	}
}

// gitRepositoryFileBase64Validator rejects a string that is not standard base64.
type gitRepositoryFileBase64Validator struct{}

func (gitRepositoryFileBase64Validator) Description(_ context.Context) string {
	return "value must be standard base64"
}

func (v gitRepositoryFileBase64Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (gitRepositoryFileBase64Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid base64 content",
			fmt.Sprintf("content_base64 must be standard base64: %v", err))
	}
}

func gitRepositoryFileMetadataSchemaAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"content_type": schema.StringAttribute{Computed: true, Description: "The MIME content type."},
		"encoding":     schema.Int64Attribute{Computed: true, Description: "The text encoding code page."},
		"extension":    schema.StringAttribute{Computed: true, Description: "The file extension."},
		"file_name":    schema.StringAttribute{Computed: true, Description: "The file name."},
		"is_binary":    schema.BoolAttribute{Computed: true, Description: "Whether the service treats the file as binary."},
		"is_image":     schema.BoolAttribute{Computed: true, Description: "Whether the service treats the file as an image."},
	}
}
