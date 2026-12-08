package reagents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLotInputNormalize(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	fields := []UDFField{
		{Code: "box", FieldType: "number", Required: true, Active: true},
		{Code: "kind", FieldType: "select", Options: []string{"A", "B"}, Active: true},
		{Code: "old", FieldType: "text", Active: false},
	}
	in := LotInput{EquipmentID: 5, ReagentName: " GLU ", LotNo: " L1 ", UDF: map[string]any{"box": "2,5", "kind": "A", "old": "x"}}
	if err := in.Normalize(fields, now); err != nil {
		t.Fatal(err)
	}
	if in.LotNo != "L1" || in.Source != SourceWeb || in.OpenedAt == nil || in.UDF["box"] != 2.5 || in.UDF["old"] != nil {
		t.Fatalf("%+v", in)
	}
	bad := []struct {
		in   LotInput
		want string
	}{
		{LotInput{LotNo: "L"}, "equipment_required"},
		{LotInput{EquipmentID: 1, ReagentName: "R"}, "lot_required"},
		{LotInput{EquipmentID: 1, LotNo: "L"}, "reagent_required"},
		{LotInput{EquipmentID: 1, LotNo: "L", ReagentName: "R", ExpiryDate: "31.12.2026"}, "bad_date"},
		{LotInput{EquipmentID: 1, LotNo: "L", ReagentName: "R", Source: "fax"}, "bad_source"},
		{LotInput{EquipmentID: 1, LotNo: "L", ReagentName: "R", UDF: map[string]any{}}, "udf_required:box"},
		{LotInput{EquipmentID: 1, LotNo: "L", ReagentName: "R", UDF: map[string]any{"box": 1, "kind": "C"}}, "udf_bad_value:kind"},
	}
	for _, b := range bad {
		f := fields
		if b.want == "equipment_required" || b.want == "lot_required" || b.want == "reagent_required" {
			f = nil
		}
		if err := b.in.Normalize(f, now); err == nil || err.Error() != b.want {
			t.Errorf("want %s, got %v", b.want, err)
		}
	}
	fut := now.Add(time.Hour)
	in2 := LotInput{EquipmentID: 1, LotNo: "L", ReagentName: "R", OpenedAt: &fut}
	if err := in2.Normalize(nil, now); err == nil || err.Error() != "opened_in_future" {
		t.Error(err)
	}
}

func TestUDFFieldNormalize(t *testing.T) {
	f := UDFField{Code: " Box_1 ", Label: "Коробка"}
	if err := f.Normalize(); err != nil || f.Code != "box_1" || f.FieldType != "text" {
		t.Fatal(f, err)
	}
	for _, c := range []UDFField{{Code: "", Label: "x"}, {Code: "a-b", Label: "x"}, {Code: "a", Label: "x", FieldType: "blob"},
		{Code: "a", Label: "x", FieldType: "select", Options: []string{" "}}} {
		if err := c.Normalize(); err == nil {
			t.Errorf("ожидалась ошибка для %+v", c)
		}
	}
}

func TestReagentKey(t *testing.T) {
	tc, k := ReagentKey(" GLU ", "", " Glucose ")
	if tc != "glu" || k != "glucose" {
		t.Fatal(tc, k)
	}
	if _, k := ReagentKey("", "ART-1", "x"); k != "art-1" {
		t.Fatal(k)
	}
}

func TestCheckStock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("lot") == "L-OLD" && r.URL.Query().Get("article") == "A1" {
			_, _ = w.Write([]byte(`{"available":true,"quantity":3,"packages":[{"packageNo":"P1"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"available":false,"quantity":0}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	q := StockQuery{Lot: "L-OLD", Article: "A1", EquipmentID: 7}
	if r := CheckStock(ctx, StockConfig{Enabled: false, URL: srv.URL}, q, nil); r.Status != "disabled" {
		t.Fatal(r)
	}
	r := CheckStock(ctx, StockConfig{Enabled: true, URL: srv.URL, Token: "tok"}, q, nil)
	if r.Status != "ok" || !r.Available || r.Quantity != 3 || len(r.Packages) == 0 {
		t.Fatalf("%+v", r)
	}
	if r := CheckStock(ctx, StockConfig{Enabled: true, URL: srv.URL, Token: "bad"}, q, nil); r.Status != "error" {
		t.Fatalf("%+v", r)
	}
	if r := CheckStock(ctx, StockConfig{Enabled: true, URL: "ftp://x", Token: "tok"}, q, nil); r.Status != "error" || r.Error != "stock_bad_url" {
		t.Fatalf("%+v", r)
	}
	r = CheckStock(ctx, StockConfig{Enabled: true, URL: srv.URL, Token: "tok"}, StockQuery{Lot: "L2"}, nil)
	if r.Status != "ok" || r.Available {
		t.Fatalf("%+v", r)
	}
}

// Складская система с другим форматом ответа (KVAPI get_wh_product_cart_info): маппинг полей.
func TestCheckStockMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("method") != "get_wh_product_cart_info" || q.Get("barcode") != "1001566" || q.Has("lot") {
			_, _ = w.Write([]byte(`{"serial_number":"x","quantity_location":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"serial_number":"445955","quantity_location":[{"storage_name":"A","quantity":2},{"storage_name":"B","quantity":1}],"exp_date":"2022-02-24"}`))
	}))
	defer srv.Close()
	ctx := context.Background()
	cfg := StockConfig{Enabled: true, URL: srv.URL, Mapping: FieldMapping{
		ExtraParams: "method=get_wh_product_cart_info", LotParam: "barcode", QuantityField: "quantity_location[].quantity"}}
	r := CheckStock(ctx, cfg, StockQuery{Lot: "1001566"}, nil)
	if r.Status != "ok" || !r.Available || r.Quantity != 3 {
		t.Fatalf("%+v", r)
	}
	r = CheckStock(ctx, cfg, StockQuery{Lot: "999"}, nil)
	if r.Status != "ok" || r.Available || r.Quantity != 0 {
		t.Fatalf("пустой склад: %+v", r)
	}
	// путь не найден в ответе — ошибка формата
	cfg.Mapping.QuantityField = "no_such[].quantity"
	if r := CheckStock(ctx, cfg, StockQuery{Lot: "1001566"}, nil); r.Status != "error" || r.Error != "stock_bad_response" {
		t.Fatalf("%+v", r)
	}
}

func TestExtractStockFields(t *testing.T) {
	raw := map[string]any{"quantity": 5.0, "data": map[string]any{"qty": "2,5", "ok": false}, "available": true}
	if n, ok := extractQuantity(raw, ""); !ok || n != 5 {
		t.Fatal(n)
	}
	if n, ok := extractQuantity(raw, "data.qty"); !ok || n != 2.5 {
		t.Fatal(n)
	}
	if extractAvailable(raw, FieldMapping{}, 0) != true {
		t.Fatal("прежний формат: available")
	}
	if extractAvailable(raw, FieldMapping{AvailableField: "data.ok"}, 5) != false {
		t.Fatal("путь доступности")
	}
	if extractAvailable(raw, FieldMapping{QuantityField: "quantity"}, 0) != false {
		t.Fatal("quantity > 0")
	}
}
