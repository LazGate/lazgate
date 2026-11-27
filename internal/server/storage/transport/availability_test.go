package transport

import (
	"context"
	"laz/internal/server/common/availability"
	"reflect"
	"testing"
)

func TestAvailabilityPersistsAcrossStoreRestart(t *testing.T) {
	q, st := newTestStores(t)
	ctx := context.Background()
	d := availability.Document{Target: "https://example.org/", ManualMS: 123, ScheduledMS: 456, Countries: []availability.Country{{Code: "NL", Current: &availability.Period{Status: availability.Unavailable, FirstMS: 20, LastMS: 30}, Previous: &availability.Period{Status: availability.Available, FirstMS: 1, LastMS: 10}}}}
	if e := st.SaveAvailability(ctx, d); e != nil {
		t.Fatal(e)
	}
	reopened, e := New(q, "")
	if e != nil {
		t.Fatal(e)
	}
	got, e := reopened.LoadAvailability(ctx)
	if e != nil || !reflect.DeepEqual(got, d) {
		t.Fatal(got, e)
	}
}
