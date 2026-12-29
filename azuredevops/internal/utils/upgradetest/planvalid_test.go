//go:build all || helper

package upgradetest

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestPlanProblems(t *testing.T) {
	typ := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"name": tftypes.String, "id": tftypes.String}}
	block := &tfprotov6.SchemaBlock{Attributes: []*tfprotov6.SchemaAttribute{
		{Name: "name", Type: tftypes.String, Optional: true},
		{Name: "id", Type: tftypes.String, Computed: true},
	}}
	obj := func(name, id any) tftypes.Value {
		return tftypes.NewValue(typ, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, name), "id": tftypes.NewValue(tftypes.String, id),
		})
	}
	unknown := tftypes.UnknownValue
	none := tftypes.NewValue(typ, nil)

	assert.Empty(t, planProblems(block, none, obj("a", nil), obj("a", "x")), "a computed attribute is the provider's")
	assert.Empty(t, planProblems(block, none, obj("a", nil), obj("a", unknown)))
	assert.NotEmpty(t, planProblems(block, none, obj("a", nil), obj("b", nil)), "a configured value must be planned as it is")
	assert.NotEmpty(t, planProblems(block, none, obj(unknown, nil), obj("a", nil)), "an unknown configured value cannot be planned as known")
	assert.NotEmpty(t, planProblems(block, none, obj("a", nil), obj(unknown, nil)), "a known configured value cannot be planned unknown")
	assert.Empty(t, planProblems(block, none, obj(unknown, nil), obj(unknown, nil)))
	assert.Empty(t, planProblems(block, obj("a", nil), obj(unknown, nil), obj("a", nil)), "an unknown configured value can be planned as the prior one")
	assert.NotEmpty(t, planProblems(block, obj("b", nil), obj(unknown, nil), obj("a", nil)), "but not as another one")
}
