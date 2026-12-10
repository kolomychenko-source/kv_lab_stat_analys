// mock-lis — тестовый API ЛИС для kv_lab_stat_analys.
//
//      GET /api/v1/query?method=get_lis_tests&Search=<часть кода или названия>
//      GET /api/v1/query?method=get_lis_equipment&OnlyActive=1&Search=<часть названия или кода>
//      GET /api/v1/query?method=get_lis_test_stats_by_sex_age&TestCode=..&AgeFrom=..&AgeTo=..&DateFrom=dd.MM.yyyy&DateTo=dd.MM.yyyy[&Sex=1|2][&EquipmentId=<id прибора>]
//      GET /api/v1/query?method=get_lis_qc_data&TestCode=..&DateFrom=dd.MM.yyyy&DateTo=dd.MM.yyyy[&EquipmentId=<id прибора>]
//
// Данные детерминированные: для каждого теста и дня генерируется один и тот же набор пациентов,
// поэтому разные возрастные диапазоны — срезы одной выборки. В неделях с номером, кратным 4,
// значения систематически смещены вверх (имитация сдвига калибровки анализатора).
package main

import (
        "encoding/json"
        "fmt"
        "hash/fnv"
        "log"
        "math"
        "math/rand"
        "net/http"
        "os"
        "sort"
        "strconv"
        "strings"
        "time"
)

type norm struct{ low, high float64 }

type testDef struct {
        ID       int64
        Code     string
        Name     string
        EngName  string
        Unit     string
        Male     norm
        Female   norm
        PerDay   int     // пациентов в день
        Decimals int     // знаков после запятой
        Shift    float64 // относительный сдвиг в «плохие» недели
}

var tests = []testDef{
        {1001, "64-01", "Тестостерон общий", "Testosterone total", "нмоль/л", norm{8.64, 29}, norm{0.35, 2.6}, 40, 2, 0.12},
        {1002, "10-D", "Глюкоза", "Glucose", "ммоль/л", norm{4.1, 5.9}, norm{4.1, 5.9}, 120, 2, 0.08},
        {1003, "11-ALT", "Аланинаминотрансфераза (АЛТ)", "ALT", "Ед/л", norm{0, 41}, norm{0, 33}, 90, 0, 0.15},
        {1004, "12-HGB", "Гемоглобин", "Hemoglobin", "г/л", norm{130, 170}, norm{120, 150}, 150, 0, 0.05},
        {1005, "13-TSH", "Тиреотропный гормон (ТТГ)", "TSH", "мкМЕ/мл", norm{0.4, 4.0}, norm{0.4, 4.0}, 60, 3, 0.12},
        {1006, "14-CREA", "Креатинин", "Creatinine", "мкмоль/л", norm{62, 106}, norm{44, 80}, 100, 0, 0.1},
        {1007, "15-CHOL", "Холестерин общий", "Cholesterol total", "ммоль/л", norm{0, 5.2}, norm{0, 5.2}, 80, 2, 0.07},
}

type value struct {
        Age         int      `json:"age"`
        Sex         int      `json:"sex"`
        RequestDate string   `json:"requestDate"`
        Value       float64  `json:"value"`
        ValueRaw    string   `json:"valueRaw"`
        Unit        string   `json:"unit"`
        NormLow     *float64 `json:"normLow"`
        NormHigh    *float64 `json:"normHigh"`
        NormStatus  string   `json:"normStatus"`
        Equipment   string   `json:"equipment"` // как в KVAPI: название анализатора (прибора)
        DoneDate    string   `json:"done_date"` // дата и время выполнения результата
        // SampleNo — номер пробы. Реальный KVAPI его пока не передаёт; в mock — для локальной проверки
        // колонки «Номер пробы» (бэкенд принимает также sampleNumber/barcode/requestNo/requestNumber/folderNo/sample_no).
        SampleNo string `json:"sampleNo,omitempty"`
        // ActivationDate — дата активации пробы (как в KVAPI: без часового пояса, с миллисекундами).
        ActivationDate string `json:"activation_date,omitempty"`
}

