package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adosettings "github.com/microsoft/azure-devops-go-api/azuredevops/v7/settings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// settingsEntriesUserScope is the only user scope the data source reads: the
// entries every user of the organisation sees. The "me" scope holds one
// person's UI preferences and is not exposed.
const settingsEntriesUserScope = "host"

var (
	// settingsEntriesKeyPattern is a slash-separated entry path. The SDK
	// substitutes the key into the route unescaped, so only characters that
	// are safe in a path are accepted.
	settingsEntriesKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*$`)

	settingsEntriesScopeNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)

	settingsEntriesScopeValuePattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
)

// settingsEntriesNoDotSegments refuses a "." or ".." path segment: the SDK puts
// the key and the scope value into the route unescaped, and the character class
// of the patterns lets a dot-only segment through.
type settingsEntriesNoDotSegments struct{}

func (settingsEntriesNoDotSegments) Description(context.Context) string {
	return "must not contain a '.' or '..' path segment"
}

func (v settingsEntriesNoDotSegments) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v settingsEntriesNoDotSegments) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, segment := range strings.Split(req.ConfigValue.ValueString(), "/") {
		if segment == "." || segment == ".." {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid path segment", fmt.Sprintf("%s %s, got %q.", req.Path, v.Description(ctx), req.ConfigValue.ValueString()))
			return
		}
	}
}

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*settingsEntriesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*settingsEntriesDataSource)(nil)
)

// NewSettingsEntriesDataSource is the constructor for the framework provider.
func NewSettingsEntriesDataSource() datasource.DataSource {
	return &settingsEntriesDataSource{}
}

// settingsEntriesDataSource implements the betterado_settings_entries data
// source: the settings entries every user sees, in the organisation or in a
// named scope such as a project.
type settingsEntriesDataSource struct {
	settings adosettings.Client
}

type settingsEntriesDataModel struct {
	ID         types.String `tfsdk:"id"`
	ScopeName  types.String `tfsdk:"scope_name"`
	ScopeValue types.String `tfsdk:"scope_value"`
	Key        types.String `tfsdk:"key"`
	Entries    types.Map    `tfsdk:"entries"`
}

func (d *settingsEntriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_settings_entries"
}

func (d *settingsEntriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the settings entries of the Azure DevOps organization (a key/value store every user " +
			"of the organization sees), either organization-wide or in a named scope such as a project. Only the entries shared by all " +
			"users are read, never the personal preferences of the signed-in user.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`host/<scope_name>/<scope_value>/<key>`, with the parts that were not set left empty.",
			},
			"scope_name": schema.StringAttribute{
				Optional:    true,
				Description: "The kind of scope to read, for example `project`. Leave unset to read the organization-wide entries. Set together with `scope_value`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(settingsEntriesScopeNamePattern, "must be a scope name such as project (letters and digits)"),
					stringvalidator.AlsoRequires(path.MatchRoot("scope_value")),
				},
			},
			"scope_value": schema.StringAttribute{
				Optional:    true,
				Description: "The value of the scope, for example the ID of the project. Set together with `scope_name`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(settingsEntriesScopeValuePattern, "must be a scope value such as a project ID (letters, digits, '.', '_', '~' and '-')"),
					settingsEntriesNoDotSegments{},
					stringvalidator.AlsoRequires(path.MatchRoot("scope_name")),
				},
			},
			"key": schema.StringAttribute{
				Optional:    true,
				Description: "Only read the entries under this slash-separated path, for example `Pipelines`. Leave unset to read every entry of the scope.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(settingsEntriesKeyPattern, "must be slash-separated segments with none empty, each of letters, digits, '.', '_', '~' and '-'"),
					settingsEntriesNoDotSegments{},
				},
			},
			"entries": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The entries found, keyed by their path relative to `key` (the whole path when `key` is unset). Each value is the entry's value as JSON, for use with `jsondecode()`.",
			},
		},
	}
}

func (d *settingsEntriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.settings = c.SettingsClient
}

func (d *settingsEntriesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.settings == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_settings_entries: provider client not configured")
		return
	}

	var config settingsEntriesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scopeName, scopeValue, key := config.ScopeName.ValueString(), config.ScopeValue.ValueString(), config.Key.ValueString()

	var (
		found *map[string]interface{}
		err   error
	)
	if scopeName != "" {
		found, err = d.settings.GetEntriesForScope(ctx, adosettings.GetEntriesForScopeArgs{
			UserScope:  converter.String(settingsEntriesUserScope),
			ScopeName:  converter.String(scopeName),
			ScopeValue: converter.String(scopeValue),
			Key:        converter.String(key),
		})
	} else {
		found, err = d.settings.GetEntries(ctx, adosettings.GetEntriesArgs{
			UserScope: converter.String(settingsEntriesUserScope),
			Key:       converter.String(key),
		})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading settings entries", err.Error())
		return
	}

	rendered := map[string]string{}
	if found != nil {
		for entryKey, value := range *found {
			text, err := json.Marshal(value)
			if err != nil {
				resp.Diagnostics.AddError("Error encoding a settings entry", fmt.Sprintf("%s: %s", entryKey, err))
				return
			}
			rendered[entryKey] = string(text)
		}
	}
	entries, diags := types.MapValueFrom(ctx, types.StringType, rendered)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := settingsEntriesDataModel{
		ID:         types.StringValue(settingsEntriesUserScope + "/" + scopeName + "/" + scopeValue + "/" + key),
		ScopeName:  config.ScopeName,
		ScopeValue: config.ScopeValue,
		Key:        config.Key,
		Entries:    entries,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
