package git

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// regexpHTTPSURL matches an http:// or https:// URL, or an empty string (for optional fields).
var regexpHTTPSURL = regexp.MustCompile(`^(https?://\S+)?$`)

// regexpRepoName rejects an empty name and one that starts or ends with whitespace,
// which the service refuses (or trims, which would leave a permanent diff).
var regexpRepoName = regexp.MustCompile(`^\S(.*\S)?$`)

// regexpBranchRef requires a fully qualified branch ref.
var regexpBranchRef = regexp.MustCompile(`^refs/heads/\S+$`)

// regexpUUIDOrEmpty matches a UUID, or an empty string (the attribute default).
var regexpUUIDOrEmpty = regexp.MustCompile(`^([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})?$`)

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

	SourceOverwrite                  types.Bool   `tfsdk:"source_overwrite"`
	DeleteServiceEndpointAfterImport types.Bool   `tfsdk:"delete_service_endpoint_after_import"`
	SourceRef                        types.String `tfsdk:"source_ref"`
	TfvcPath                         types.String `tfsdk:"tfvc_path"`
	TfvcImportHistory                types.Bool   `tfsdk:"tfvc_import_history"`
	TfvcImportHistoryDurationInDays  types.Int64  `tfsdk:"tfvc_import_history_duration_in_days"`
}

var initializationAttrTypes = map[string]attr.Type{
	"init_type":             types.StringType,
	"source_type":           types.StringType,
	"source_url":            types.StringType,
	"service_connection_id": types.StringType,
	"username":              types.StringType,
	"password":              types.StringType,

	"source_overwrite":                     types.BoolType,
	"delete_service_endpoint_after_import": types.BoolType,
	"source_ref":                           types.StringType,
	"tfvc_path":                            types.StringType,
	"tfvc_import_history":                  types.BoolType,
	"tfvc_import_history_duration_in_days": types.Int64Type,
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
	ProjectName        types.String `tfsdk:"project_name"`
	IsInMaintenance    types.Bool   `tfsdk:"is_in_maintenance"`
	ValidRemoteURLs    types.List   `tfsdk:"valid_remote_urls"`
	ParentRepository   types.Object `tfsdk:"parent_repository"`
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
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexpRepoName, "must not be empty or start or end with whitespace"),
				},
			},
			"parent_repository_id": schema.StringAttribute{
				Optional:      true,
				Description:   "The ID of a Git repository from which a fork is to be created. Only `initialization.init_type = \"Fork\"` uses it: for a repository that is not a fork the service ignores it, state keeps the value configured and the plan warns. For a fork it is refreshed from the service, so an imported fork reports its parent. Changing the parent of a fork, or making a repository a fork, forces a new repository; changing it on a repository that is not a fork does not.",
				PlanModifiers: []planmodifier.String{gitParentRequiresReplace()},
			},
			"default_branch": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The fully qualified ref of the default branch, for example `refs/heads/main`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexpBranchRef, "must be a fully qualified branch ref starting with refs/heads/"),
				},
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
				PlanModifiers: []planmodifier.String{gitKeepURLUnlessRenamed()},
			},
			"size": schema.Int64Attribute{
				Computed:      true,
				Description:   "Size of the repository in bytes.",
				PlanModifiers: []planmodifier.Int64{gitStateInt64()},
			},
			"ssh_url": schema.StringAttribute{
				Computed:      true,
				Description:   "Git SSH clone URL.",
				PlanModifiers: []planmodifier.String{gitKeepURLUnlessRenamed()},
			},
			"url": schema.StringAttribute{
				Computed:      true,
				Description:   "REST API URL for the repository.",
				PlanModifiers: []planmodifier.String{gitStateString()},
			},
			"web_url": schema.StringAttribute{
				Computed:      true,
				Description:   "Web URL for the repository.",
				PlanModifiers: []planmodifier.String{gitKeepURLUnlessRenamed()},
			},
			"project_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the project the repository belongs to.",
				PlanModifiers: []planmodifier.String{gitStateString()},
			},
			"is_in_maintenance": schema.BoolAttribute{
				Computed:      true,
				Description:   "True if the repository is in maintenance.",
				PlanModifiers: []planmodifier.Bool{gitStateBool()},
			},
			"valid_remote_urls": schema.ListAttribute{
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "The clone URLs the service accepts for the repository.",
				PlanModifiers: []planmodifier.List{gitKeepURLsUnlessRenamed()},
			},
			"parent_repository": schema.SingleNestedAttribute{
				Computed:      true,
				Description:   parentRepositoryDescription,
				Attributes:    parentRepositoryResourceAttributes(),
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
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
							Description: "Type of the source repository. Valid values are `Git` and `Tfvc`.",
							Validators: []validator.String{
								// stringvalidator.OneOf from terraform-plugin-framework-validators
								stringvalidator.OneOf("Git", "Tfvc", ""),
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
							Validators: []validator.String{
								stringvalidator.RegexMatches(regexpUUIDOrEmpty, "must be a valid UUID"),
							},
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
						"source_overwrite": schema.BoolAttribute{
							Optional:      true,
							Description:   "Sets the overwrite flag of the Git import source, which marks the request as a sync request. Only for `Import` with `source_type` `Git`. Azure DevOps Services refuses `true` when the import creates the repository.",
							PlanModifiers: []planmodifier.Bool{gitRequiresReplaceBool()},
						},
						"delete_service_endpoint_after_import": schema.BoolAttribute{
							Optional:      true,
							Description:   "Whether the service connection used by the import is deleted once the import is done. Defaults to `false` for a supplied `service_connection_id` and to `true` for the connection created from `username` and `password`.",
							PlanModifiers: []planmodifier.Bool{gitRequiresReplaceBool()},
						},
						"source_ref": schema.StringAttribute{
							Optional:      true,
							Description:   "Limits a fork to a single source branch (a ref such as `refs/heads/main`). Only for `init_type` `Fork`.",
							Validators:    []validator.String{stringvalidator.RegexMatches(regexpBranchRef, "must be a fully qualified branch ref starting with refs/heads/")},
							PlanModifiers: []planmodifier.String{gitRequiresReplace()},
						},
						"tfvc_path": schema.StringAttribute{
							Optional:      true,
							Description:   "The TFVC path to import, for example `$/Project/Folder`. Required with `source_type` `Tfvc`.",
							PlanModifiers: []planmodifier.String{gitRequiresReplace()},
						},
						"tfvc_import_history": schema.BoolAttribute{
							Optional:      true,
							Description:   "Whether the TFVC history is imported. Only with `source_type` `Tfvc`.",
							PlanModifiers: []planmodifier.Bool{gitRequiresReplaceBool()},
						},
						"tfvc_import_history_duration_in_days": schema.Int64Attribute{
							Optional:      true,
							Description:   "How many days of TFVC history are imported (1 to 180). Only with `source_type` `Tfvc`.",
							Validators:    []validator.Int64{int64validator.Between(1, 180)},
							PlanModifiers: []planmodifier.Int64{gitRequiresReplaceInt64()},
						},
					},
				},
			},
		},
	}
}

// parentRepositoryResourceAttributes builds the computed parent_repository attributes.
func parentRepositoryResourceAttributes() map[string]schema.Attribute {
	attrs := make(map[string]schema.Attribute, len(parentRepositoryAttrTypes))
	for name, t := range parentRepositoryAttrTypes {
		desc := parentRepositoryDescriptions[name]
		if t == types.BoolType {
			attrs[name] = schema.BoolAttribute{Computed: true, Description: desc}
			continue
		}
		attrs[name] = schema.StringAttribute{Computed: true, Description: desc}
	}
	return attrs
}
