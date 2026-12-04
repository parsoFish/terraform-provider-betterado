package git

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// regexpHTTPSURL matches an http:// or https:// URL, or an empty string (for optional fields).
var regexpHTTPSURL = regexp.MustCompile(`^(https?://\S+)?$`)

// ---- validators (via terraform-plugin-framework-validators) -----------------
// Hand-rolled custom validators replaced with the official library:
//   - listvalidator.SizeBetween(1,1)  — initialization block exactly-once check
//   - stringvalidator.OneOf(...)      — enum checks for init_type and source_type
//   - stringvalidator.RegexMatches    — URL format check for source_url
//   - parent_repository_id requires an initialization block (ValidateConfig)

// ---- Model types ------------------------------------------------------------

type initializationModel struct {
	InitType            types.String `tfsdk:"init_type"`
	SourceType          types.String `tfsdk:"source_type"`
	SourceURL           types.String `tfsdk:"source_url"`
	ServiceConnectionID types.String `tfsdk:"service_connection_id"`
	Username            types.String `tfsdk:"username"`
	Password            types.String `tfsdk:"password"`
}

var initializationAttrTypes = map[string]attr.Type{
	"init_type":             types.StringType,
	"source_type":           types.StringType,
	"source_url":            types.StringType,
	"service_connection_id": types.StringType,
	"username":              types.StringType,
	"password":              types.StringType,
}

type gitRepositoryModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Name               types.String `tfsdk:"name"`
	Initialization     types.List   `tfsdk:"initialization"`
	ParentRepositoryID types.String `tfsdk:"parent_repository_id"`
	DefaultBranch      types.String `tfsdk:"default_branch"`
	Disabled           types.Bool   `tfsdk:"disabled"`
	IsFork             types.Bool   `tfsdk:"is_fork"`
	RemoteURL          types.String `tfsdk:"remote_url"`
	Size               types.Int64  `tfsdk:"size"`
	SSHURL             types.String `tfsdk:"ssh_url"`
	URL                types.String `tfsdk:"url"`
	WebURL             types.String `tfsdk:"web_url"`
}

// ---- Metadata ---------------------------------------------------------------

func (r *gitRepositoryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository"
}

// ---- Schema -----------------------------------------------------------------

func (r *gitRepositoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Git repository in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{gitStateString()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the repository belongs to.",
				PlanModifiers: []planmodifier.String{gitRequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the git repository.",
			},
			"parent_repository_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of a Git repository from which a fork is to be created.",
			},
			"default_branch": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The ref of the default branch.",
				PlanModifiers: []planmodifier.String{gitStateString()},
			},
			"disabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     gitDefaultBool(false),
				Description: "Whether the repository is disabled.",
			},
			"is_fork": schema.BoolAttribute{
				Computed:      true,
				Description:   "True if the repository was created as a fork.",
				PlanModifiers: []planmodifier.Bool{gitStateBool()},
			},
			"remote_url": schema.StringAttribute{
				Computed:      true,
				Description:   "Git HTTPS clone URL.",
				PlanModifiers: []planmodifier.String{gitStateString()},
			},
			"size": schema.Int64Attribute{
				Computed:      true,
				Description:   "Size of the repository in bytes.",
				PlanModifiers: []planmodifier.Int64{gitStateInt64()},
			},
			"ssh_url": schema.StringAttribute{
				Computed:      true,
				Description:   "Git SSH clone URL.",
				PlanModifiers: []planmodifier.String{gitStateString()},
			},
			"url": schema.StringAttribute{
				Computed:      true,
				Description:   "REST API URL for the repository.",
				PlanModifiers: []planmodifier.String{gitStateString()},
			},
			"web_url": schema.StringAttribute{
				Computed:      true,
				Description:   "Web URL for the repository.",
				PlanModifiers: []planmodifier.String{gitStateString()},
			},
		},
		Blocks: map[string]schema.Block{
			"initialization": schema.ListNestedBlock{
				Description: "How the repository is initialized. Exactly one block is required.",
				Validators: []validator.List{
					// listvalidator.SizeBetween from terraform-plugin-framework-validators
					listvalidator.SizeBetween(1, 1),
				},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"init_type": schema.StringAttribute{
							Required:    true,
							Description: "The type of repository initialization. Valid values are `Clean`, `Fork`, `Import`, `Uninitialized`.",
							Validators: []validator.String{
								// stringvalidator.OneOf from terraform-plugin-framework-validators
								stringvalidator.OneOf(
									string(RepoInitTypeValues.Clean),
									string(RepoInitTypeValues.Fork),
									string(RepoInitTypeValues.Import),
									string(RepoInitTypeValues.Uninitialized),
								),
							},
							PlanModifiers: []planmodifier.String{gitRequiresReplace()},
						},
						"source_type": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     gitDefaultString(""),
							Description: "Type of the source repository. Only `Git` is supported.",
							Validators: []validator.String{
								// stringvalidator.OneOf from terraform-plugin-framework-validators
								stringvalidator.OneOf("Git", ""),
							},
							PlanModifiers: []planmodifier.String{gitRequiresReplace()},
						},
						"source_url": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     gitDefaultString(""),
							Description: "The URL of the source repository. Must be a valid HTTP or HTTPS URL.",
							Validators: []validator.String{
								// stringvalidator.RegexMatches from terraform-plugin-framework-validators
								// validates http:// or https:// URLs (empty string is also accepted — optional field)
								stringvalidator.RegexMatches(
									regexpHTTPSURL,
									"must be a valid HTTP or HTTPS URL (or empty)",
								),
							},
							PlanModifiers: []planmodifier.String{gitRequiresReplace()},
						},
						"service_connection_id": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     gitDefaultString(""),
							Description: "The ID of a service connection for authentication when importing. Required with `source_url` and `source_type`. Conflicts with `username` and `password`.",
						},
						"username": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     gitDefaultString(""),
							Description: "The username for importing a private repository. Required with `source_url` and `source_type`. Conflicts with `service_connection_id`.",
						},
						"password": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							WriteOnly:   true,
							Description: "The password for importing a private repository. Required with `source_url` and `source_type`. Conflicts with `service_connection_id`. This value is write-only and will not be stored in state.",
						},
					},
				},
			},
		},
	}
}
