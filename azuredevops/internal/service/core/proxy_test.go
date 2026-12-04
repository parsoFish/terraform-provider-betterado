//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const proxyTestURLValue = "https://proxy.example.invalid/"

func proxyTestAPI(url, friendly, description, site string, siteDefault, globalDefault bool) adocore.Proxy {
	return adocore.Proxy{
		Url:           converter.String(url),
		FriendlyName:  converter.String(friendly),
		Description:   converter.String(description),
		Site:          converter.String(site),
		SiteDefault:   &siteDefault,
		GlobalDefault: &globalDefault,
	}
}

func newProxyTestResource(t *testing.T) (*ProxyResource, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	m := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	return &ProxyResource{
		client:    &client.AggregatedClient{CoreClient: m, Ctx: context.Background()},
		settleCfg: writeSettleConfig{timeout: time.Second, interval: time.Millisecond, stableReads: 2},
	}, m
}

func proxyTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	NewProxyResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp
}

func proxyTestPlan(t *testing.T, m proxyModel) tfsdk.Plan {
	t.Helper()
	s := proxyTestSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan
}

func proxyTestState(t *testing.T, m *proxyModel) tfsdk.State {
	t.Helper()
	s := proxyTestSchema(t).Schema
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	if m != nil {
		require.False(t, state.Set(context.Background(), m).HasError())
	}
	return state
}

func proxyTestModelOf(t *testing.T, state tfsdk.State) proxyModel {
	t.Helper()
	var m proxyModel
	require.False(t, state.Get(context.Background(), &m).HasError())
	return m
}

func proxyUnknownPlan(url string) proxyModel {
	return proxyModel{
		ID: types.StringUnknown(), URL: types.StringValue(url),
		FriendlyName: types.StringUnknown(), Description: types.StringUnknown(), Site: types.StringUnknown(),
		SiteDefault: types.BoolUnknown(), GlobalDefault: types.BoolUnknown(),
	}
}

func TestProxyURLMatches(t *testing.T) {
	t.Parallel()
	assert.True(t, proxyURLMatches("https://Proxy.example/", "https://proxy.example"))
	assert.True(t, proxyURLMatches("https://proxy.example", "https://proxy.example/"))
	assert.False(t, proxyURLMatches("https://proxy.example/a", "https://proxy.example/b"))
}

func TestExpandProxy_LeavesUnknownAndNullOut(t *testing.T) {
	t.Parallel()
	got := expandProxy(proxyUnknownPlan(proxyTestURLValue))
	assert.Equal(t, proxyTestURLValue, *got.Url)
	assert.Nil(t, got.FriendlyName)
	assert.Nil(t, got.Description)
	assert.Nil(t, got.Site)
	assert.Nil(t, got.SiteDefault)
	assert.Nil(t, got.GlobalDefault)

	full := expandProxy(proxyModel{
		URL: types.StringValue(proxyTestURLValue), FriendlyName: types.StringValue("f"), Description: types.StringValue("d"),
		Site: types.StringValue("s"), SiteDefault: types.BoolValue(true), GlobalDefault: types.BoolValue(false),
	})
	assert.Equal(t, "f", *full.FriendlyName)
	assert.Equal(t, "d", *full.Description)
	assert.Equal(t, "s", *full.Site)
	assert.True(t, *full.SiteDefault)
	assert.False(t, *full.GlobalDefault)
}

func TestProxyStateFromWrite_UnknownTakenFromAnswerPlannedKept(t *testing.T) {
	t.Parallel()
	plan := proxyUnknownPlan(proxyTestURLValue)
	plan.FriendlyName = types.StringValue("planned")
	answer := proxyTestAPI(proxyTestURLValue, "served", "served description", "NA", true, false)

	got := proxyStateFromWrite(plan, &answer)
	assert.Equal(t, proxyTestURLValue, got.ID.ValueString())
	assert.Equal(t, "planned", got.FriendlyName.ValueString())
	assert.Equal(t, "served description", got.Description.ValueString())
	assert.Equal(t, "NA", got.Site.ValueString())
	assert.True(t, got.SiteDefault.ValueBool())
	assert.False(t, got.GlobalDefault.ValueBool())

	empty := proxyStateFromWrite(proxyUnknownPlan(proxyTestURLValue), nil)
	assert.False(t, empty.Description.IsUnknown(), "no unknown value may reach the state")
	assert.Equal(t, "", empty.Description.ValueString())
	assert.False(t, empty.SiteDefault.ValueBool())
}