// equipmentStats — элемент byEquipment (агрегаты по анализатору), как в KVAPI.
type equipmentStats struct {
        EquipmentID int64    `json:"equipmentId"`
        Equipment   string   `json:"equipment"`
        Count       int      `json:"count"`
        MinValue    *float64 `json:"minValue"`
        MaxValue    *float64 `json:"maxValue"`
        AvgValue    *float64 `json:"avgValue"`
        MedianValue *float64 `json:"medianValue"`
        NormalCount int      `json:"normalCount"`
        LowCount    int      `json:"lowCount"`
        HighCount   int      `json:"highCount"`
        NoNormCount int      `json:"noNormCount"`
}

type statsResponse struct {
        FilterParams map[string]any   `json:"filterParams"` // как в KVAPI: объект
        Count        int              `json:"count"`
        MinValue     *float64         `json:"minValue"`
        MaxValue     *float64         `json:"maxValue"`
        AvgValue     *float64         `json:"avgValue"`
        MedianValue  *float64         `json:"medianValue"`
        NormalCount  int              `json:"normalCount"`
        LowCount     int              `json:"lowCount"`
        HighCount    int              `json:"highCount"`
        NoNormCount  int              `json:"noNormCount"`
        ByEquipment  []equipmentStats `json:"byEquipment"`
        Values       []value          `json:"values"`
}

type lisTest struct {
        ID             int64  `json:"id"`
        Code           string `json:"code"`
        Name           string `json:"name"`
        EngName        string `json:"engName"`
        Mnemonics      string `json:"mnemonics"`
        AlphaCode      string `json:"alphaCode"`
        Format         string `json:"format"`
        ResultTypeName string `json:"resultTypeName"`
        Description    string `json:"description"`
        Rank           int    `json:"rank"`
        Unit           string `json:"unit"`
        Removed        int    `json:"removed"`
}

func findTest(code string) *testDef {
        for i := range tests {
                if strings.EqualFold(tests[i].Code, code) {
                        return &tests[i]
                }
        }
        return nil
}

// shiftedWeek — неделя с систематическим сдвигом (номер ISO-недели кратен 4).
func shiftedWeek(d time.Time) bool {
        _, w := d.ISOWeek()
        return w%4 == 0
}

func seed(parts ...string) int64 {
        h := fnv.New64a()
        for _, p := range parts {
                h.Write([]byte(p))
                h.Write([]byte{0})
        }
        return int64(h.Sum64() >> 1)
}

func round(v float64, d int) float64 {
        p := math.Pow(10, float64(d))
        return math.Round(v*p) / p
}

// equipmentDef — прибор mock-ЛИС: id, название, доля результатов (из 10) и систематический сдвиг.
type equipmentDef struct {
        ID    int64
        Code  string
        Name  string
        Share int     // сколько результатов из каждых 10
        Bias  float64 // относительный сдвиг значений прибора
}

// equipment — приборы как в реальном KVAPI; «Mindray BS800.» — отдельный прибор с другим id
// и небольшим положительным смещением (чтобы была видна разбивка по анализаторам).
var equipment = []equipmentDef{
        {67097919, "31", "Mindray BS800", 7, 0},
        {102557306, "47", "Mindray Cl2000Bs800", 2, 0},
        {103842204, "48", "Mindray BS800.", 1, 0.06},
}

// catalogEquipment — справочник приборов (метод get_lis_equipment): приборы с результатами
// плюс приборы без результатов, один из них отключён.
type lisEquipment struct {
        ID       int64  `json:"id"`
        Code     string `json:"code"`
        Name     string `json:"name"`
        Model    string `json:"model"`
        Producer string `json:"producer"`
        Removed  int    `json:"removed"`
        Disabled int    `json:"disabled"`
}

