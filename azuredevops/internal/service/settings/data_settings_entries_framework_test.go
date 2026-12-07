//go:build all || settings

package settings

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adosettings "github.com/microsoft/azure-devops-go-api/azuredevops/v7/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// settingsEntriesFakeClient records the arguments of the reads and answers with entries / err.
type settingsEntriesFakeClient struct {
	entries map[string]interface{}
	err     error

	hostArgs  []adosettings.GetEntriesArgs
	scopeArgs []adosettings.GetEntriesForScopeArgs
}

func (f *settingsEntriesFakeClient) GetEntries(_ context.Context, args adosettings.GetEntriesArgs) (*map[string]interface{}, error) {
	f.hostArgs = append(f.hostArgs, args)
	if f.err != nil {
		return nil, f.err
	}
	return &f.entries, nil
}

func (f *settingsEntriesFakeClient) GetEntriesForScope(_ context.Context, args adosettings.GetEntriesForScopeArgs) (*map[string]interface{}, error) {
	f.scopeArgs = append(f.scopeArgs, args)
	if f.err != nil {
		return nil, f.err
	}
	return &f.entries, nil
}

func (f *settingsEntriesFakeClient) RemoveEntries(context.Context, adosettings.RemoveEntriesArgs) error {
	return errors.New("the data source never writes")
}

func (f *settingsEntriesFakeClient) RemoveEntriesForScope(context.Context, adosettings.RemoveEntriesForScopeArgs) error {
	return errors.New("the data source never writes")
}

func (f *settingsEntriesFakeClient) SetEntries(context.Context, adosettings.SetEntriesArgs) error {
	return errors.New("the data source never writes")
}

func (f *settingsEntriesFakeClient) SetEntriesForScope(context.Context, adosettings.SetEntriesForScopeArgs) error {
	return errors.New("the data source never writes")
}

// settingsEntriesRead runs Read with the given optional config strings (empty means null).
func settingsEntriesRead(t *testing.T, c *client.AggregatedClient, scopeName, scopeValue, key string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := NewSettingsEntriesDataSource()
	if c != nil {
		var cResp datasource.ConfigureResponse
		ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: c}, &cResp)
		require.False(t, cResp.Diagnostics.HasError(), "%v", cResp.Diagnostics)
	}
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	require.Empty(t, sResp.Schema.ValidateImplementation(ctx))
	typ := sResp.Schema.Type().TerraformType(ctx)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.(tftypes.Object).AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for name, text := range map[string]string{"scope_name": scopeName, "scope_value": scopeValue, "key": key} {
		if text != "" {
			vals[name] = tftypes.NewValue(tftypes.String, text)
		}
	}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}, resp)
	return resp
}

func settingsEntriesStateEntries(t *testing.T, resp *datasource.ReadResponse) map[string]string {
	t.Helper()
	var entries map[string]string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("entries"), &entries).HasError())
	return entries
}

func TestSettingsEntriesDataSource_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewSettingsEntriesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_settings_entries", resp.TypeName)
}

func TestSettingsEntriesDataSource_HostScopeReadsTheHostEntriesAsJSON(t *testing.T) {
	fake := &settingsEntriesFakeClient{entries: map[string]interface{}{
		"Contoso/Flag":   true,
		"Contoso/Mode":   "eachMember",
		"Contoso/Limits": map[string]interface{}{"max": 731.0, "min": 30.0},
	}}
	resp := settingsEntriesRead(t, &client.AggregatedClient{SettingsClient: fake, Ctx: context.Background()}, "", "", "")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.hostArgs, 1)
	assert.Empty(t, fake.scopeArgs)
	assert.Equal(t, "host", *fake.hostArgs[0].UserScope)
	assert.Empty(t, *fake.hostArgs[0].Key)

	assert.Equal(t, map[string]string{
		"Contoso/Flag":   "true",
		"Contoso/Mode":   `"eachMember"`,
		"Contoso/Limits": `{"max":731,"min":30}`,
	}, settingsEntriesStateEntries(t, resp))

	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "host///", id)
}

func TestSettingsEntriesDataSource_NamedScopeAndKeyPrefixGoToTheScopeRoute(t *testing.T) {
	fake := &settingsEntriesFakeClient{entries: map[string]interface{}{"General/Settings": map[string]interface{}{"a": nil}}}
	resp := settingsEntriesRead(t, &client.AggregatedClient{SettingsClient: fake, Ctx: context.Background()}, "project", "11111111-2222-3333-4444-555555555555", "Pipelines")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Empty(t, fake.hostArgs)
	require.Len(t, fake.scopeArgs, 1)
	assert.Equal(t, "host", *fake.scopeArgs[0].UserScope)
	assert.Equal(t, "project", *fake.scopeArgs[0].ScopeName)
	assert.Equal(t, "11111111-2222-3333-4444-555555555555", *fake.scopeArgs[0].ScopeValue)
	assert.Equal(t, "Pipelines", *fake.scopeArgs[0].Key)

	assert.Equal(t, map[string]string{"General/Settings": `{"a":null}`}, settingsEntriesStateEntries(t, resp))
	var id string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, "host/project/11111111-2222-3333-4444-555555555555/Pipelines", id)
}

func TestSettingsEntriesDataSource_NothingFoundIsAnEmptyMap(t *testing.T) {
	fake := &settingsEntriesFakeClient{}
	resp := settingsEntriesRead(t, &client.AggregatedClient{SettingsClient: fake, Ctx: context.Background()}, "", "", "")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	entries := settingsEntriesStateEntries(t, resp)
	assert.NotNil(t, entries)
	assert.Empty(t, entries)
}

