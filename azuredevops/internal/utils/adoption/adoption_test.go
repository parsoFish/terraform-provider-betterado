//go:build all || adoption

package adoption_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// memoryStore is an in-memory stand-in for the framework's private state.
type memoryStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newMemoryStore() *memoryStore { return &memoryStore{data: map[string][]byte{}} }

func (m *memoryStore) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data[key], nil
}

func (m *memoryStore) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = value
	return nil
}

type adoptionPrior struct {
	Days  int    `json:"days"`
	Label string `json:"label"`
}

func adoptionPlan(live *adoptionPrior, puts *int) adoption.Plan[adoptionPrior] {
	return adoption.Plan[adoptionPrior]{
		What: "widget settings of team T",
		Key:  "prior",
		Put: func(_ context.Context, want adoptionPrior) error {
			*puts++
			*live = want
			return nil
		},
		Get: func(_ context.Context) (adoptionPrior, error) { return *live, nil },
		Matches: func(want, got adoptionPrior) bool {
			return want == got
		},
		Gone:     func(err error) bool { return err != nil && strings.Contains(err.Error(), "404") },
		Timeout:  200 * time.Millisecond,
		Interval: 5 * time.Millisecond,
	}
}

func TestAdoptionRecordAndRecorded_roundTrip(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	if d := adoption.Record(ctx, store, "prior", adoptionPrior{Days: 7, Label: "x"}); d.HasError() {
		t.Fatalf("Record: %v", d)
	}
	got, found, d := adoption.Recorded[adoptionPrior](ctx, store, "prior")
	if d.HasError() || !found {
		t.Fatalf("Recorded: found=%v diags=%v", found, d)
	}
	if got != (adoptionPrior{Days: 7, Label: "x"}) {
		t.Fatalf("round trip lost the value: %+v", got)
	}
}

func TestAdoptionRecorded_absentIsNotAnError(t *testing.T) {
	_, found, d := adoption.Recorded[adoptionPrior](context.Background(), newMemoryStore(), "prior")
	if d.HasError() || found {
		t.Fatalf("an imported resource has no record: found=%v diags=%v", found, d)
	}
}

func TestAdoptionRecorded_unreadableRecordIsAnError(t *testing.T) {
	store := newMemoryStore()
	store.data["prior"] = []byte("{not json")
	_, _, d := adoption.Recorded[adoptionPrior](context.Background(), store, "prior")
	if !d.HasError() {
		t.Fatal("an unreadable record must be reported, not treated as absent")
	}
}

func TestAdoptionRestore_putsTheRecordedValueBackAndReadsItBack(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	prior := adoptionPrior{Days: 7, Label: "orig"}
	_ = adoption.Record(ctx, store, "prior", prior)

	live := adoptionPrior{Days: 99, Label: "changed"}
	puts := 0
	if d := adoption.Restore(ctx, store, adoptionPlan(&live, &puts)); d.HasError() {
		t.Fatalf("Restore: %v", d)
	}
	if live != prior || puts != 1 {
		t.Fatalf("live=%+v puts=%d, want the recorded value written once", live, puts)
	}
}

func TestAdoptionRestore_importedResourceLeavesTheValue(t *testing.T) {
	live := adoptionPrior{Days: 99}
	puts := 0
	d := adoption.Restore(context.Background(), newMemoryStore(), adoptionPlan(&live, &puts))
	if d.HasError() {
		t.Fatalf("Restore: %v", d)
	}
	if len(d.Warnings()) != 1 {
		t.Fatalf("destroy without a record must warn once that the setting stays as written: %v", d)
	}
	if puts != 0 || live.Days != 99 {
		t.Fatalf("an imported resource must leave the value: puts=%d live=%+v", puts, live)
	}
}

func TestAdoptionRestore_failedPutIsReportedWithTheAPIMessage(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	_ = adoption.Record(ctx, store, "prior", adoptionPrior{Days: 7})
	live := adoptionPrior{Days: 99}
	puts := 0
	plan := adoptionPlan(&live, &puts)
	plan.Put = func(context.Context, adoptionPrior) error { return errors.New("VS403: the column holds work items") }

	d := adoption.Restore(ctx, store, plan)
	if !d.HasError() {
		t.Fatal("a failed restore must be an error")
	}
	text := d[0].Summary() + " " + d[0].Detail()
	for _, want := range []string{"widget settings of team T", "VS403: the column holds work items"} {
		if !strings.Contains(text, want) {
			t.Errorf("the error %q must name %q", text, want)
		}
	}
}

