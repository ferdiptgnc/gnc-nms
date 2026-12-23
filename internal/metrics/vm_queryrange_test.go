package metrics

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestQueryRangeParsesLabels(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path + " " + r.URL.Query().Encode()
		_, _ = io.WriteString(w, `{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"device":"5","pool":"tamu"},"values":[[1700000000,"12.5"],[1700086400,"NaN"],[1700172800,"+Inf"],[1700259200,"14"]]},
			{"metric":{"device":"6"},"values":[[1700000000,"1"]]}]}}`)
	}))
	defer srv.Close()
	out, err := NewVM(srv.URL).QueryRange(context.Background(), `up{a="1"}`,
		time.Unix(1700000000, 0), time.Unix(1700259200, 0), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	want := []LabeledSeries{
		{Labels: map[string]string{"device": "5", "pool": "tamu"}, Points: [][2]float64{{1700000000, 12.5}, {1700259200, 14}}},
		{Labels: map[string]string{"device": "6"}, Points: [][2]float64{{1700000000, 1}}},
	}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("got %+v", out)
	}
	if want := `/api/v1/query_range end=1700259200&nocache=1&query=up%7Ba%3D%221%22%7D&start=1700000000&step=86400`; got != want {
		t.Fatalf("request %s", got)
	}
}

func TestQueryRangeReportsQueryError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(422)
		_, _ = io.WriteString(w, `{"status":"error","error":"bad query"}`)
	}))
	defer srv.Close()
	if _, err := NewVM(srv.URL).QueryRange(context.Background(), "x", time.Unix(1, 0), time.Unix(2, 0), time.Hour); err == nil {
		t.Fatal("want an error")
	}
}