func TestProxyResource_CreateBuildsStateFromTheWriteResponse(t *testing.T) {
	t.Parallel()
	r, m := newProxyTestResource(t)
	// The state comes from the answer to the write; the list is only waited on until it shows the
	// write (the first list still shows the registration as it was).
	stale := proxyTestAPI(proxyTestURLValue, "stale", "", "", false, false)
	fresh := proxyTestAPI(proxyTestURLValue, "friendly", "desc", "", false, false)
	gomock.InOrder(
		m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).Return(&[]adocore.Proxy{stale}, nil),
		m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).Return(&[]adocore.Proxy{fresh}, nil).Times(2),
	)
	m.EXPECT().CreateOrUpdateProxy(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adocore.CreateOrUpdateProxyArgs) (*adocore.Proxy, error) {
			require.NotNil(t, args.Proxy)
			assert.Equal(t, proxyTestURLValue, *args.Proxy.Url)
			assert.Equal(t, "desc", *args.Proxy.Description)
			assert.Nil(t, args.Proxy.Site, "an unset attribute is not sent")
			answer := proxyTestAPI(proxyTestURLValue, "friendly", "desc", "", false, false)
			return &answer, nil
		},
	)

	plan := proxyUnknownPlan(proxyTestURLValue)
	plan.Description = types.StringValue("desc")
	resp := &resource.CreateResponse{State: proxyTestState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: proxyTestPlan(t, plan)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := proxyTestModelOf(t, resp.State)
	assert.Equal(t, proxyTestURLValue, got.ID.ValueString())
	assert.Equal(t, "friendly", got.FriendlyName.ValueString())
	assert.Equal(t, "desc", got.Description.ValueString())
}

func TestProxyResource_WriteErrorIsReturned(t *testing.T) {
	t.Parallel()
	r, m := newProxyTestResource(t)
	m.EXPECT().CreateOrUpdateProxy(gomock.Any(), gomock.Any()).Return(nil, errors.New("rejected"))

	resp := &resource.CreateResponse{State: proxyTestState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: proxyTestPlan(t, proxyUnknownPlan(proxyTestURLValue))}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "rejected")
}

func TestProxyResource_ReadFindsTheRegistrationByURL(t *testing.T) {
	t.Parallel()
	r, m := newProxyTestResource(t)
	m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adocore.GetProxiesArgs) (*[]adocore.Proxy, error) {
			require.NotNil(t, args.ProxyUrl)
			assert.Equal(t, proxyTestURLValue, *args.ProxyUrl)
			return &[]adocore.Proxy{
				proxyTestAPI("https://other.example/", "other", "", "", false, false),
				proxyTestAPI("HTTPS://PROXY.EXAMPLE.INVALID", "mine", "d", "EU", true, true),
			}, nil
		},
	)

	state := proxyModel{
		ID: types.StringValue(proxyTestURLValue), URL: types.StringValue(proxyTestURLValue),
		FriendlyName: types.StringValue("old"), Description: types.StringValue(""), Site: types.StringValue(""),
		SiteDefault: types.BoolValue(false), GlobalDefault: types.BoolValue(false),
	}
	resp := &resource.ReadResponse{State: proxyTestState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: proxyTestState(t, &state)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := proxyTestModelOf(t, resp.State)
	assert.Equal(t, "mine", got.FriendlyName.ValueString())
	assert.Equal(t, "EU", got.Site.ValueString())
	assert.True(t, got.SiteDefault.ValueBool())
	assert.Equal(t, proxyTestURLValue, got.URL.ValueString(), "the URL stays as configured")
}