func catalogEquipment() []lisEquipment {
        out := []lisEquipment{}
        for _, e := range equipment {
                out = append(out, lisEquipment{ID: e.ID, Code: e.Code, Name: e.Name, Producer: "Mindray"})
        }
        return append(out,
                lisEquipment{ID: 167781188, Code: "55", Name: "Alifax HBL"},
                lisEquipment{ID: 167778411, Code: "54", Name: "Alifax Roller-20"},
                lisEquipment{ID: 160000001, Code: "12", Name: "Sysmex XN-1000 (списан)", Disabled: 1})
}

// matchEquipment — подходит ли прибор под параметр EquipmentId (id прибора, как в KVAPI).
func matchEquipment(name, param string) bool {
        if param == "" {
                return true
        }
        for _, e := range equipment {
                if e.Name == name {
                        return strconv.FormatInt(e.ID, 10) == param
                }
        }
        return false
}

// mockEquipment — детерминированный выбор прибора по номеру результата за день
// (не расходует генератор случайных чисел).
func mockEquipment(i int) equipmentDef {
        k := i % 10
        for _, e := range equipment {
                if k < e.Share {
                        return e
                }
                k -= e.Share
        }
        return equipment[0]
}

// dayValues — все результаты теста за день (без фильтров), детерминированно.
func dayValues(t *testDef, day time.Time) []value {
        r := rand.New(rand.NewSource(seed(t.Code, day.Format("2006-01-02"))))
        n := t.PerDay/2 + r.Intn(t.PerDay+1)
        out := make([]value, 0, n)
        for i := 0; i < n; i++ {
                sex := 1 + r.Intn(2)
                age := 18 + r.Intn(70)
                nr := t.Male
                if sex == 2 {
                        nr = t.Female
                }
                mid, sd := (nr.low+nr.high)/2, (nr.high-nr.low)/4
                if nr.low == 0 { // верхняя граница нормы: распределение ближе к нижней части
                        mid, sd = nr.high*0.6, nr.high*0.25
                }
                v := mid + r.NormFloat64()*sd*1.1 + float64(age-50)*sd*0.004
                if shiftedWeek(day) {
                        v *= 1 + t.Shift
                }
                eq := mockEquipment(i)
                v *= 1 + eq.Bias
                v = round(math.Max(v, math.Pow(10, -float64(t.Decimals))), t.Decimals)
                lo, hi := nr.low, nr.high
                status := "normal"
                if v < lo {
                        status = "low"
                } else if v > hi {
                        status = "high"
                }
                raw := " " + strings.Replace(strconv.FormatFloat(v, 'f', t.Decimals, 64), ".", ",", 1)
                // время выполнения: равномерно 07:00–23:00
                done := day.Add(7*time.Hour + time.Duration(i*16*3600/max(n, 1))*time.Second)
                out = append(out, value{Age: age, Sex: sex, RequestDate: day.Format("2006-01-02"), Value: v, ValueRaw: raw,
                        Unit: t.Unit, NormLow: &lo, NormHigh: &hi, NormStatus: status, Equipment: eq.Name,
                        DoneDate: done.Format("2006-01-02T15:04:05"),
                        SampleNo: fmt.Sprintf("%s-%s-%04d", day.Format("060102"), t.Code, i+1),
                        // активация пробы — за 5–64 мин до выполнения
                        ActivationDate: done.Add(-time.Duration(5+i%60) * time.Minute).Format("2006-01-02T15:04:05.000")})
        }
        return out
}

const dateFmt = "02.01.2006"