func TestSettingsEntriesDataSource_ServiceErrorIsReturned(t *testing.T) {
	resp := settingsEntriesRead(t, &client.AggregatedClient{SettingsClient: &settingsEntriesFakeClient{err: errors.New("service says no")}, Ctx: context.Background()}, "", "", "")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service says no")
}

func TestSettingsEntriesDataSource_UnconfiguredClientIsAnError(t *testing.T) {
	resp := settingsEntriesRead(t, nil, "", "", "")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not configured")
}

func TestSettingsEntriesDataSource_WrongProviderDataTypeIsAnError(t *testing.T) {
	var resp datasource.ConfigureResponse
	NewSettingsEntriesDataSource().(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: 42}, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestSettingsEntriesPatterns(t *testing.T) {
	for _, ok := range []string{"Pipelines", "Pipelines/General/Settings", "Features/ms.azure-artifacts.feature", "A_b~c"} {
		assert.True(t, settingsEntriesKeyPattern.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "/Pipelines", "Pipelines/", "a//b", "a b", "a?b=c", "a/../b "} {
		assert.False(t, settingsEntriesKeyPattern.MatchString(bad), bad)
	}
	assert.True(t, settingsEntriesScopeNamePattern.MatchString("project"))
	assert.False(t, settingsEntriesScopeNamePattern.MatchString("pro/ject"))
	assert.False(t, settingsEntriesScopeNamePattern.MatchString("1project"))
	assert.True(t, settingsEntriesScopeValuePattern.MatchString("11111111-2222-3333-4444-555555555555"))
	assert.False(t, settingsEntriesScopeValuePattern.MatchString("a/b"))
}

func TestSettingsEntriesDataSource_ValidatorsRefuseDotSegments(t *testing.T) {
	ctx := context.Background()
	var sResp datasource.SchemaResponse
	NewSettingsEntriesDataSource().Schema(ctx, datasource.SchemaRequest{}, &sResp)
	typ := sResp.Schema.Type().TerraformType(ctx)

	rejects := func(attr, value string) bool {
		vals := map[string]tftypes.Value{}
		for name, at := range typ.(tftypes.Object).AttributeTypes {
			vals[name] = tftypes.NewValue(at, nil)
		}
		vals[attr] = tftypes.NewValue(tftypes.String, value)
		if attr == "scope_name" || attr == "scope_value" {
			vals["scope_name"] = tftypes.NewValue(tftypes.String, "project")
			vals["scope_value"] = tftypes.NewValue(tftypes.String, "abc")
			vals[attr] = tftypes.NewValue(tftypes.String, value)
		}
		return settingsEntriesValidatorsReject(ctx, t, sResp.Schema, tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)})
	}
	assert.True(t, rejects("key", "../x"))
	assert.True(t, rejects("key", "a/./b"))
	assert.True(t, rejects("key", ".."))
	assert.True(t, rejects("scope_value", ".."))
	assert.False(t, rejects("key", "a/.hidden/b..c"))
	assert.False(t, rejects("scope_value", "1.2"))
}

// TestSettingsEntriesDataSource_ValidatorsRefuseHalfAScope runs the schema's own
// validators: a scope name without a value (and the reverse) is refused.
func TestSettingsEntriesDataSource_ValidatorsRefuseHalfAScope(t *testing.T) {
	ctx := context.Background()
	ds := NewSettingsEntriesDataSource()
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	typ := sResp.Schema.Type().TerraformType(ctx)

	validate := func(scopeName, scopeValue string) bool {
		vals := map[string]tftypes.Value{}
		for name, at := range typ.(tftypes.Object).AttributeTypes {
			vals[name] = tftypes.NewValue(at, nil)
		}
		if scopeName != "" {
			vals["scope_name"] = tftypes.NewValue(tftypes.String, scopeName)
		}
		if scopeValue != "" {
			vals["scope_value"] = tftypes.NewValue(tftypes.String, scopeValue)
		}
		config := tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}
		return settingsEntriesValidatorsReject(ctx, t, sResp.Schema, config)
	}
	assert.False(t, validate("", ""), "no scope is fine")
	assert.False(t, validate("project", "abc"), "both set is fine")
	assert.True(t, validate("project", ""), "scope_name alone is refused")
	assert.True(t, validate("", "abc"), "scope_value alone is refused")
}

// settingsEntriesValidatorsReject runs every string validator of the schema
// against the config and reports whether any of them raised an error.
func settingsEntriesValidatorsReject(ctx context.Context, t *testing.T, s dsschema.Schema, config tfsdk.Config) bool {
	t.Helper()
	rejected := false
	for name, attr := range s.Attributes {
		stringAttr, ok := attr.(dsschema.StringAttribute)
		if !ok {
			continue
		}
		var value types.String
		require.False(t, config.GetAttribute(ctx, path.Root(name), &value).HasError())
		if value.IsNull() {
			continue
		}
		for _, v := range stringAttr.Validators {
			req := validator.StringRequest{Path: path.Root(name), PathExpression: path.MatchRoot(name), Config: config, ConfigValue: value}
			var resp validator.StringResponse
			v.ValidateString(ctx, req, &resp)
			if resp.Diagnostics.HasError() {
				rejected = true
			}
		}
	}
	return rejected
}
