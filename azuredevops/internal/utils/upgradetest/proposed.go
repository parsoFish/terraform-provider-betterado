package upgradetest

import (
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// proposedNew is Terraform core's proposed new state: the configuration, with the prior
// value standing in for every computed attribute the configuration leaves null. It is what
// the provider is asked to plan from. Nested blocks and attributes are matched with their
// prior elements by index (list), key (map) or equal non-computed values (set).
func proposedNew(block *tfprotov6.SchemaBlock, prior, config tftypes.Value) tftypes.Value {
	if config.IsNull() || !config.IsKnown() {
		return config
	}
	cfg := objectValues(config)
	var priorVals map[string]tftypes.Value
	if !prior.IsNull() && prior.IsKnown() {
		priorVals = objectValues(prior)
	}
	out := make(map[string]tftypes.Value, len(cfg))
	for name, v := range cfg {
		out[name] = v
	}
	for _, a := range block.Attributes {
		out[a.Name] = proposedAttr(a, priorVals[a.Name], cfg[a.Name])
	}
	for _, b := range block.BlockTypes {
		out[b.TypeName] = proposedNestedBlock(b, priorVals[b.TypeName], cfg[b.TypeName])
	}
	return tftypes.NewValue(config.Type(), out)
}

// elements lists the elements of a list or set value; a null or unknown value has none.
func elements(v tftypes.Value) []tftypes.Value {
	var out []tftypes.Value
	if v.Type() == nil || v.IsNull() || !v.IsKnown() {
		return out
	}
	if err := v.As(&out); err != nil {
		panic("upgradetest: " + err.Error())
	}
	return out
}

// entries lists the entries of a map value; a null or unknown value has none.
func entries(v tftypes.Value) map[string]tftypes.Value {
	var out map[string]tftypes.Value
	if v.Type() == nil || v.IsNull() || !v.IsKnown() {
		return out
	}
	if err := v.As(&out); err != nil {
		panic("upgradetest: " + err.Error())
	}
	return out
}

func objectValues(v tftypes.Value) map[string]tftypes.Value {
	m := map[string]tftypes.Value{}
	if err := v.As(&m); err != nil {
		panic("upgradetest: " + err.Error())
	}
	return m
}

func proposedAttr(a *tfprotov6.SchemaAttribute, prior, config tftypes.Value) tftypes.Value {
	switch {
	case a.Computed && config.IsNull():
		if prior.Type() == nil {
			return config
		}
		return prior
	case a.NestedType != nil:
		return proposedNestedAttr(a.NestedType, prior, config)
	default:
		return config
	}
}

func proposedObject(attrs []*tfprotov6.SchemaAttribute, prior, config tftypes.Value) tftypes.Value {
	return proposedNew(&tfprotov6.SchemaBlock{Attributes: attrs}, prior, config)
}

func proposedNestedAttr(obj *tfprotov6.SchemaObject, prior, config tftypes.Value) tftypes.Value {
	if config.IsNull() || !config.IsKnown() {
		return config
	}
	switch obj.Nesting {
	case tfprotov6.SchemaObjectNestingModeSingle:
		return proposedObject(obj.Attributes, prior, config)
	case tfprotov6.SchemaObjectNestingModeList:
		return mapListElements(config, prior, func(p, c tftypes.Value) tftypes.Value {
			return proposedObject(obj.Attributes, p, c)
		})
	case tfprotov6.SchemaObjectNestingModeMap:
		return mapMapElements(config, prior, func(p, c tftypes.Value) tftypes.Value {
			return proposedObject(obj.Attributes, p, c)
		})
	default: // sets are taken as configured
		return config
	}
}

func proposedNestedBlock(b *tfprotov6.SchemaNestedBlock, prior, config tftypes.Value) tftypes.Value {
	if config.IsNull() || !config.IsKnown() {
		return config
	}
	switch b.Nesting {
	case tfprotov6.SchemaNestedBlockNestingModeSingle, tfprotov6.SchemaNestedBlockNestingModeGroup:
		return proposedNew(b.Block, prior, config)
	case tfprotov6.SchemaNestedBlockNestingModeList:
		return mapListElements(config, prior, func(p, c tftypes.Value) tftypes.Value {
			return proposedNew(b.Block, p, c)
		})
	case tfprotov6.SchemaNestedBlockNestingModeMap:
		return mapMapElements(config, prior, func(p, c tftypes.Value) tftypes.Value {
			return proposedNew(b.Block, p, c)
		})
	case tfprotov6.SchemaNestedBlockNestingModeSet:
		return proposedSetBlock(b, prior, config)
	}
	return config
}

func mapListElements(config, prior tftypes.Value, f func(p, c tftypes.Value) tftypes.Value) tftypes.Value {
	cfgElems, priorElems := elements(config), elements(prior)
	out := make([]tftypes.Value, len(cfgElems))
	for i, c := range cfgElems {
		p := tftypes.NewValue(c.Type(), nil)
		if i < len(priorElems) {
			p = priorElems[i]
		}
		out[i] = f(p, c)
	}
	return tftypes.NewValue(config.Type(), out)
}

func mapMapElements(config, prior tftypes.Value, f func(p, c tftypes.Value) tftypes.Value) tftypes.Value {
	cfgElems, priorElems := entries(config), entries(prior)
	out := make(map[string]tftypes.Value, len(cfgElems))
	for k, c := range cfgElems {
		p, ok := priorElems[k]
		if !ok {
			p = tftypes.NewValue(c.Type(), nil)
		}
		out[k] = f(p, c)
	}
	return tftypes.NewValue(config.Type(), out)
}

// proposedSetBlock pairs each configured element with the prior element that has the same
// non-computed values, as Terraform core does; an element with no pair is proposed as new.
func proposedSetBlock(b *tfprotov6.SchemaNestedBlock, prior, config tftypes.Value) tftypes.Value {
	cfgElems, priorElems := elements(config), elements(prior)
	out := make([]tftypes.Value, len(cfgElems))
	for i, c := range cfgElems {
		out[i] = proposedNew(b.Block, tftypes.NewValue(c.Type(), nil), c)
		for _, p := range priorElems {
			if setCompareValue(b.Block, p, false).Equal(setCompareValue(b.Block, c, true)) {
				out[i] = proposedNew(b.Block, p, c)
				break
			}
		}
	}
	return tftypes.NewValue(config.Type(), out)
}

// setCompareValue blanks the attributes a configuration does not decide: computed ones, and
// optional computed ones on the prior side.
func setCompareValue(block *tfprotov6.SchemaBlock, v tftypes.Value, isConfig bool) tftypes.Value {
	if v.IsNull() || !v.IsKnown() {
		return v
	}
	vals := objectValues(v)
	out := make(map[string]tftypes.Value, len(vals))
	for name, ev := range vals {
		out[name] = ev
	}
	for _, a := range block.Attributes {
		blank := a.Computed && (!a.Optional || !isConfig)
		if blank {
			out[a.Name] = tftypes.NewValue(vals[a.Name].Type(), nil)
		}
	}
	for _, nb := range block.BlockTypes {
		if nb.Nesting == tfprotov6.SchemaNestedBlockNestingModeSingle || nb.Nesting == tfprotov6.SchemaNestedBlockNestingModeGroup {
			out[nb.TypeName] = setCompareValue(nb.Block, vals[nb.TypeName], isConfig)
		}
	}
	return tftypes.NewValue(v.Type(), out)
}
