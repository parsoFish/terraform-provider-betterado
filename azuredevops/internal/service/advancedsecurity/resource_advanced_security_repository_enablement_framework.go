package advancedsecurity

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*RepositoryEnablementResource)(nil)
	_ resource.ResourceWithConfigure   = (*RepositoryEnablementResource)(nil)
	_ resource.ResourceWithImportState = (*RepositoryEnablementResource)(nil)
)

// NewRepositoryEnablementResource is the constructor for the framework provider.
func NewRepositoryEnablementResource() resource.Resource {
	return &RepositoryEnablementResource{}
}

// RepositoryEnablementResource is the terraform-plugin-framework implementation
// of the betterado_advanced_security_repository_enablement resource: the
// Advanced Security settings of one repository. The settings always exist, so
// the resource adopts them on create and switches Secret Protection and Code
// Security off on destroy.
type RepositoryEnablementResource struct {
	client *client.AggregatedClient
}

type repositoryEnablementModel struct {
	ID                                 types.String `tfsdk:"id"`
	ProjectID                          types.String `tfsdk:"project_id"`
	RepositoryID                       types.String `tfsdk:"repository_id"`
	SecretProtectionEnabled            types.Bool   `tfsdk:"secret_protection_enabled"`
	CodeSecurityEnabled                types.Bool   `tfsdk:"code_security_enabled"`
	DependabotEnabled                  types.Bool   `tfsdk:"dependabot_enabled"`
	DependencyScanningInjectionEnabled types.Bool   `tfsdk:"dependency_scanning_injection_enabled"`
	CodeQLEnabled                      types.Bool   `tfsdk:"codeql_enabled"`
	AutofixEnabled                     types.Bool   `tfsdk:"autofix_enabled"`
	MalwareAlertsEnabled               types.Bool   `tfsdk:"malware_alerts_enabled"`
	IsBundledSKU                       types.Bool   `tfsdk:"is_bundled_sku"`
	SecretProtectionLastChangedDate    types.String `tfsdk:"secret_protection_last_changed_date"`
	SecretProtectionChangedBy          types.String `tfsdk:"secret_protection_changed_by"`
	CodeSecurityLastChangedDate        types.String `tfsdk:"code_security_last_changed_date"`
	CodeSecurityChangedBy              types.String `tfsdk:"code_security_changed_by"`
}

func (r *RepositoryEnablementResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_advanced_security_repository_enablement"
}

// repositoryEnablementFlag is an optional, server-defaulted boolean setting.
func repositoryEnablementFlag(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

func (r *RepositoryEnablementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Manages the Advanced Security settings of one repository: GitHub Secret Protection and GitHub Code Security with its features. " +
			"Enabling either bills the organisation per active committer, and needs an Azure subscription linked to it. " +
			"Destroying the resource switches Secret Protection and Code Security off.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The `project_id/repository_id` of the settings.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID or name of the project of the repository. Changing it forces a new resource.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"repository_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID or name of the repository. Changing it forces a new resource.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"secret_protection_enabled":             repositoryEnablementFlag("Whether Secret Protection is enabled for the repository."),
			"code_security_enabled":                 repositoryEnablementFlag("Whether Code Security is enabled for the repository."),
			"dependabot_enabled":                    repositoryEnablementFlag("Whether Dependabot alerts are enabled. Part of Code Security; the service leaves it unset until it is set once."),
			"dependency_scanning_injection_enabled": repositoryEnablementFlag("Whether the dependency scanning task is injected into pipelines. Part of Code Security; the service leaves it unset until it is set once."),
			"codeql_enabled":                        repositoryEnablementFlag("Whether CodeQL default setup is used. Part of Code Security; the service leaves it unset until it is set once."),
			"autofix_enabled":                       repositoryEnablementFlag("Whether Copilot Autofix is enabled. Part of Code Security; the service leaves it unset until it is set once."),
			"malware_alerts_enabled":                repositoryEnablementFlag("Whether alerts are raised for malware in dependencies. Part of Code Security; the service leaves it unset until it is set once."),
			"is_bundled_sku": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the organisation uses the bundled Advanced Security SKU.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"secret_protection_last_changed_date": schema.StringAttribute{Computed: true, Description: "When the Secret Protection status was last changed, as an RFC 3339 timestamp."},
			"secret_protection_changed_by":        schema.StringAttribute{Computed: true, Description: "The ID of the identity that last changed the Secret Protection status."},
			"code_security_last_changed_date":     schema.StringAttribute{Computed: true, Description: "When the Code Security status was last changed, as an RFC 3339 timestamp."},
			"code_security_changed_by":            schema.StringAttribute{Computed: true, Description: "The ID of the identity that last changed the Code Security status."},
		},
	}
}

