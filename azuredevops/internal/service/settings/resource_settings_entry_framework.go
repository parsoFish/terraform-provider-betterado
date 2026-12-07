package settings

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                   = (*SettingsEntryResource)(nil)
	_ resource.ResourceWithConfigure      = (*SettingsEntryResource)(nil)
	_ resource.ResourceWithImportState    = (*SettingsEntryResource)(nil)
	_ resource.ResourceWithValidateConfig = (*SettingsEntryResource)(nil)
)

// SettingsEntryResource is the terraform-plugin-framework implementation of
// betterado_settings_entry: one entry of the organisation's settings store,
// organisation-wide or in a named scope such as a project.
type SettingsEntryResource struct {
	client *client.AggregatedClient
}

// NewSettingsEntryResource returns a new resource.Resource.
func NewSettingsEntryResource() resource.Resource {
	return &SettingsEntryResource{}
}

type settingsEntryModel struct {
	ID         types.String `tfsdk:"id"`
	Key        types.String `tfsdk:"key"`
	Value      types.String `tfsdk:"value"`
	UserScope  types.String `tfsdk:"user_scope"`
	ScopeName  types.String `tfsdk:"scope_name"`
	ScopeValue types.String `tfsdk:"scope_value"`
}

func (m settingsEntryModel) address() settingsEntryAddress {
	return settingsEntryAddress{
		userScope:  m.UserScope.ValueString(),
		scopeName:  m.ScopeName.ValueString(),
		scopeValue: m.ScopeValue.ValueString(),
		key:        m.Key.ValueString(),
	}
}

func (r *SettingsEntryResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_settings_entry"
}

