package serviceendpoint

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// envelopeDataSource is the data source counterpart of envelopeResource: the
// typed data source reads with its own schema, the wrapper adds the envelope
// attributes from the endpoint the data source looked up.

var (
	_ datasource.DataSource                     = (*envelopeDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*envelopeDataSource)(nil)
	_ datasource.DataSourceWithValidateConfig   = (*envelopeDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*envelopeDataSource)(nil)
)

// WithEnvelopeDataSources wraps the data source constructors that read service
// endpoints; every other constructor is returned as it is.
func WithEnvelopeDataSources(ctx context.Context, providerTypeName string, ctors []func() datasource.DataSource) []func() datasource.DataSource {
	out := make([]func() datasource.DataSource, 0, len(ctors))
	for _, ctor := range ctors {
		ctor := ctor
		sample := ctor()
		var meta datasource.MetadataResponse
		sample.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: providerTypeName}, &meta)
		suffix := strings.TrimPrefix(meta.TypeName, providerTypeName+"_")
		if !envelopeAppliesTo(envelopePackageOf(sample), suffix) {
			out = append(out, ctor)
			continue
		}
		out = append(out, func() datasource.DataSource { return &envelopeDataSource{inner: ctor()} })
	}
	return out
}

type envelopeDataSource struct {
	inner datasource.DataSource

	once        sync.Once
	innerSchema dschema.Schema
	outerSchema dschema.Schema
	extras      []string
}

func (e *envelopeDataSource) schemas(ctx context.Context) {
	e.once.Do(func() {
		var resp datasource.SchemaResponse
		e.inner.Schema(ctx, datasource.SchemaRequest{}, &resp)
		e.innerSchema = resp.Schema

		attrs := make(map[string]dschema.Attribute, len(resp.Schema.Attributes)+16)
		for name, a := range resp.Schema.Attributes {
			attrs[name] = a
		}
		for name, a := range envelopeDataSourceAttributes() {
			_, inAttrs := resp.Schema.Attributes[name]
			_, inBlocks := resp.Schema.Blocks[name]
			if inAttrs || inBlocks {
				continue // the data source's own attribute wins
			}
			attrs[name] = a
			e.extras = append(e.extras, name)
		}
		outer := resp.Schema
		outer.Attributes = attrs
		e.outerSchema = outer
	})
}

func (e *envelopeDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	e.inner.Metadata(ctx, req, resp)
}

func (e *envelopeDataSource) Schema(ctx context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	e.schemas(ctx)
	resp.Schema = e.outerSchema
}

func (e *envelopeDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if configurable, ok := e.inner.(datasource.DataSourceWithConfigure); ok {
		if agg, ok := providerAggregatedClient(req.ProviderData); ok {
			req.ProviderData = withEnvelopeClient(agg)
		}
		configurable.Configure(ctx, req, resp)
	}
}

func (e *envelopeDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	v, ok := e.inner.(datasource.DataSourceWithConfigValidators)
	if !ok {
		return nil
	}
	inner := v.ConfigValidators(ctx)
	out := make([]datasource.ConfigValidator, 0, len(inner))
	for _, cv := range inner {
		out = append(out, envelopeDataSourceConfigValidator{envelope: e, inner: cv})
	}
	return out
}

// envelopeDataSourceConfigValidator runs a config validator of the typed data
// source on the configuration reduced to the data source's own attributes.
type envelopeDataSourceConfigValidator struct {
	envelope *envelopeDataSource
	inner    datasource.ConfigValidator
}

func (v envelopeDataSourceConfigValidator) Description(ctx context.Context) string {
	return v.inner.Description(ctx)
}

func (v envelopeDataSourceConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.inner.MarkdownDescription(ctx)
}

func (v envelopeDataSourceConfigValidator) ValidateDataSource(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	v.envelope.schemas(ctx)
	raw, err := v.envelope.strip(ctx, req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint data source configuration", err.Error())
		return
	}
	v.inner.ValidateDataSource(ctx, datasource.ValidateConfigRequest{Config: tfsdk.Config{Raw: raw, Schema: v.envelope.innerSchema}}, resp)
}

func (e *envelopeDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	v, ok := e.inner.(datasource.DataSourceWithValidateConfig)
	if !ok {
		return
	}
	e.schemas(ctx)
	raw, err := e.strip(ctx, req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint data source configuration", err.Error())
		return
	}
	v.ValidateConfig(ctx, datasource.ValidateConfigRequest{Config: tfsdk.Config{Raw: raw, Schema: e.innerSchema}}, resp)
}

func (e *envelopeDataSource) strip(ctx context.Context, raw tftypes.Value) (tftypes.Value, error) {
	innerType := e.innerSchema.Type().TerraformType(ctx).(tftypes.Object)
	if raw.IsNull() {
		return tftypes.NewValue(innerType, nil), nil
	}
	if !raw.IsKnown() {
		return tftypes.NewValue(innerType, tftypes.UnknownValue), nil
	}
	var all map[string]tftypes.Value
	if err := raw.As(&all); err != nil {
		return tftypes.Value{}, fmt.Errorf("reading the object: %w", err)
	}
	kept := make(map[string]tftypes.Value, len(innerType.AttributeTypes))
	for name := range innerType.AttributeTypes {
		kept[name] = all[name]
	}
	return tftypes.NewValue(innerType, kept), nil
}

// extend adds the envelope attributes, null, to a value of the inner schema.
func (e *envelopeDataSource) extend(ctx context.Context, raw tftypes.Value) (tftypes.Value, error) {
	outerType := e.outerSchema.Type().TerraformType(ctx).(tftypes.Object)
	if raw.IsNull() {
		return tftypes.NewValue(outerType, nil), nil
	}
	var inner map[string]tftypes.Value
	if err := raw.As(&inner); err != nil {
		return tftypes.Value{}, fmt.Errorf("reading the object: %w", err)
	}
	all := make(map[string]tftypes.Value, len(outerType.AttributeTypes))
	for name, v := range inner {
		all[name] = v
	}
	for _, name := range e.extras {
		all[name] = tftypes.NewValue(outerType.AttributeTypes[name], nil)
	}
	return tftypes.NewValue(outerType, all), nil
}

func (e *envelopeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	e.schemas(ctx)
	call := &envelopeCall{}
	ctx = withEnvelopeCall(ctx, call)

	configRaw, err := e.strip(ctx, req.Config.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint data source read", err.Error())
		return
	}
	stateRaw, err := e.strip(ctx, resp.State.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Internal error preparing the service endpoint data source read", err.Error())
		return
	}
	innerResp := datasource.ReadResponse{State: tfsdk.State{Raw: stateRaw, Schema: e.innerSchema}}
	e.inner.Read(ctx, datasource.ReadRequest{
		Config:             tfsdk.Config{Raw: configRaw, Schema: e.innerSchema},
		ProviderMeta:       req.ProviderMeta,
		ClientCapabilities: req.ClientCapabilities,
	}, &innerResp)
	resp.Diagnostics.Append(innerResp.Diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}
	raw, err := e.extend(ctx, innerResp.State.Raw)
	if err != nil {
		resp.Diagnostics.AddError("Internal error building the service endpoint data source state", err.Error())
		return
	}
	resp.State.Raw = raw
	if ep := call.captured(); ep != nil {
		values, diags := envelopeValues(ep)
		resp.Diagnostics.Append(diags...)
		if diags.HasError() {
			return
		}
		for _, name := range e.extras {
			if v, ok := values[name]; ok {
				resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), v)...)
			}
		}
	}
}