func buildStats(t *testDef, code string, sex, ageFrom, ageTo int, from, to time.Time, eqParam string) statsResponse {
        fp := map[string]any{"testCode": code, "testName": nil, "sex": nil, "ageFrom": ageFrom, "ageTo": ageTo,
                "dateFrom": from.Format("2006-01-02"), "dateTo": to.Format("2006-01-02")}
        if sex == 1 || sex == 2 {
                fp["sex"] = sex
        }
        if t != nil {
                fp["testName"] = t.Name
        }
        if eqParam != "" {
                fp["equipmentId"] = eqParam
        }
        resp := statsResponse{FilterParams: fp, Values: []value{}, ByEquipment: []equipmentStats{}}
        if t == nil {
                return resp
        }
        for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
                for _, v := range dayValues(t, d) {
                        if v.Age < ageFrom || v.Age > ageTo || (sex == 1 || sex == 2) && v.Sex != sex || !matchEquipment(v.Equipment, eqParam) {
                                continue
                        }
                        resp.Values = append(resp.Values, v)
                }
        }
        resp.Count = len(resp.Values)
        agg := aggregate(resp.Values)
        resp.MinValue, resp.MaxValue, resp.AvgValue, resp.MedianValue = agg.MinValue, agg.MaxValue, agg.AvgValue, agg.MedianValue
        resp.NormalCount, resp.LowCount, resp.HighCount, resp.NoNormCount = agg.NormalCount, agg.LowCount, agg.HighCount, agg.NoNormCount
        for _, e := range equipment {
                var vs []value
                for _, v := range resp.Values {
                        if v.Equipment == e.Name {
                                vs = append(vs, v)
                        }
                }
                if len(vs) == 0 {
                        continue
                }
                a := aggregate(vs)
                a.EquipmentID, a.Equipment = e.ID, e.Name
                resp.ByEquipment = append(resp.ByEquipment, a)
        }
        return resp
}

// aggregate — агрегаты выборки (count, min/max/avg/median, счётчики норм).
func aggregate(vs []value) equipmentStats {
        out := equipmentStats{Count: len(vs)}
        if len(vs) == 0 {
                return out
        }
        vals := make([]float64, 0, len(vs))
        sum := 0.0
        for _, v := range vs {
                vals = append(vals, v.Value)
                sum += v.Value
                switch v.NormStatus {
                case "low":
                        out.LowCount++
                case "high":
                        out.HighCount++
                case "normal":
                        out.NormalCount++
                default:
                        out.NoNormCount++
                }
        }
        sort.Float64s(vals)
        mn, mx, avg := vals[0], vals[len(vals)-1], round(sum/float64(len(vals)), 3)
        med := vals[len(vals)/2]
        if len(vals)%2 == 0 {
                med = (vals[len(vals)/2-1] + vals[len(vals)/2]) / 2
        }
        out.MinValue, out.MaxValue, out.AvgValue, out.MedianValue = &mn, &mx, &avg, &med
        return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
        w.Header().Set("Content-Type", "application/json; charset=utf-8")
        w.WriteHeader(code)
        _ = json.NewEncoder(w).Encode(v)
}

