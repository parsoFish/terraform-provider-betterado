package upgradetest

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// planProblems is Terraform core's check of a provider's plan ("planned value does not match
// config value"): for every attribute that is not computed, the planned value must be the
// configured one, and for a computed attribute the configured value, when there is one. An
// unknown configured value must stay unknown. A set of blocks is trusted apart from its length,
// as core does: its elements cannot be matched. The paths of the attributes that break the
// check are returned, with what is wrong.
func planProblems(block *tfprotov6.SchemaBlock, config, planned tftypes.Value) []string {
	return planBlockProblems(block, "", config, planned)
}

func planBlockProblems(block *tfprotov6.SchemaBlock, prefix string, config, planned tftypes.Value) []string {
	if config.IsNull() || !config.IsKnown() || planned.IsNull() || !planned.IsKnown() {
		return nil
	}
	cfg, plan := objectValues(config), objectValues(planned)
	var out []string
	for _, a := range block.Attributes {
		out = append(out, planAttrProblems(a, prefix+a.Name, cfg[a.Name], plan[a.Name])...)
	}
	for _, b := range block.BlockTypes {
		name := prefix + b.TypeName
		c, p := cfg[b.TypeName], plan[b.TypeName]
		if c.IsNull() || !c.IsKnown() {
			continue
		}
		ce, pe := elements(c), elements(p)
		if b.Nesting == tfprotov6.SchemaNestedBlockNestingModeSingle {
			if !c.IsNull() && !p.IsNull() {
				out = append(out, planBlockProblems(b.Block, name+".", c, p)...)
			}
			continue
		}
		if len(ce) != len(pe) {
			out = append(out, fmt.Sprintf("%s: planned %d blocks, configured %d", name, len(pe), len(ce)))
			continue
		}
		if b.Nesting != tfprotov6.SchemaNestedBlockNestingModeList {
			continue // a set: trusted apart from its length
		}
		for i := range ce {
			out = append(out, planBlockProblems(b.Block, fmt.Sprintf("%s[%d].", name, i), ce[i], pe[i])...)
		}
	}
	return out
}

func planAttrProblems(a *tfprotov6.SchemaAttribute, path string, config, planned tftypes.Value) []string {
	switch {
	case a.Computed && config.IsNull():
		return nil // the provider decides
	case a.NestedType != nil && a.Computed:
		return nil // nested computed parts are not told apart here
	case !config.IsKnown():
		if planned.IsKnown() {
			return []string{fmt.Sprintf("%s: configured value is not known yet, planned value is %s", path, planned)}
		}
		return nil
	case !planned.IsKnown():
		return []string{fmt.Sprintf("%s: configured value is known, planned value is not", path)}
	case !config.Equal(planned):
		return []string{fmt.Sprintf("%s: planned value %s does not match config value %s", path, planned, config)}
	}
	return nil
}