func TestProxyResource_ReadRemovesAnUnregisteredProxyButNotOnError(t *testing.T) {
	t.Parallel()
	r, m := newProxyTestResource(t)
	gomock.InOrder(
		m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).Return(&[]adocore.Proxy{}, nil),
		m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).Return(nil, errors.New("unavailable")),
	)
	state := proxyModel{
		ID: types.StringValue(proxyTestURLValue), URL: types.StringValue(proxyTestURLValue),
		FriendlyName: types.StringValue("f"), Description: types.StringValue(""), Site: types.StringValue(""),
		SiteDefault: types.BoolValue(false), GlobalDefault: types.BoolValue(false),
	}

	resp := &resource.ReadResponse{State: proxyTestState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: proxyTestState(t, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())

	resp = &resource.ReadResponse{State: proxyTestState(t, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: proxyTestState(t, &state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error is never treated as gone")
}

func TestProxyResource_UpdateSendsThePlanAndKeepsTheState(t *testing.T) {
	t.Parallel()
	r, m := newProxyTestResource(t)
	m.EXPECT().CreateOrUpdateProxy(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args adocore.CreateOrUpdateProxyArgs) (*adocore.Proxy, error) {
			assert.Equal(t, "new description", *args.Proxy.Description)
			answer := proxyTestAPI(proxyTestURLValue, "f", "new description", "NA", false, false)
			return &answer, nil
		},
	)
	updated := proxyTestAPI(proxyTestURLValue, "f", "new description", "NA", false, false)
	m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).Return(&[]adocore.Proxy{updated}, nil).Times(2)
	prior := proxyModel{
		ID: types.StringValue(proxyTestURLValue), URL: types.StringValue(proxyTestURLValue),
		FriendlyName: types.StringValue("f"), Description: types.StringValue("old"), Site: types.StringValue("NA"),
		SiteDefault: types.BoolValue(false), GlobalDefault: types.BoolValue(false),
	}
	plan := prior
	plan.Description = types.StringValue("new description")

	resp := &resource.UpdateResponse{State: proxyTestState(t, &prior)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: proxyTestPlan(t, plan), State: proxyTestState(t, &prior)}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "new description", proxyTestModelOf(t, resp.State).Description.ValueString())
}

