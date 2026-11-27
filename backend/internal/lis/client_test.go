package lis

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
