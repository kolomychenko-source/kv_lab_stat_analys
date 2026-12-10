package lis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBuildURLUsesFullEndpoint(t *testing.T) {
	c := New("http://192.168.29.137:6060/api/v1/query/", "k", "", time.Second)
	u, err := c.BuildURL(Query{TestCode: "10-D", AgeFrom: 1, AgeTo: 2, DateFrom: time.Now(), DateTo: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u, "http://192.168.29.137:6060/api/v1/query?") || strings.Count(u, "/api/v1/query") != 1 {
		t.Fatalf("unexpected url %s", u)
	}
}

func TestBuildURLHostOnlyGetsDefaultPath(t *testing.T) {
	c := New("http://192.168.29.137:6060", "k", "", time.Second)
	u, err := c.BuildURL(Query{TestCode: "10-D", Sex: 1, DateFrom: time.Now(), DateTo: time.Now()})
	if err != nil || !strings.HasPrefix(u, "http://192.168.29.137:6060/api/v1/query?") || !strings.Contains(u, "Sex=1") {
		t.Fatalf("unexpected url %s (%v)", u, err)
	}
}

func TestFetchBothSexesSendsSexAndMerges(t *testing.T) {
	var sexes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sx := r.URL.Query().Get("Sex")
		if sx == "" {
			w.WriteHeader(400)
			return
		}
		sexes = append(sexes, sx)
		fmt.Fprintf(w, `{"count":1,"normalCount":1,"values":[{"sex":%s,"value":%s}]}`, sx, sx)
	}))
	defer srv.Close()
	c := New(srv.URL+"/api/v1/query", "k", "", time.Second)
	r, _, err := c.Fetch(context.Background(), Query{TestCode: "x", DateFrom: time.Now(), DateTo: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(sexes, ",") != "1,2" || r.Count != 2 || len(r.Values) != 2 || *r.MedianValue != 1.5 {
		t.Fatalf("sexes=%v resp=%+v", sexes, r)
	}
	if _, err := c.Ping(context.Background(), ""); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func TestFetchHTTPErrorCarriesDiagnostics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "req-42")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"поле не содержит корректный JSON"}`))
	}))
	defer srv.Close()
	c := New(srv.URL+"/api/v1/query", "k", "", 5*time.Second)
	_, _, err := c.Fetch(context.Background(), Query{TestCode: "64-01", Sex: 2, AgeFrom: 30, AgeTo: 39, DateFrom: time.Now(), DateTo: time.Now()})
	var re *RequestError
	if !errors.As(err, &re) {
		t.Fatalf("want *RequestError, got %T %v", err, err)
	}
	if re.Status != 502 || re.RequestID != "req-42" || !strings.Contains(re.Body, "корректный JSON") || !strings.Contains(re.URL, "AgeFrom=30") {
		t.Fatalf("bad diagnostics: %+v", re)
	}
}

// Реальный ответ KVAPI: обёртка result_type/data, filterParams — объект.
func TestParseKVAPIResponseWithObjectFilterParams(t *testing.T) {
	body, err := os.ReadFile("testdata/kvapi_stats_64-01.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if r.Count != 39 || len(r.Values) != 39 || r.Values[0].Value == nil || *r.Values[0].Value != 2.98 {
		t.Fatalf("bad parse: count=%d values=%d", r.Count, len(r.Values))
	}
	if !strings.Contains(string(r.FilterParams), `"testCode":"64-01"`) && !strings.Contains(string(r.FilterParams), `"testCode": "64-01"`) {
		t.Fatalf("filterParams lost: %s", r.FilterParams)
	}
	// строковый вариант (старый формат/mock) по-прежнему разбирается
	if _, err := Parse([]byte(`{"filterParams":"TestCode=10-D","count":0,"values":[]}`)); err != nil {
		t.Fatalf("string filterParams: %v", err)
	}
}

func TestValueSampleNo(t *testing.T) {
	body := `{"count":4,"values":[
		{"age":40,"sex":1,"requestDate":"2026-11-16","value":5.1,"sampleNo":"S-001"},
		{"age":41,"sex":2,"requestDate":"2026-11-16","value":5.2,"barcode":123456789},
		{"age":42,"sex":1,"requestDate":"2026-11-16","value":5.3,"sample_no":" 77 ","folderNo":null},
		{"age":43,"sex":2,"requestDate":"2026-11-16","value":5.4}]}`
	var r Response
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	want := []string{"S-001", "123456789", "77", ""}
	for i, w := range want {
		if got := r.Values[i].Sample(); got != w {
			t.Fatalf("значение %d: номер пробы %q, ожидался %q", i, got, w)
		}
	}
}

// TestValueSampleBarcode — sample_barcode (текущий KVAPI) используется как номер пробы, activation_date читается как есть.
func TestValueSampleBarcode(t *testing.T) {
	body := `{"count":2,"values":[
		{"age":57,"sex":2,"sample_barcode":"1346781355","activation_date":"2026-12-04T18:55:38.853","requestDate":"2026-12-04","value":7.694,"unit":"ммоль/л","done_date":"2026-12-05T10:11:48.307"},
		{"age":40,"sex":1,"sample_barcode":1346781356,"barcode":"X","requestDate":"2026-12-04","value":5.1}]}`
	var r Response
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatal(err)
	}
	if got := r.Values[0].Sample(); got != "1346781355" {
		t.Fatalf("номер пробы %q", got)
	}
	if got := r.Values[0].Activation(); got != "2026-12-04T18:55:38.853" {
		t.Fatalf("дата активации %q", got)
	}
	if got := r.Values[1].Sample(); got != "1346781356" {
		t.Fatalf("sample_barcode должен иметь приоритет: %q", got)
	}
	if got := r.Values[1].Activation(); got != "" {
		t.Fatalf("дата активации должна быть пустой: %q", got)
	}
}
