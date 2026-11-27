package tasks

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestLifecycle(t *testing.T) {
	r := New()
	if len(r.Snapshot()) != 10 {
		t.Fatal("missing registered tasks")
	}
	first := func() Task { return r.Snapshot()[0] }
	if v := first(); v.State != "waiting" || v.Last != nil || v.NextAt != nil {
		t.Fatal(v)
	}
	r.Begin(Aggregation)
	if v := first(); v.State != "running" || v.StartedAt == nil {
		t.Fatal(v)
	}
	r.End(Aggregation, errors.New("password=secret"))
	next := time.Now().Add(time.Minute)
	r.Schedule(Aggregation, next)
	v := first()
	if v.State != "waiting" || v.Last.Status != "error" || v.Last.Error == "password=secret" || !v.NextAt.Equal(next) {
		t.Fatal(v)
	}
	r.Begin(Aggregation)
	if v := first(); v.NextAt != nil || v.Last.Status != "error" {
		t.Fatal(v)
	}
	r.End(Aggregation, nil)
	if v := first(); v.Last.Status != "success" || v.Last.Error != "" || v.Last.FinishedAt.Before(v.Last.StartedAt) {
		t.Fatal(v)
	}
	v = first()
	v.Last.Status = "corrupt"
	if first().Last.Status != "success" {
		t.Fatal("mutable snapshot")
	}
	r.Begin(Aggregation)
	r.End(Aggregation, context.Canceled)
	if first().Last.Status != "cancelled" {
		t.Fatal("cancellation reported as failure")
	}
}

func TestConcurrentSnapshots(t *testing.T) {
	r := New()
	var wg sync.WaitGroup
	for _, id := range order {
		wg.Add(1)
		go func(id ID) {
			defer wg.Done()
			for range 100 {
				r.Begin(id)
				r.Snapshot()
				r.End(id, nil)
				r.Schedule(id, time.Now())
			}
		}(id)
	}
	wg.Wait()
	if r.Snapshot()[8].OnWork != true {
		t.Fatal("queue is event driven")
	}
	ctx := WithRegistry(context.Background(), r)
	if FromContext(ctx) != r {
		t.Fatal("missing context registry")
	}
	FromContext(context.Background()).Begin(Queue)
}
