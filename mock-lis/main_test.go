package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, h http.Handler, url, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestStatsDeterministicAndShifted(t *testing.T) {
	h := handler("")
	if rec := get(t, h, "/api/v1/query?method=get_lis_tests&Search=", ""); rec.Code != 401 {
		t.Fatalf("ожидался 401 без ключа, получено %d", rec.Code)
	}
	var tl []lisTest
	if err := json.Unmarshal(get(t, h, "/api/v1/query?method=get_lis_tests&Search=глюк", "k").Body.Bytes(), &tl); err != nil || len(tl) != 1 || tl[0].Code != "10-D" {
		t.Fatalf("поиск тестов: %v %+v", err, tl)
	}
	// 2026-11-16..22 — ISO-неделя 47 (без сдвига), 2026-11-23..29 — неделя 48 (со сдвигом).
	fetch := func(from, to string) statsResponse {
		u := "/api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=10-D&AgeFrom=18&AgeTo=99&DateFrom=" + from + "&DateTo=" + to
		return unwrapStats(t, get(t, h, u, "k").Body.Bytes())
	}
	a, b := fetch("16.11.2026", "22.11.2026"), fetch("23.11.2026", "29.11.2026")
	if a.Count == 0 || a.Count != len(a.Values) || a.NormalCount+a.LowCount+a.HighCount != a.Count {
		t.Fatalf("некорректные счётчики: %+v", a.Count)
	}
	if again := fetch("16.11.2026", "22.11.2026"); again.Count != a.Count || *again.MedianValue != *a.MedianValue {
		t.Fatal("данные не детерминированы")
	}
	if *b.MedianValue <= *a.MedianValue*1.04 {
		t.Fatalf("сдвиг не виден: медиана %v → %v", *a.MedianValue, *b.MedianValue)
	}
	unk := unwrapStats(t, get(t, h, "/api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=__ping__&AgeFrom=0&AgeTo=120&DateFrom=01.11.2026&DateTo=01.11.2026", "k").Body.Bytes())
	if unk.Count != 0 || unk.Values == nil || unk.ByEquipment == nil {
		t.Fatalf("неизвестный тест: %+v", unk)
	}
}

