package main

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"gncnms/internal/api"
	"gncnms/internal/store"
)

func TestCollectAndAnnounce(t *testing.T) {
	var log []string
	var events []api.Event
	var fail error
	collect := func(_ context.Context, id int64) error {
		log = append(log, "collect")
		return fail
	}
	find := func(_ context.Context, id int64) (store.Device, error) {
		return store.Device{ID: id, TenantID: 3}, nil
	}
	publish := func(e api.Event) {
		log = append(log, "publish")
		events = append(events, e)
	}

	if err := collectAndAnnounce(context.Background(), 7, collect, find, publish); err != nil {
		t.Fatal(err)
	}
	want := []api.Event{{Type: "device", TenantID: 3, Data: map[string]any{"id": int64(7)}}}
	if !reflect.DeepEqual(events, want) || !reflect.DeepEqual(log, []string{"collect", "publish"}) {
		t.Fatalf("events %+v, order %q", events, log)
	}

	events, fail = nil, errors.New("request timeout")
	if err := collectAndAnnounce(context.Background(), 7, collect, find, publish); !errors.Is(err, fail) || len(events) != 0 {
		t.Fatalf("failed collection: err %v, events %+v", err, events)
	}
}