func handler(apiKey string) http.Handler {
        mux := http.NewServeMux()
        mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
        // Заглушка складской системы КВАЛИТИ (проверка остатков предыдущего лота реагента):
        // GET /stock?lot=&article=&equipmentId= → {"available":bool,"quantity":n,"packages":[...]}.
        // Лоты, оканчивающиеся на «-OLD», считаются оставшимися на складе.
        mux.HandleFunc("/stock", func(w http.ResponseWriter, r *http.Request) {
                auth := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
                if auth == "" || (apiKey != "" && auth != apiKey) {
                        writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
                        return
                }
                lot := strings.TrimSpace(r.URL.Query().Get("lot"))
                if strings.HasSuffix(strings.ToUpper(lot), "-OLD") {
                        writeJSON(w, 200, map[string]any{"available": true, "quantity": 2,
                                "packages": []map[string]string{{"packageNo": lot + "-P1"}, {"packageNo": lot + "-P2"}}})
                        return
                }
                writeJSON(w, 200, map[string]any{"available": false, "quantity": 0, "packages": []any{}})
        })
        mux.HandleFunc("/api/v1/query", func(w http.ResponseWriter, r *http.Request) {
                auth := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
                if auth == "" || (apiKey != "" && auth != apiKey) {
                        writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
                        return
                }
                q := r.URL.Query()
                switch q.Get("method") {
                case "get_lis_tests":
                        s := strings.ToLower(strings.TrimSpace(q.Get("Search")))
                        out := []lisTest{}
                        for i, t := range tests {
                                if s == "" || strings.Contains(strings.ToLower(t.Code), s) || strings.Contains(strings.ToLower(t.Name), s) {
                                        out = append(out, lisTest{ID: t.ID, Code: t.Code, Name: t.Name, EngName: t.EngName, Mnemonics: t.Code,
                                                AlphaCode: t.Code, Format: "N", ResultTypeName: "Числовой", Rank: i + 1, Unit: t.Unit})
                                }
                        }
                        writeJSON(w, 200, out)
                case "get_lis_equipment":
                        s := strings.ToLower(strings.TrimSpace(q.Get("Search")))
                        onlyActive := q.Get("OnlyActive") == "1"
                        out := []lisEquipment{}
                        for _, e := range catalogEquipment() {
                                if onlyActive && (e.Disabled != 0 || e.Removed != 0) {
                                        continue
                                }
                                if s == "" || strings.Contains(strings.ToLower(e.Name), s) || strings.Contains(strings.ToLower(e.Code), s) {
                                        out = append(out, e)
                                }
                        }
                        writeJSON(w, 200, out)
                case "get_lis_test_stats_by_sex_age":
                        from, err1 := time.Parse(dateFmt, q.Get("DateFrom"))
                        to, err2 := time.Parse(dateFmt, q.Get("DateTo"))
                        ageFrom, err3 := strconv.Atoi(q.Get("AgeFrom"))
                        ageTo, err4 := strconv.Atoi(q.Get("AgeTo"))
                        if err1 != nil || err2 != nil || err3 != nil || err4 != nil || to.Before(from) || to.Sub(from) > 400*24*time.Hour {
                                writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad parameters"})
                                return
                        }
                        sex, _ := strconv.Atoi(q.Get("Sex"))
                        code := q.Get("TestCode")
                        // Формат реального KVAPI: {"result_type":"raw_json","data":{...}}
                        writeJSON(w, 200, map[string]any{"result_type": "raw_json", "data": buildStats(findTest(code), code, sex, ageFrom, ageTo, from, to, strings.TrimSpace(q.Get("EquipmentId")))})
                case "get_lis_qc_data":
                        from, ok1 := parseQCDate(q.Get("DateFrom"))
                        to, ok2 := parseQCDate(q.Get("DateTo"))
                        code := strings.TrimSpace(q.Get("TestCode"))
                        if !ok1 || !ok2 || code == "" || to.Before(from) || to.Sub(from) > 400*24*time.Hour {
                                writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad parameters"})
                                return
                        }
                        eq := strings.TrimSpace(q.Get("EquipmentId"))
                        var data []qcPoint
                        if strings.EqualFold(code, "ALL") {
                                data = []qcPoint{}
                                for i := range tests {
                                        data = append(data, buildQC(&tests[i], from, to, eq)...)
                                }
                        } else {
                                data = buildQC(findTest(code), from, to, eq)
                        }
                        writeJSON(w, 200, map[string]any{"result_type": "raw_json", "data": data})
                default:
                        writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown method"})
                }
        })
        return mux
}

func main() {
        addr := os.Getenv("MOCK_LIS_ADDR")
        if addr == "" {
                addr = ":8080"
        }
        log.Printf("mock-lis слушает %s", addr)
        srv := &http.Server{Addr: addr, Handler: handler(os.Getenv("MOCK_LIS_API_KEY")), ReadHeaderTimeout: 10 * time.Second}
        log.Fatal(srv.ListenAndServe())
}