func (r *SettingsEntryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one entry of the Azure DevOps settings store: a JSON value at a slash-separated key, " +
			"organisation-wide or in a named scope such as a project. The entries the service and other resources " +
			"keep there are not managed here: creating an entry that already exists fails (import it to adopt it), " +
			"and the keys of `betterado_project_pipeline_settings` and `betterado_project_features` are refused. " +
			"Destroying the resource removes the entry and any entries beneath its key.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<user_scope>/<scope_name>/<scope_value>/<key>`, with the scope name and value empty for an organisation-wide entry.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"key": schema.StringAttribute{
				Required: true,
				Description: "The slash-separated path that identifies the entry, for example `Contoso/Reports/Layout`. " +
					"Each segment may contain letters, digits, `.`, `_`, `~` and `-`. Changing it replaces the entry.",
				Validators: []validator.String{settingsEntryKeyValidator{}},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"value": schema.StringAttribute{
				Required: true,
				Description: "The value stored at the key, as a JSON document (a string, boolean, number, array or object), " +
					"for example `jsonencode(true)`. `null` is refused: the service removes an entry set to null.",
				Validators: []validator.String{settingsEntryValueValidator{}},
			},
			"user_scope": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(settingsEntryHostScope),
				Description: "Whose entry this is. Only `host` (all users of the organisation) is managed; the `me` scope holds " +
					"one person's interface preferences. Changing it replaces the entry.",
				Validators: []validator.String{
					stringvalidator.OneOf(settingsEntryHostScope),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"scope_name": schema.StringAttribute{
				Optional: true,
				Description: "The kind of named scope the entry lives in, for example `project`. Set together with `scope_value`; " +
					"leave both unset for an organisation-wide entry. Changing it replaces the entry.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(settingsEntryScopeNamePattern, "must be a scope kind such as project"),
					stringvalidator.AlsoRequires(path.MatchRoot("scope_value")),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"scope_value": schema.StringAttribute{
				Optional: true,
				Description: "The id of the scope, for example a project id. Set together with `scope_name`. " +
					"Changing it replaces the entry.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("scope_name")),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

// ValidateConfig requires a project or team id when the scope names one.
func (r *SettingsEntryResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var name, value types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("scope_name"), &name)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("scope_value"), &value)...)
	if resp.Diagnostics.HasError() || name.IsNull() || name.IsUnknown() || value.IsNull() || value.IsUnknown() {
		return
	}
	switch name.ValueString() {
	case "project", "team":
		if !settingsEntryUUIDPattern.MatchString(value.ValueString()) {
			resp.Diagnostics.AddAttributeError(path.Root("scope_value"), "Invalid scope_value",
				fmt.Sprintf("a %s scope is identified by the %s id (a UUID), got %q", name.ValueString(), name.ValueString(), value.ValueString()))
		}
	}
}

func (r *SettingsEntryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

func (r *SettingsEntryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan settingsEntryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	addr := plan.address()
	value, err := settingsEntryParseValue(plan.Value.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("value"), "Invalid value", err.Error())
		return
	}

	_, exists, err := settingsEntryGet(ctx, r.client.SettingsClient, addr)
	if err != nil {
		resp.Diagnostics.AddError("reading settings entry before create", err.Error())
		return
	}
	if exists {
		resp.Diagnostics.AddError("Settings entry already exists",
			fmt.Sprintf("an entry at %q already exists in this scope and may be owned by the service or another tool; "+
				"import it with id %q to manage it", addr.key, settingsEntryID(addr.userScope, addr.scopeName, addr.scopeValue, addr.key)))
		return
	}

	if err := settingsEntrySet(ctx, r.client.SettingsClient, addr, value); err != nil {
		resp.Diagnostics.AddError("creating settings entry", err.Error())
		return
	}
	want := plan.Value.ValueString()
	if err := settingsEntryAwait(ctx, r.client.SettingsClient, addr, "show the value written", func(got interface{}, found bool) bool {
		return found && settingsEntryMatches(got, want)
	}); err != nil {
		resp.Diagnostics.AddError("waiting for settings entry", err.Error())
		return
	}

	plan.ID = types.StringValue(settingsEntryID(addr.userScope, addr.scopeName, addr.scopeValue, addr.key))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SettingsEntryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state settingsEntryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	value, found, err := settingsEntryGet(ctx, r.client.SettingsClient, state.address())
	if err != nil {
		resp.Diagnostics.AddError("reading settings entry", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	// Keep the practitioner's own rendering of the JSON when it means the same.
	if state.Value.IsNull() || state.Value.IsUnknown() || !settingsEntryMatches(value, state.Value.ValueString()) {
		encoded, err := settingsEntryEncodeValue(value)
		if err != nil {
			resp.Diagnostics.AddError("encoding settings entry value", err.Error())
			return
		}
		state.Value = types.StringValue(encoded)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *SettingsEntryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan settingsEntryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	addr := plan.address()
	value, err := settingsEntryParseValue(plan.Value.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("value"), "Invalid value", err.Error())
		return
	}
	if err := settingsEntrySet(ctx, r.client.SettingsClient, addr, value); err != nil {
		resp.Diagnostics.AddError("updating settings entry", err.Error())
		return
	}
	want := plan.Value.ValueString()
	if err := settingsEntryAwait(ctx, r.client.SettingsClient, addr, "show the new value", func(got interface{}, found bool) bool {
		return found && settingsEntryMatches(got, want)
	}); err != nil {
		resp.Diagnostics.AddError("waiting for settings entry", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SettingsEntryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state settingsEntryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	addr := state.address()
	if err := settingsEntryRemove(ctx, r.client.SettingsClient, addr); err != nil {
		resp.Diagnostics.AddError("deleting settings entry", err.Error())
		return
	}
	if err := settingsEntryAwait(ctx, r.client.SettingsClient, addr, "disappear", func(_ interface{}, found bool) bool {
		return !found
	}); err != nil {
		resp.Diagnostics.AddError("waiting for settings entry removal", err.Error())
	}
}

func (r *SettingsEntryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	userScope, scopeName, scopeValue, key, err := settingsEntryParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	state := settingsEntryModel{
		ID:         types.StringValue(req.ID),
		Key:        types.StringValue(key),
		Value:      types.StringNull(),
		UserScope:  types.StringValue(userScope),
		ScopeName:  types.StringNull(),
		ScopeValue: types.StringNull(),
	}
	if scopeName != "" {
		state.ScopeName = types.StringValue(scopeName)
		state.ScopeValue = types.StringValue(scopeValue)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// settingsEntryMatches reports whether the JSON document want means the value
// the service holds.
func settingsEntryMatches(got interface{}, want string) bool {
	encoded, err := settingsEntryEncodeValue(got)
	if err != nil {
		return false
	}
	return settingsEntryValuesEqual(encoded, want)
}

// settingsEntryKeyValidator rejects a key the service cannot hold or another resource owns.
type settingsEntryKeyValidator struct{}

func (settingsEntryKeyValidator) Description(context.Context) string {
	return "must be a slash-separated entry path of plain segments"
}

func (v settingsEntryKeyValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (settingsEntryKeyValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if msg := settingsEntryValidateKey(req.ConfigValue.ValueString()); msg != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid key", msg)
	}
}

// settingsEntryValueValidator rejects a value that is not one non-null JSON document.
type settingsEntryValueValidator struct{}

func (settingsEntryValueValidator) Description(context.Context) string {
	return "must be one non-null JSON document"
}

func (v settingsEntryValueValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (settingsEntryValueValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := settingsEntryParseValue(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", err.Error())
	}
}
