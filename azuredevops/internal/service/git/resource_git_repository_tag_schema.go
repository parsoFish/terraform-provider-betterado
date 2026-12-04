package git

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// gitTagCommitIDPattern is a full, lowercase SHA-1 object id: the service only accepts the full id and the
// provider stores the id the service reports, so any other spelling would drift on every refresh.
var gitTagCommitIDPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// gitTagAnnotatedAttrTypes is the attribute shape of the annotated_tag object.
var gitTagAnnotatedAttrTypes = map[string]attr.Type{
	"message":      types.StringType,
	"tagger_name":  types.StringType,
	"tagger_email": types.StringType,
}

// gitRepositoryTagModel is the Terraform state model of betterado_git_repository_tag.
type gitRepositoryTagModel struct {
	ID             types.String `tfsdk:"id"`
	RepositoryID   types.String `tfsdk:"repository_id"`
	Name           types.String `tfsdk:"name"`
	TargetCommitID types.String `tfsdk:"target_commit_id"`
	AnnotatedTag   types.Object `tfsdk:"annotated_tag"`
	ObjectID       types.String `tfsdk:"object_id"`
	PeeledObjectID types.String `tfsdk:"peeled_object_id"`
	TaggedDate     types.String `tfsdk:"tagged_date"`
}

// gitTagAnnotatedModel is the tfsdk model of the annotated_tag object.
type gitTagAnnotatedModel struct {
	Message     types.String `tfsdk:"message"`
	TaggerName  types.String `tfsdk:"tagger_name"`
	TaggerEmail types.String `tfsdk:"tagger_email"`
}

func (r *gitRepositoryTagResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_tag"
}

func (r *gitRepositoryTagResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a tag of a Git repository in Azure DevOps: a lightweight tag (a ref under refs/tags/), or an annotated tag when " +
			"`annotated_tag` is set. Every argument forces a new tag. Destroying the resource deletes the tag ref only; the annotated tag object " +
			"stays in the repository until the repository itself is deleted.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource ID, `<repository_id>:<name>`.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Git repository.",
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the tag in short format, without the refs/tags/ prefix.",
				Validators: []validator.String{
					gitTagNameValidator{},
				},
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
			},
			"target_commit_id": schema.StringAttribute{
				Required:    true,
				Description: "The full, lowercase commit ID the tag points at.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(gitTagCommitIDPattern, "must be a full 40 character lowercase hexadecimal commit ID"),
				},
				PlanModifiers: []planmodifier.String{
					gitRequiresReplace(),
				},
			},
			"annotated_tag": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Makes the tag an annotated tag. Omit it for a lightweight tag.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.RequiresReplace(),
				},
				Attributes: map[string]schema.Attribute{
					"message": schema.StringAttribute{
						Required:    true,
						Description: "The tagging message.",
						Validators: []validator.String{
							stringvalidator.LengthAtLeast(1),
						},
					},
					"tagger_name": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Description: "The name of the tagger. Defaults to the identity the service records for the caller.",
						PlanModifiers: []planmodifier.String{
							gitStateString(),
						},
					},
					"tagger_email": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Description: "The email address of the tagger. Defaults to the identity the service records for the caller.",
						PlanModifiers: []planmodifier.String{
							gitStateString(),
						},
					},
				},
			},
			"object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the tag: the tag object for an annotated tag, the commit for a lightweight tag.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"peeled_object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The commit ID the tag resolves to.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
			"tagged_date": schema.StringAttribute{
				Computed:    true,
				Description: "The RFC 3339 timestamp an annotated tag was created at; null for a lightweight tag.",
				PlanModifiers: []planmodifier.String{
					gitStateString(),
				},
			},
		},
	}
}

// gitTagNameValidator rejects a tag name the service cannot store as refs/tags/<name>.
type gitTagNameValidator struct{}

func (gitTagNameValidator) Description(_ context.Context) string {
	return "a tag name in short format: not empty, no refs/tags/ prefix, no whitespace"
}

func (v gitTagNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (gitTagNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if msg := gitTagNameProblem(req.ConfigValue.ValueString()); msg != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid tag name", msg)
	}
}

// gitTagNameProblem returns why name is not a valid short tag name, or "" when it is.
func gitTagNameProblem(name string) string {
	switch {
	case name == "":
		return "The tag name must not be empty."
	case strings.HasPrefix(name, REF_TAG_PREFIX):
		return fmt.Sprintf("The tag name must be in short format without the %s prefix, got: %q", REF_TAG_PREFIX, name)
	case strings.ContainsAny(name, " \t\r\n"):
		return fmt.Sprintf("The tag name must not contain whitespace, got: %q", name)
	}
	return ""
}
