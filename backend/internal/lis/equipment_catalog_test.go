package lis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseEquipmentListVariants(t *testing.T) {
	plain := `[{"id":167781188,"code":"55","name":"Alifax HBL","model":"","producer":"","removed":0,"disabled":0},
		{"id":167778411,"code":"54","name":" Alifax Roller-20 ","model":"","producer":"","removed":0,"disabled":0}]`
	for name, body := range map[string]string{
		"plain":   plain,
		"wrapped": `{"result_type":"raw_json","data":` + plain + `}`,
		"string":  `[{"result":"[{\"id\":167781188,\"code\":\"55\",\"name\":\"Alifax HBL\"},{\"id\":167778411,\"code\":\"54\",\"name\":\"Alifax Roller-20\"}]"}]`,
	} {
		got, err := ParseEquipmentList([]byte(body))
		if err != nil || len(got) != 2 || got[1].ID != 167778411 || got[1].Code != "54" || got[1].Name != "Alifax Roller-20" {
			t.Fatalf("%s: %v %+v", name, err, got)
		}
	}
	if got, err := ParseEquipmentList([]byte(`{"result_type":"raw_json","data":[]}`)); err != nil || len(got) != 0 {
		t.Fatalf("пустой: %v %+v", err, got)
	}
}

func TestListEquipmentRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Header.Get("Authorization") != "Bearer k" || q.Get("method") != "get_lis_equipment" || q.Get("OnlyActive") != "1" || q.Get("Search") != "ali" {
			http.Error(w, "bad", 400)
			return
		}
		_, _ = w.Write([]byte(`{"result_type":"raw_json","data":[{"id":1,"code":"54","name":"A"}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL+"/api/v1/query", "k", "", 5*time.Second)
	got, err := c.ListEquipment(context.Background(), "", "ali", true)
	if err != nil || len(got) != 1 || got[0].Code != "54" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestEquipmentParamIDOrCode(t *testing.T) {
	ref := &EquipmentRef{ID: 167778411, Code: "54"}
	if ref.Param(false) != "167778411" {
		t.Fatalf("по умолчанию id: %s", ref.Param(false))
	}
	if ref.Param(true) != "54" {
		t.Fatalf("режим code: %s", ref.Param(true))
	}
	if (&EquipmentRef{ID: 7}).Param(true) != "7" {
		t.Fatal("без code — id")
	}
	var nilRef *EquipmentRef
	if nilRef.Param(true) != "" {
		t.Fatal("nil")
	}
}

// Fetch передаёт EquipmentId и отфильтровывает чужие приборы, если KVAPI их вернул.
func TestFetchWithEquipmentFiltersBothSexes(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Query().Get("EquipmentId")+"/"+r.URL.Query().Get("Sex"))
		_, _ = w.Write([]byte(`{"result_type":"raw_json","data":{"count":3,
			"byEquipment":[{"equipmentId":10,"equipment":"A","count":2},{"equipmentId":20,"equipment":"B","count":1}],
			"values":[{"value":1,"normStatus":"normal","equipment":"A"},{"value":3,"normStatus":"high","equipment":"A"},
			{"value":100,"normStatus":"high","equipment":"B"}]}}`))
	}))
	defer srv.Close()
	c := New(srv.URL+"/api/v1/query", "k", "", 5*time.Second)
	r, _, err := c.Fetch(context.Background(), Query{TestCode: "x", DateFrom: time.Now(), DateTo: time.Now(), Equipment: &EquipmentRef{ID: 10, Name: "A"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != "10/1" || seen[1] != "10/2" {
		t.Fatalf("параметры: %v", seen)
	}
	if r.Count != 4 || len(r.Values) != 4 || r.HighCount != 2 || r.NormalCount != 2 || *r.MaxValue != 3 || *r.MedianValue != 2 {
		t.Fatalf("фильтр: count=%d high=%d max=%v", r.Count, r.HighCount, *r.MaxValue)
	}
	if len(r.ByEquipment) != 1 || r.ByEquipment[0].EquipmentID != 10 || r.ByEquipment[0].Count != 4 {
		t.Fatalf("byEquipment: %+v", r.ByEquipment)
	}
	// Без фильтра параметр не передаётся.
	seen = nil
	if _, _, err := c.Fetch(context.Background(), Query{TestCode: "x", Sex: 2, DateFrom: time.Now(), DateTo: time.Now()}); err != nil || seen[0] != "/2" {
		t.Fatalf("%v %v", err, seen)
	}
}

func TestFilterEquipmentWithoutInfoKeepsAll(t *testing.T) {
	v := 1.0
	r := &Response{Count: 1, Values: []Value{{Value: &v}}}
	if got := FilterEquipment(r, &EquipmentRef{ID: 5, Name: "X"}); got != r {
		t.Fatal("ответ без сведений о приборах должен остаться как есть")
	}
}