func TestAdoptionRestore_goneObjectIsNotAnError(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	_ = adoption.Record(ctx, store, "prior", adoptionPrior{Days: 7})
	live := adoptionPrior{}
	puts := 0
	plan := adoptionPlan(&live, &puts)
	plan.Put = func(context.Context, adoptionPrior) error { return errors.New("404 not found") }
	if d := adoption.Restore(ctx, store, plan); d.HasError() {
		t.Fatalf("a team deleted outside Terraform has nothing to restore: %v", d)
	}
}

func TestAdoptionRestore_staleReadBackIsWaitedOut(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	prior := adoptionPrior{Days: 7}
	_ = adoption.Record(ctx, store, "prior", prior)
	live := adoptionPrior{Days: 99}
	puts, reads := 0, 0
	plan := adoptionPlan(&live, &puts)
	plan.Get = func(context.Context) (adoptionPrior, error) {
		reads++
		if reads < 3 {
			return adoptionPrior{Days: 99}, nil // the service still serves the old value
		}
		return live, nil
	}
	if d := adoption.Restore(ctx, store, plan); d.HasError() {
		t.Fatalf("Restore: %v", d)
	}
	if reads < 3 {
		t.Fatalf("the read-back must be repeated until it shows the value, reads=%d", reads)
	}
}

func TestAdoptionRestore_valueTheServiceDoesNotTakeBackIsAnErrorNamingIt(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	_ = adoption.Record(ctx, store, "prior", adoptionPrior{Days: 7, Label: "orig"})
	live := adoptionPrior{Days: 99}
	puts := 0
	plan := adoptionPlan(&live, &puts)
	plan.Get = func(context.Context) (adoptionPrior, error) { return adoptionPrior{Days: 99}, nil }

	d := adoption.Restore(ctx, store, plan)
	if !d.HasError() {
		t.Fatal("a value the service does not show after the restore must be an error, not a silent fallback")
	}
	text := d[0].Summary() + " " + d[0].Detail()
	for _, want := range []string{"widget settings of team T", `"days":7`, `"days":99`} {
		if !strings.Contains(text, want) {
			t.Errorf("the error %q must show %q", text, want)
		}
	}
}

func TestAdoptionRestore_readBackErrorIsReported(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStore()
	_ = adoption.Record(ctx, store, "prior", adoptionPrior{Days: 7})
	live := adoptionPrior{}
	puts := 0
	plan := adoptionPlan(&live, &puts)
	plan.Get = func(context.Context) (adoptionPrior, error) { return adoptionPrior{}, errors.New("503 unavailable") }
	d := adoption.Restore(ctx, store, plan)
	if !d.HasError() || !strings.Contains(d[0].Detail(), "503 unavailable") {
		t.Fatalf("a failed read-back must be returned with the API's message: %v", d)
	}
}

func TestAdoptionRestore_unreadableRecordIsAnError(t *testing.T) {
	store := newMemoryStore()
	store.data["prior"] = []byte("garbage")
	live := adoptionPrior{}
	puts := 0
	if d := adoption.Restore(context.Background(), store, adoptionPlan(&live, &puts)); !d.HasError() || puts != 0 {
		t.Fatalf("an unreadable record must stop the restore: puts=%d diags=%v", puts, d)
	}
}

func TestAdoptionKeep_savesTheModelWithUnknownsAsNull(t *testing.T) {
	ctx := context.Background()
	sch := schema.Schema{Attributes: map[string]schema.Attribute{
		"id":    schema.StringAttribute{Computed: true},
		"label": schema.StringAttribute{Optional: true},
		"tags":  schema.ListAttribute{Computed: true, ElementType: types.StringType},
	}}
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	type model struct {
		ID    types.String `tfsdk:"id"`
		Label types.String `tfsdk:"label"`
		Tags  types.List   `tfsdk:"tags"`
	}
	m := model{ID: types.StringUnknown(), Label: types.StringValue("keep"), Tags: types.ListUnknown(types.StringType)}
	if d := adoption.Keep(ctx, &state, &m); d.HasError() {
		t.Fatalf("Keep: %v", d)
	}
	if state.Raw.IsNull() {
		t.Fatal("Keep must leave a non-null state so Terraform tracks the resource")
	}
	if !state.Raw.IsFullyKnown() {
		t.Fatal("Keep must not leave unknown values in the saved state")
	}
	var got model
	if d := state.Get(ctx, &got); d.HasError() {
		t.Fatalf("Get: %v", d)
	}
	if got.Label.ValueString() != "keep" || !got.ID.IsNull() || !got.Tags.IsNull() {
		t.Fatalf("known values stay, unknown ones become null: %+v", got)
	}
}
