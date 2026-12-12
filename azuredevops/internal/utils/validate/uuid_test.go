//go:build all || utils || path

package validate

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

const validateTestUUID = "6c1f1c3e-6b2a-4a43-9f0e-2f5d3f8f2d11"

func validateRunUUIDValidator(t *testing.T, v validator.String, attr string, value types.String) diag.Diagnostics {
	t.Helper()
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{
		Path:        path.Root(attr),
		ConfigValue: value,
	}, resp)
	return resp.Diagnostics
}

func TestUUIDString_acceptsAndRejects(t *testing.T) {
	accepted := []types.String{
		types.StringValue(validateTestUUID),
		types.StringValue(strings.ToUpper(validateTestUUID)),
		types.StringNull(),
		types.StringUnknown(),
	}
	for _, v := range accepted {
		require.False(t, validateRunUUIDValidator(t, UUIDString(), "id", v).HasError(), "value %s", v)
	}

	for _, bad := range []string{"", "Contoso Web", "not-a-uuid", validateTestUUID + "0", "6c1f1c3e6b2a4a439f0e2f5d3f8f2d1"} {
		diags := validateRunUUIDValidator(t, UUIDString(), "service_endpoint_id", types.StringValue(bad))
		require.True(t, diags.HasError(), "value %q must be rejected", bad)
		detail := diags[0].Detail()
		require.Contains(t, detail, "service_endpoint_id", "the message names the attribute")
		require.Contains(t, detail, "UUID", "the message says what is expected")
	}
}

func TestUUIDString_projectID_saysNameIsNotAccepted(t *testing.T) {
	require.False(t, validateRunUUIDValidator(t, UUIDString(), "project_id", types.StringValue(validateTestUUID)).HasError())
	require.False(t, validateRunUUIDValidator(t, UUIDString(), "project_id", types.StringUnknown()).HasError())

	diags := validateRunUUIDValidator(t, UUIDString(), "project_id", types.StringValue("Contoso Web"))
	require.True(t, diags.HasError())
	detail := diags[0].Detail()
	require.Contains(t, detail, "project_id")
	require.Contains(t, detail, "UUID")
	require.Contains(t, detail, "not its name")
	require.Contains(t, detail, "data.betterado_project")
}

func TestParseUUIDAttribute(t *testing.T) {
	var diags diag.Diagnostics
	got, ok := ParseUUIDAttribute(&diags, path.Root("id"), validateTestUUID)
	require.True(t, ok)
	require.False(t, diags.HasError())
	require.Equal(t, validateTestUUID, got.String())

	got, ok = ParseUUIDAttribute(&diags, path.Root("id"), "Fabrikam/123")
	require.False(t, ok)
	require.True(t, diags.HasError())
	require.Equal(t, "00000000-0000-0000-0000-000000000000", got.String())
	require.Contains(t, diags[0].Detail(), `"id"`)
	require.Contains(t, diags[0].Detail(), "Fabrikam/123")

	var projectDiags diag.Diagnostics
	_, ok = ParseUUIDAttribute(&projectDiags, path.Root("project_id"), "Contoso Web")
	require.False(t, ok)
	require.Contains(t, projectDiags[0].Detail(), "not its name")
	require.Contains(t, projectDiags[0].Detail(), "data.betterado_project")
	attrDiag, isAttr := projectDiags[0].(diag.DiagnosticWithPath)
	require.True(t, isAttr, "the diagnostic is attached to the attribute")
	require.True(t, attrDiag.Path().Equal(path.Root("project_id")))
}

func TestParseUUIDAttributePtr(t *testing.T) {
	var diags diag.Diagnostics
	got, ok := ParseUUIDAttributePtr(&diags, path.Root("process_id"), validateTestUUID)
	require.True(t, ok)
	require.NotNil(t, got)
	require.Equal(t, validateTestUUID, got.String())

	got, ok = ParseUUIDAttributePtr(&diags, path.Root("process_id"), "Fabrikam Agile")
	require.False(t, ok)
	require.Nil(t, got)
	require.True(t, diags.HasError())
	require.Contains(t, diags[0].Detail(), "process_id")
}

