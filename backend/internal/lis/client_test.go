package lis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sample = `Пример ответа сервиса{
  "filterParams": "{\"testCode\":\"64-01\",\"sex\":2}",
  "count": 2, "minValue": 1.75e+000, "maxValue": 4.45e+000, "avgValue": 3.1, "medianValue": 3.1,
  "normalCount": 1, "lowCount": 0, "highCount": 1, "noNormCount": 0,
  "values": [
    {"age": 20, "sex": 2, "requestDate": "2026-11-25", "value": 4.45e+000, "valueRaw": " 4,45", "unit": "нмоль/л",
     "normLow": 3.499999940395355e-001, "normHigh": 2.599999904632568e+000, "normStatus": "high"},
    {"age": 30, "sex": 2, "requestDate": "2026-11-24", "value": 1.75, "valueRaw": " 1,75", "unit": "нмоль/л",
     "normLow": null, "normHigh": null, "normStatus": "normal"}
  ]
}`

func TestParseSampleWithPrefix(t *testing.T) {
	r, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if r.Count != 2 || len(r.Values) != 2 || r.Values[0].NormHigh == nil || r.Values[1].NormLow != nil {
		t.Fatalf("%+v", r)
	}
}

func TestParseWrapped(t *testing.T) {
	r, err := Parse([]byte(`{"data":[{"count":0,"values":[]}]}`))
	if err != nil || r.Count != 0 {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := Parse([]byte(`{"error":"bad key"}`)); err == nil {
		t.Fatal("error expected")
	}
}

func TestBuildURLAndFetch(t *testing.T) {
	var gotAuth, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"count":0,"values":[]}`))
	}))
	defer srv.Close()
	c := New(srv.URL+"/", "KEY", "", time.Second)
	d1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	if _, _, err := c.Fetch(context.Background(), Query{TestCode: "10-22F", Sex: 2, AgeFrom: 30, AgeTo: 50, DateFrom: d1, DateTo: d2}); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer KEY" {
		t.Fatalf("auth=%q", gotAuth)
	}
	for _, s := range []string{"method=get_lis_test_stats_by_sex_age", "AgeFrom=30", "AgeTo=50", "DateFrom=01.01.2026", "DateTo=10.01.2026", "Sex=2", "TestCode=10-22F"} {
		if !strings.Contains(gotQuery, s) {
			t.Fatalf("query %q lacks %q", gotQuery, s)
		}
	}
	if strings.Contains(gotQuery, "KEY") {
		t.Fatal("API key must not be in query")
	}
	// оба пола — параметр Sex не передаётся
	_, _, _ = c.Fetch(context.Background(), Query{TestCode: "X", Sex: 0, DateFrom: d1, DateTo: d2})
	if strings.Contains(gotQuery, "Sex=") {
		t.Fatalf("Sex must be omitted for both sexes: %q", gotQuery)
	}
}

func TestUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, _, err := New(srv.URL, "BAD", "", time.Second).Fetch(context.Background(), Query{TestCode: "X"})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err=%v", err)
	}
}