func TestProxyResource_DeleteSendsTheURL(t *testing.T) {
	t.Parallel()
	r, m := newProxyTestResource(t)
	gomock.InOrder(
		m.EXPECT().DeleteProxy(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args adocore.DeleteProxyArgs) error {
			assert.Equal(t, proxyTestURLValue, *args.ProxyUrl)
			return nil
		}),
		m.EXPECT().DeleteProxy(gomock.Any(), gomock.Any()).Return(errors.New("forbidden")),
	)
	state := proxyModel{
		ID: types.StringValue(proxyTestURLValue), URL: types.StringValue(proxyTestURLValue),
		FriendlyName: types.StringValue("f"), Description: types.StringValue(""), Site: types.StringValue(""),
		SiteDefault: types.BoolValue(false), GlobalDefault: types.BoolValue(false),
	}

	resp := &resource.DeleteResponse{State: proxyTestState(t, &state)}
	r.Delete(context.Background(), resource.DeleteRequest{State: proxyTestState(t, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	resp = &resource.DeleteResponse{State: proxyTestState(t, &state)}
	r.Delete(context.Background(), resource.DeleteRequest{State: proxyTestState(t, &state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestProxyResource_ImportStateTakesTheURL(t *testing.T) {
	t.Parallel()
	r := &ProxyResource{}
	resp := &resource.ImportStateResponse{State: proxyTestState(t, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: proxyTestURLValue}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := proxyTestModelOf(t, resp.State)
	assert.Equal(t, proxyTestURLValue, got.ID.ValueString())
	assert.Equal(t, proxyTestURLValue, got.URL.ValueString())
}

func TestProxiesDataSource_ListsAndFilters(t *testing.T) {
	t.Parallel()
	m := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	d := &ProxiesDataSource{client: &client.AggregatedClient{CoreClient: m, Ctx: context.Background()}}
	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)

	read := func(filter *string) (*datasource.ReadResponse, proxiesDataModel) {
		values := map[string]tftypes.Value{}
		for name, typ := range objType.AttributeTypes {
			values[name] = tftypes.NewValue(typ, nil)
		}
		if filter != nil {
			values["proxy_url"] = tftypes.NewValue(tftypes.String, *filter)
		}
		req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
		d.Read(context.Background(), req, resp)
		var model proxiesDataModel
		if !resp.Diagnostics.HasError() {
			require.False(t, resp.State.Get(context.Background(), &model).HasError())
		}
		return resp, model
	}

	gomock.InOrder(
		m.EXPECT().GetProxies(gomock.Any(), adocore.GetProxiesArgs{}).Return(&[]adocore.Proxy{
			proxyTestAPI("https://a.example/", "a", "da", "NA", true, false),
			proxyTestAPI("https://b.example/", "b", "", "", false, true),
		}, nil),
		m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, args adocore.GetProxiesArgs) (*[]adocore.Proxy, error) {
			assert.Equal(t, "https://a.example/", *args.ProxyUrl)
			return nil, nil
		}),
		m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")),
	)

	resp, model := read(nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "proxies", model.ID.ValueString())
	var items []proxyListItemModel
	require.False(t, model.Proxies.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 2)
	assert.Equal(t, "a", items[0].FriendlyName.ValueString())
	assert.True(t, items[0].SiteDefault.ValueBool())
	assert.True(t, items[1].GlobalDefault.ValueBool())

	filter := "https://a.example/"
	resp, model = read(&filter)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, filter, model.ID.ValueString())
	assert.Empty(t, model.Proxies.Elements())
	assert.False(t, model.Proxies.IsNull())

	resp, _ = read(nil)
	require.True(t, resp.Diagnostics.HasError())
}

func TestProxyResource_CreateThatTheListNeverShowsFailsButKeepsTheState(t *testing.T) {
	t.Parallel()
	r, m := newProxyTestResource(t)
	r.settleCfg = writeSettleConfig{timeout: 30 * time.Millisecond, interval: 5 * time.Millisecond, stableReads: 2}
	m.EXPECT().CreateOrUpdateProxy(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, _ adocore.CreateOrUpdateProxyArgs) (*adocore.Proxy, error) {
			answer := proxyTestAPI(proxyTestURLValue, "f", "", "", false, false)
			return &answer, nil
		},
	)
	m.EXPECT().GetProxies(gomock.Any(), gomock.Any()).Return(&[]adocore.Proxy{}, nil).AnyTimes()

	resp := &resource.CreateResponse{State: proxyTestState(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: proxyTestPlan(t, proxyUnknownPlan(proxyTestURLValue))}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not listed")
	assert.False(t, resp.State.Raw.IsNull(), "the proxy is registered, so the state is kept for Terraform to taint")
}

func TestProxyDifference(t *testing.T) {
	t.Parallel()
	want := proxyModel{
		FriendlyName: types.StringValue("f"), Description: types.StringValue("d"), Site: types.StringValue("s"),
		SiteDefault: types.BoolValue(true), GlobalDefault: types.BoolValue(false),
	}
	same := proxyTestAPI(proxyTestURLValue, "f", "d", "s", true, false)
	assert.Equal(t, "", proxyDifference(&same, want))
	assert.Contains(t, proxyDifference(nil, want), "not listed")
	for name, mutate := range map[string]func(p *adocore.Proxy){
		"friendly_name":  func(p *adocore.Proxy) { p.FriendlyName = converter.String("x") },
		"description":    func(p *adocore.Proxy) { p.Description = nil },
		"site":           func(p *adocore.Proxy) { p.Site = converter.String("x") },
		"site_default":   func(p *adocore.Proxy) { p.SiteDefault = nil },
		"global_default": func(p *adocore.Proxy) { v := true; p.GlobalDefault = &v },
	} {
		p := proxyTestAPI(proxyTestURLValue, "f", "d", "s", true, false)
		mutate(&p)
		assert.Containsf(t, proxyDifference(&p, want), name, "a stale %s must be noticed", name)
	}
}