func TestParseUUIDPtr(t *testing.T) {
	got, err := ParseUUIDPtr("process_id", validateTestUUID)
	require.NoError(t, err)
	require.Equal(t, validateTestUUID, got.String())

	got, err = ParseUUIDPtr("process_id", "Fabrikam Agile")
	require.Error(t, err)
	require.Nil(t, got)
	require.Contains(t, err.Error(), "process_id")
	require.Contains(t, err.Error(), "UUID")
}

func TestUUIDStringOrEmpty(t *testing.T) {
	require.False(t, validateRunUUIDValidator(t, UUIDStringOrEmpty(), "service_endpoint_id", types.StringValue("")).HasError())
	require.False(t, validateRunUUIDValidator(t, UUIDStringOrEmpty(), "service_endpoint_id", types.StringValue(validateTestUUID)).HasError())
	require.False(t, validateRunUUIDValidator(t, UUIDStringOrEmpty(), "service_endpoint_id", types.StringUnknown()).HasError())
	require.True(t, validateRunUUIDValidator(t, UUIDStringOrEmpty(), "service_endpoint_id", types.StringValue("Contoso Web")).HasError())
	require.True(t, validateRunUUIDValidator(t, UUIDString(), "service_endpoint_id", types.StringValue("")).HasError(), "UUIDString rejects the empty string")
}

func TestUUIDStringCanonical(t *testing.T) {
	for _, ok := range []string{validateTestUUID, strings.ToUpper(validateTestUUID)} {
		require.False(t, validateRunUUIDValidator(t, UUIDStringCanonical(), "feed_id", types.StringValue(ok)).HasError(), ok)
	}
	// uuid.Parse takes these; the canonical validator does not, and says what it wants.
	for _, bad := range []string{"{" + validateTestUUID + "}", "urn:uuid:" + validateTestUUID, strings.ReplaceAll(validateTestUUID, "-", ""), "", "Contoso Web"} {
		diags := validateRunUUIDValidator(t, UUIDStringCanonical(), "feed_id", types.StringValue(bad))
		require.True(t, diags.HasError(), "%q", bad)
		require.Contains(t, diags[0].Detail(), "feed_id")
		require.Contains(t, diags[0].Detail(), "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx")
	}
	require.False(t, validateRunUUIDValidator(t, UUIDStringCanonical(), "feed_id", types.StringUnknown()).HasError())
	require.False(t, validateRunUUIDValidator(t, UUIDStringCanonical(), "feed_id", types.StringNull()).HasError())
	// And UUIDString keeps taking the forms uuid.Parse takes, which is what 2.0.2's MustParse took.
	require.False(t, validateRunUUIDValidator(t, UUIDString(), "project_id", types.StringValue("{"+validateTestUUID+"}")).HasError())
}

func TestUUIDStringCanonicalOrEmpty(t *testing.T) {
	v := UUIDStringCanonicalOrEmpty()
	require.False(t, validateRunUUIDValidator(t, v, "team_id", types.StringValue("")).HasError())
	require.False(t, validateRunUUIDValidator(t, v, "team_id", types.StringValue(validateTestUUID)).HasError())
	require.True(t, validateRunUUIDValidator(t, v, "team_id", types.StringValue("{"+validateTestUUID+"}")).HasError())
	require.True(t, validateRunUUIDValidator(t, v, "team_id", types.StringValue("Contoso Web")).HasError())
}

func TestUUIDProblem_pathReadsAsAttribute(t *testing.T) {
	cases := map[string]struct {
		attr path.Path
		want string
	}{
		"root":   {path.Root("id"), `"id"`},
		"list":   {path.Root("ids").AtListIndex(2), `"ids[2]"`},
		"set":    {path.Root("subscription_ids").AtSetValue(types.StringValue("not-a-uuid")), `"subscription_ids"`},
		"map":    {path.Root("endpoints").AtMapKey("prod"), `"endpoints[\"prod\"]"`},
		"nested": {path.Root("jobs").AtListIndex(0).AtName("steps").AtListIndex(1).AtName("task_id"), `"jobs[0].steps[1].task_id"`},
		"setBlk": {path.Root("scopes").AtSetValue(types.StringValue("x")).AtName("id"), `"scopes.id"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var diags diag.Diagnostics
			_, ok := ParseUUIDAttribute(&diags, c.attr, "bad")
			require.False(t, ok)
			detail := diags[0].Detail()
			require.Contains(t, detail, `"bad" given for `+c.want+` is not a UUID`)
			require.NotContains(t, detail, "Value(")
		})
	}
}