// unwrapStats разбирает ответ в обёртке KVAPI {"result_type":"raw_json","data":{...}}.
func unwrapStats(t *testing.T, body []byte) statsResponse {
	t.Helper()
	var env struct {
		Data statsResponse `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	return env.Data
}

// Новый формат KVAPI: values[].equipment, byEquipment с equipmentId, filterParams — объект.
func TestStatsByEquipment(t *testing.T) {
	h := handler("")
	body := get(t, h, "/api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=10-D&AgeFrom=18&AgeTo=99&Sex=2&DateFrom=16.11.2026&DateTo=22.11.2026", "k").Body.Bytes()
	r := unwrapStats(t, body)
	if len(r.ByEquipment) != 3 {
		t.Fatalf("ожидалось 3 прибора, получено %d", len(r.ByEquipment))
	}
	sum := 0
	names := map[string]int64{}
	for _, e := range r.ByEquipment {
		sum += e.Count
		names[e.Equipment] = e.EquipmentID
		if e.EquipmentID == 0 || e.NormalCount+e.LowCount+e.HighCount+e.NoNormCount != e.Count {
			t.Fatalf("некорректный прибор: %+v", e)
		}
	}
	if sum != r.Count || names["Mindray BS800."] == names["Mindray BS800"] {
		t.Fatalf("сумма по приборам %d ≠ %d или совпали id: %v", sum, r.Count, names)
	}
	for _, v := range r.Values {
		if _, ok := names[v.Equipment]; !ok {
			t.Fatalf("значение без известного прибора: %+v", v)
		}
	}
	if r.FilterParams["testCode"] != "10-D" || r.FilterParams["sex"] != float64(2) {
		t.Fatalf("filterParams: %v", r.FilterParams)
	}
}

// Справочник приборов get_lis_equipment и фильтр EquipmentId (по id прибора).
func TestEquipmentCatalogAndFilter(t *testing.T) {
	h := handler("")
	var all, active, found []lisEquipment
	_ = json.Unmarshal(get(t, h, "/api/v1/query?method=get_lis_equipment&OnlyActive=0&Search=", "k").Body.Bytes(), &all)
	_ = json.Unmarshal(get(t, h, "/api/v1/query?method=get_lis_equipment&OnlyActive=1&Search=", "k").Body.Bytes(), &active)
	_ = json.Unmarshal(get(t, h, "/api/v1/query?method=get_lis_equipment&OnlyActive=1&Search=ALIFAX", "k").Body.Bytes(), &found)
	if len(all) != len(active)+1 || len(found) != 2 {
		t.Fatalf("справочник: all=%d active=%d alifax=%d", len(all), len(active), len(found))
	}
	base := "/api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=10-D&AgeFrom=18&AgeTo=99&Sex=2&DateFrom=16.11.2026&DateTo=22.11.2026"
	full := unwrapStats(t, get(t, h, base, "k").Body.Bytes())
	if r := unwrapStats(t, get(t, h, base+"&EquipmentId=48", "k").Body.Bytes()); r.Count != 0 {
		t.Fatalf("code вместо id не должен находить прибор: %d", r.Count)
	}
	for _, p := range []string{"103842204"} {
		r := unwrapStats(t, get(t, h, base+"&EquipmentId="+p, "k").Body.Bytes())
		if len(r.ByEquipment) != 1 || r.ByEquipment[0].EquipmentID != 103842204 || r.Count != r.ByEquipment[0].Count || r.Count == 0 || r.Count >= full.Count {
			t.Fatalf("фильтр %s: count=%d by=%+v", p, r.Count, r.ByEquipment)
		}
		for _, v := range r.Values {
			if v.Equipment != "Mindray BS800." {
				t.Fatalf("чужой прибор: %+v", v)
			}
		}
	}
	if r := unwrapStats(t, get(t, h, base+"&EquipmentId=167778411", "k").Body.Bytes()); r.Count != 0 {
		t.Fatalf("прибор без результатов: %d", r.Count)
	}
}

// done_date в каждом результате (время выполнения в пределах дня статистики) и заглушка склада.
func TestDoneDateAndStock(t *testing.T) {
	h := handler("")
	u := "/api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=10-D&AgeFrom=18&AgeTo=99&DateFrom=16.11.2026&DateTo=16.11.2026"
	st := unwrapStats(t, get(t, h, u, "k").Body.Bytes())
	if len(st.Values) == 0 {
		t.Fatal("нет значений")
	}
	for _, v := range st.Values {
		d, err := time.Parse("2006-01-02T15:04:05", v.DoneDate)
		if err != nil || d.Format("2006-01-02") != "2026-11-16" || d.Hour() < 7 || d.Hour() > 23 {
			t.Fatalf("done_date %q: %v", v.DoneDate, err)
		}
		if !strings.HasPrefix(v.SampleNo, "261116-10-D-") {
			t.Fatalf("sampleNo %q", v.SampleNo)
		}
		if a, err := time.Parse("2006-01-02T15:04:05.000", v.ActivationDate); err != nil || !a.Before(d) {
			t.Fatalf("activation_date %q: %v", v.ActivationDate, err)
		}
	}
	var s struct {
		Available bool    `json:"available"`
		Quantity  float64 `json:"quantity"`
	}
	if rec := get(t, h, "/stock?lot=L1-OLD", ""); rec.Code != 401 {
		t.Fatalf("ожидался 401, получено %d", rec.Code)
	}
	if err := json.Unmarshal(get(t, h, "/stock?lot=L1-OLD", "k").Body.Bytes(), &s); err != nil || !s.Available || s.Quantity != 2 {
		t.Fatalf("склад: %v %+v", err, s)
	}
	if err := json.Unmarshal(get(t, h, "/stock?lot=L2", "k").Body.Bytes(), &s); err != nil || s.Available {
		t.Fatalf("склад: %v %+v", err, s)
	}
}