func (r *RepositoryEnablementResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// repositoryEnablementID is the resource ID of a repository's settings.
func repositoryEnablementID(project, repository string) string {
	return project + "/" + repository
}

// repositoryEnablementUpdateBody builds the request body from the plan: only
// the settings that are set (known and not null) are sent. ok is false when
// none is.
func repositoryEnablementUpdateBody(m repositoryEnablementModel) (body advancedsecurity.RepoEnablement, ok bool) {
	secret := advancedsecurity.SecretProtectionFeatures{SecretProtectionEnabled: advsecBoolPointer(m.SecretProtectionEnabled)}
	code := advancedsecurity.CodeSecurityFeatures{
		CodeSecurityEnabled:                advsecBoolPointer(m.CodeSecurityEnabled),
		DependabotEnabled:                  advsecBoolPointer(m.DependabotEnabled),
		DependencyScanningInjectionEnabled: advsecBoolPointer(m.DependencyScanningInjectionEnabled),
		CodeQLEnabled:                      advsecBoolPointer(m.CodeQLEnabled),
		AutofixEnabled:                     advsecBoolPointer(m.AutofixEnabled),
		MalwareAlertsEnabled:               advsecBoolPointer(m.MalwareAlertsEnabled),
	}
	if secret.SecretProtectionEnabled != nil {
		body.SecretProtectionFeatures = &secret
		ok = true
	}
	if code != (advancedsecurity.CodeSecurityFeatures{}) {
		body.CodeSecurityFeatures = &code
		ok = true
	}
	return body, ok
}

// repositoryEnablementDifference names what a read still shows differently from
// the settings that were written, or "" when it matches.
func repositoryEnablementDifference(want advancedsecurity.RepoEnablement, got *advancedsecurity.RepoEnablement) string {
	var differences []string
	check := func(name string, w, g *bool) {
		if w != nil && (g == nil || *g != *w) {
			differences = append(differences, fmt.Sprintf("%s is %s, want %t", name, advsecBoolText(g), *w))
		}
	}
	var gotSecret *advancedsecurity.SecretProtectionFeatures
	var gotCode *advancedsecurity.CodeSecurityFeatures
	if got != nil {
		gotSecret, gotCode = got.SecretProtectionFeatures, got.CodeSecurityFeatures
	}
	if w := want.SecretProtectionFeatures; w != nil {
		var g *bool
		if gotSecret != nil {
			g = gotSecret.SecretProtectionEnabled
		}
		check("secretProtectionEnabled", w.SecretProtectionEnabled, g)
	}
	if w := want.CodeSecurityFeatures; w != nil {
		g := advancedsecurity.CodeSecurityFeatures{}
		if gotCode != nil {
			g = *gotCode
		}
		check("codeSecurityEnabled", w.CodeSecurityEnabled, g.CodeSecurityEnabled)
		check("dependabotEnabled", w.DependabotEnabled, g.DependabotEnabled)
		check("dependencyScanningInjectionEnabled", w.DependencyScanningInjectionEnabled, g.DependencyScanningInjectionEnabled)
		check("codeQLEnabled", w.CodeQLEnabled, g.CodeQLEnabled)
		check("autofixEnabled", w.AutofixEnabled, g.AutofixEnabled)
		check("malwareAlertsEnabled", w.MalwareAlertsEnabled, g.MalwareAlertsEnabled)
	}
	return strings.Join(differences, "; ")
}

// repositoryEnablementFromAPI fills the settings and the computed attributes of
// the model from a read. The identifying attributes are kept as configured,
// since the service accepts a name where the read answers with an ID.
func repositoryEnablementFromAPI(m repositoryEnablementModel, got *advancedsecurity.RepoEnablement) repositoryEnablementModel {
	e := advsecRepositoryEntryFromAPI(*got)
	m.ID = types.StringValue(repositoryEnablementID(m.ProjectID.ValueString(), m.RepositoryID.ValueString()))
	m.SecretProtectionEnabled = e.SecretProtectionEnabled
	m.CodeSecurityEnabled = e.CodeSecurityEnabled
	m.DependabotEnabled = e.DependabotEnabled
	m.DependencyScanningInjectionEnabled = e.DependencyScanningInjectionEnabled
	m.CodeQLEnabled = e.CodeQLEnabled
	m.AutofixEnabled = e.AutofixEnabled
	m.MalwareAlertsEnabled = e.MalwareAlertsEnabled
	m.IsBundledSKU = e.IsBundledSKU
	m.SecretProtectionLastChangedDate = e.SecretProtectionLastChangedDate
	m.SecretProtectionChangedBy = e.SecretProtectionChangedBy
	m.CodeSecurityLastChangedDate = e.CodeSecurityLastChangedDate
	m.CodeSecurityChangedBy = e.CodeSecurityChangedBy
	return m
}

// write sends the plan's settings, waits until a read shows them and returns
// the settled state.
func (r *RepositoryEnablementResource) write(ctx context.Context, plan repositoryEnablementModel) (repositoryEnablementModel, error) {
	c := advsecClient(r.client)
	if c == nil {
		return plan, fmt.Errorf("the provider has not been configured")
	}
	project, repository := plan.ProjectID.ValueString(), plan.RepositoryID.ValueString()
	body, hasBody := repositoryEnablementUpdateBody(plan)
	if hasBody {
		if err := c.UpdateRepositoryEnablement(ctx, project, repository, body); err != nil {
			return plan, fmt.Errorf("updating the Advanced Security settings of repository %q in project %q: %w", repository, project, err)
		}
	}

	var settled *advancedsecurity.RepoEnablement
	err := advsecSettleAfterWrite(ctx, "the Advanced Security settings of the repository", func(ctx context.Context) (string, error) {
		got, err := c.GetRepositoryEnablement(ctx, project, repository)
		if err != nil {
			return "", err
		}
		settled = got
		return repositoryEnablementDifference(body, got), nil
	})
	if err != nil {
		return plan, err
	}
	return repositoryEnablementFromAPI(plan, settled), nil
}

func (r *RepositoryEnablementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan repositoryEnablementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error creating Advanced Security repository enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *RepositoryEnablementResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	c := advsecClient(r.client)
	if c == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state repositoryEnablementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := c.GetRepositoryEnablement(ctx, state.ProjectID.ValueString(), state.RepositoryID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading Advanced Security repository enablement", err.Error())
		return
	}
	state = repositoryEnablementFromAPI(state, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *RepositoryEnablementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan repositoryEnablementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error updating Advanced Security repository enablement", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete switches Secret Protection and Code Security off: the settings of a
// repository cannot be removed.
func (r *RepositoryEnablementResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	c := advsecClient(r.client)
	if c == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state repositoryEnablementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	off := false
	err := c.UpdateRepositoryEnablement(ctx, state.ProjectID.ValueString(), state.RepositoryID.ValueString(), advancedsecurity.RepoEnablement{
		SecretProtectionFeatures: &advancedsecurity.SecretProtectionFeatures{SecretProtectionEnabled: &off},
		CodeSecurityFeatures:     &advancedsecurity.CodeSecurityFeatures{CodeSecurityEnabled: &off},
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error disabling Advanced Security for the repository", err.Error())
	}
}

// ImportState imports the settings of a repository by `project_id/repository_id`.
func (r *RepositoryEnablementResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	project, repository, ok := strings.Cut(req.ID, "/")
	if !ok || strings.TrimSpace(project) == "" || strings.TrimSpace(repository) == "" || strings.Contains(repository, "/") {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the import ID in the form project_id/repository_id, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), project)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("repository_id"), repository)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), repositoryEnablementID(project, repository))...)
}
