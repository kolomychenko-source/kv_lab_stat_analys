package lis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const testsSample = `тесто
Строк: 1
Время: 133 ms
table_json
[
  {
    "result": "[{\"id\":190676913,\"code\":\"168-диа\",\"name\":\"Дигидротестостерон (ДГТ)\",\"engName\":\"\",\"mnemonics\":\"\",\"alphaCode\":\"\",\"format\":\"\",\"resultTypeName\":\"\",\"description\":\"\",\"rank\":1,\"unit\":\"пг\\/мл\",\"removed\":0},{\"id\":42806,\"code\":\"169-01\",\"name\":\"Тестостерон свободный\",\"engName\":\"\",\"mnemonics\":\"\",\"alphaCode\":\"\",\"format\":\"2\",\"resultTypeName\":\"\",\"description\":\"\",\"rank\":1,\"unit\":\"пг\\/мл\",\"removed\":0},{\"id\":44916377,\"code\":\"18-280-01\",\"name\":\"Тестостерон свободный\",\"engName\":\"\",\"mnemonics\":\"\",\"alphaCode\":\"\",\"format\":\"2\",\"resultTypeName\":\"\",\"description\":\"\",\"rank\":1,\"unit\":\"пмоль\\/л\",\"removed\":0},{\"id\":42798,\"code\":\"64-01\",\"name\":\"Тестостерон общий\",\"rank\":1,\"removed\":1}]"
  }
]`

func TestParseTestsSample(t *testing.T) {
	got, err := ParseTests([]byte(testsSample))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("ожидалось 4 теста, получено %d", len(got))
	}
	if got[0].Code != "168-диа" || got[0].Unit != "пг/мл" || got[0].ID != 190676913 {
		t.Fatalf("неверный первый тест: %+v", got[0])
	}
	if got[2].Unit != "пмоль/л" {
		t.Fatalf("неверная единица: %q", got[2].Unit)
	}
	if got[3].Unit != "" || got[3].Removed != 1 {
		t.Fatalf("неверный удалённый тест: %+v", got[3])
	}
}

func TestParseTestsPlainArray(t *testing.T) {
	got, err := ParseTests([]byte(`[{"id":1,"code":"10-22F","name":"X","unit":"г/л","removed":0}]`))
	if err != nil || len(got) != 1 || got[0].Code != "10-22F" {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestSearchTestsRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Query().Get("method") != "get_lis_tests" || r.URL.Query().Get("Search") != "10-D" {
			w.WriteHeader(400)
			return
		}
		if r.URL.Query().Get("key") != "" || r.URL.Query().Get("api_key") != "" {
			w.WriteHeader(400)
			return
		}
		_, _ = w.Write([]byte(testsSample))
	}))
	defer srv.Close()
	c := New(srv.URL, "k", "", 5*time.Second)
	got, err := c.SearchTests(context.Background(), "", "10-D")
	if err != nil || len(got) != 4 {
		t.Fatalf("got %d err %v", len(got), err)
	}
}

func TestParseStatsWrappedInResultString(t *testing.T) {
	body := `x
[{"result":"{\"count\":1,\"values\":[{\"age\":30,\"sex\":2,\"value\":1.5}]}"}]`
	r, err := Parse([]byte(body))
	if err != nil || r.Count != 1 || len(r.Values) != 1 {
		t.Fatalf("r %+v err %v", r, err)
	}
}
