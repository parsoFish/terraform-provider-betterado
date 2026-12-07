//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func deliveryPlanTestValidate(t *testing.T, v []validator.String, value string) bool {
	t.Helper()
	for _, one := range v {
		resp := &validator.StringResponse{}
		one.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestDeliveryPlanResource_Schema(t *testing.T) {
	var resp resource.SchemaResponse
	NewDeliveryPlanResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	s := resp.Schema

	assert.True(t, s.Attributes["project_id"].IsRequired())
	assert.True(t, s.Attributes["name"].IsRequired())
	assert.True(t, s.Attributes["id"].IsComputed())
	assert.True(t, s.Attributes["card_settings"].IsOptional() && s.Attributes["card_settings"].IsComputed())
	assert.True(t, s.Attributes["created_by"].IsComputed() && !s.Attributes["created_by"].IsOptional())

	card := s.Attributes["card_settings"].(schema.SingleNestedAttribute).Attributes
	for _, name := range []string{"show_assigned_to", "show_child_rollup", "show_empty_fields", "show_id", "show_parent", "show_state", "show_tags", "assigned_to_display_format"} {
		assert.True(t, card[name].IsOptional() && card[name].IsComputed(), name)
	}
	// core_fields is derived by the service from the show_* settings: read-only.
	core := card["core_fields"]
	assert.True(t, core.IsComputed() && !core.IsOptional())
	for name, attribute := range core.(schema.ListNestedAttribute).NestedObject.Attributes {
		assert.True(t, attribute.IsComputed() && !attribute.IsOptional(), name)
	}
	assert.NotContains(t, card, "additional_fields", "the service rejects it, so it is not exposed")
}

func TestDeliveryPlanResource_Schema_Validators(t *testing.T) {
	var resp resource.SchemaResponse
	NewDeliveryPlanResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	card := resp.Schema.Attributes["card_settings"].(schema.SingleNestedAttribute).Attributes
	format := card["assigned_to_display_format"].(schema.StringAttribute).Validators

	for _, ok := range []string{"avatarOnly", "fullName", "avatarAndFullName"} {
		assert.True(t, deliveryPlanTestValidate(t, format, ok), ok)
	}
	for _, bad := range []string{"", "FullName", "avatar", "nameOnly"} {
		assert.False(t, deliveryPlanTestValidate(t, format, bad), bad)
	}

	name := resp.Schema.Attributes["name"].(schema.StringAttribute).Validators
	assert.True(t, deliveryPlanTestValidate(t, name, "Roadmap"))
	assert.False(t, deliveryPlanTestValidate(t, name, ""))
	assert.False(t, deliveryPlanTestValidate(t, name, "   "))

	mapping := resp.Schema.Attributes["team_backlog_mappings"].(schema.ListNestedAttribute).NestedObject.Attributes
	teamID := mapping["team_id"].(schema.StringAttribute).Validators
	assert.True(t, deliveryPlanTestValidate(t, teamID, "33333333-3333-3333-3333-333333333333"))
	assert.False(t, deliveryPlanTestValidate(t, teamID, "not-a-uuid"))
	category := mapping["category_reference_name"].(schema.StringAttribute).Validators
	assert.True(t, deliveryPlanTestValidate(t, category, "Microsoft.FeatureCategory"))
	assert.False(t, deliveryPlanTestValidate(t, category, " "))
}
