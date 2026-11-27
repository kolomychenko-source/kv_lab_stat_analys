package lis

import (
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
