package lis

import (
        "context"
        "encoding/json"
        "errors"
        "fmt"
        "io"
        "math"
        "net/http"
        "net/url"
        "strconv"
        "strings"
        "time"
)

// DefaultQCMethod — метод данных контроля качества ЛИС.
//
//      GET {lis_api_url}?method=get_lis_qc_data&DateFrom=dd.MM.yyyy&DateTo=dd.MM.yyyy&TestCode=31-01
//      Authorization: Bearer <API_KEY>
//
// TestCode обязателен; даты — без времени, в том же формате, что у остальных методов KVAPI.
const DefaultQCMethod = "get_lis_qc_data"

// QCPoint — одна точка контроля одного уровня на одном приборе (строка ответа get_lis_qc_data).
type QCPoint struct {
        PointID       int64      `json:"pointId"`
        SeriesID      int64      `json:"seriesId"`
        SeriesName    string     `json:"seriesName"`
        SeriesStart   *time.Time `json:"seriesStart"`
        SeriesEnd     *time.Time `json:"seriesEnd"`
        SeriesActive  *bool      `json:"seriesActive"`
        PointIndex    int        `json:"pointIndex"`
        LevelRank     int        `json:"levelRank"`
        QCMethod      string     `json:"qcMethod"`
        EquipmentID   int64      `json:"equipmentId"`
        EquipmentName string     `json:"equipmentName"`
        TestCode      string     `json:"testCode"`
        TestID        int64      `json:"testId"`
        TestName      string     `json:"testName"`
        MeasureDate   time.Time  `json:"measureDate"`
        Value         float64    `json:"value"`
        TargetMean    *float64   `json:"targetMean"`
        TargetSD      *float64   `json:"targetSd"`
        TargetCV      *float64   `json:"targetCv"`
        ZScore        *float64   `json:"zScore"`
        DeviationPct  *float64   `json:"deviationPct"`
        Removed       bool       `json:"removed"`
}

// flex — значение KVAPI, приходящее то строкой ("67097919"), то числом.
type flex string

func (f *flex) UnmarshalJSON(b []byte) error {
        s := strings.TrimSpace(string(b))
        if s == "null" {
                *f = ""
                return nil
        }
        if strings.HasPrefix(s, `"`) {
                var v string
                if err := json.Unmarshal(b, &v); err != nil {
                        return err
                }
                *f = flex(strings.TrimSpace(v))
                return nil
        }
        *f = flex(s)
        return nil
}

func (f flex) int64() int64 {
        v, err := strconv.ParseInt(string(f), 10, 64)
        if err != nil {
                if x, err2 := strconv.ParseFloat(string(f), 64); err2 == nil {
                        return int64(x)
                }
                return 0
        }
        return v
}

func (f flex) float() *float64 {
        if f == "" {
                return nil
        }
        v, err := strconv.ParseFloat(strings.Replace(string(f), ",", ".", 1), 64)
        if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
                return nil
        }
        return &v
}

func (f flex) time() *time.Time {
        s := string(f)
        if s == "" {
                return nil
        }
        for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05", "2006-01-02"} {
                if t, err := time.Parse(layout, s); err == nil {
                        t = t.UTC()
                        return &t
                }
        }
        return nil
}

func (f flex) boolPtr() *bool {
        s := strings.ToLower(string(f))
        if s == "" {
                return nil
        }
        if s == "1" || s == "true" {
                v := true
                return &v
        }
        if s == "0" || s == "false" {
                v := false
                return &v
        }
        return nil
}

type rawQCPoint struct {
        QCPointID              flex `json:"QCPointId"`
        QCTestSeriesID         flex `json:"QCTestSeriesId"`
        QCTestSeriesName       flex `json:"QCTestSeriesName"`
        SeriesStart            flex `json:"SeriesStart"`
        SeriesEnd              flex `json:"SeriesEnd"`
        Active                 flex `json:"Active"`
        PointIndex             flex `json:"PointIndex"`
        LevelRank              flex `json:"LevelRank"`
        QCMethod               flex `json:"QCMethod"`
        EquipmentID            flex `json:"EquipmentId"`
        EquipmentName          flex `json:"EquipmentName"`
        TestCode               flex `json:"TestCode"`
        TestID                 flex `json:"TestId"`
        TestName               flex `json:"TestName"`
        MeasureDate            flex `json:"MeasureDate"`
        MeasuredValue          flex `json:"MeasuredValue"`
        TargetMean             flex `json:"TargetMean"`
        TargetSD               flex `json:"TargetSD"`
        TargetCV               flex `json:"TargetCV"`
        ZScore                 flex `json:"ZScore"`
        DeviationFromTargetPct flex `json:"DeviationFromTargetPct"`
        IsRemoved              flex `json:"IsRemoved"`
}

// ParseQCData разбирает ответ get_lis_qc_data (массив или обёртки {"result_type":..,"data":[...]}).
// Строки без QCPointId, даты измерения или числового результата пропускаются (skipped — их число).
func ParseQCData(body []byte) (points []QCPoint, skipped int, err error) {
        items, err := parseList(body, "QCPointId")
        if err != nil {
                return nil, 0, err
        }
        var raw []rawQCPoint
        if err := remarshal(items, &raw); err != nil {
                return nil, 0, fmt.Errorf("неожиданный формат данных контроля ЛИС: %w", err)
        }
        points = make([]QCPoint, 0, len(raw))
        for _, r := range raw {
                id := r.QCPointID.int64()
                md := r.MeasureDate.time()
                val := r.MeasuredValue.float()
                if id == 0 || md == nil || val == nil {
                        skipped++
                        continue
                }
                rm := strings.ToLower(string(r.IsRemoved))
                points = append(points, QCPoint{
                        PointID: id, SeriesID: r.QCTestSeriesID.int64(), SeriesName: string(r.QCTestSeriesName),
                        SeriesStart: r.SeriesStart.time(), SeriesEnd: r.SeriesEnd.time(), SeriesActive: r.Active.boolPtr(),
                        PointIndex: int(r.PointIndex.int64()), LevelRank: int(r.LevelRank.int64()), QCMethod: string(r.QCMethod),
                        EquipmentID: r.EquipmentID.int64(), EquipmentName: string(r.EquipmentName),
                        TestCode: string(r.TestCode), TestID: r.TestID.int64(), TestName: string(r.TestName),
                        MeasureDate: *md, Value: *val,
                        TargetMean: r.TargetMean.float(), TargetSD: r.TargetSD.float(), TargetCV: r.TargetCV.float(),
                        ZScore: r.ZScore.float(), DeviationPct: r.DeviationFromTargetPct.float(),
                        Removed: rm == "1" || rm == "true",
                })
        }
        return points, skipped, nil
}

// FetchQC запрашивает точки контроля теста за период (даты включительно, без времени).
func (c *Client) FetchQC(ctx context.Context, method, testCode string, from, to time.Time) ([]QCPoint, error) {
        if c.APIKey == "" {
                return nil, errors.New("не задан API-ключ ЛИС (Администрирование → Настройки)")
        }
        if c.BaseURL == "" {
                return nil, errors.New("не задан адрес API ЛИС (настройка lis_api_url)")
        }
        testCode = strings.TrimSpace(testCode)
        if testCode == "" {
                return nil, errors.New("test_code_required")
        }
        if method == "" {
                method = DefaultQCMethod
        }
        u, err := c.endpoint()
        if err != nil {
                return nil, err
        }
        v := url.Values{}
        v.Set("method", method)
        v.Set("DateFrom", from.Format(dateFmt))
        v.Set("DateTo", to.Format(dateFmt))
        v.Set("TestCode", testCode)
        u.RawQuery = v.Encode()
        req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
        if err != nil {
                return nil, err
        }
        req.Header.Set("Authorization", "Bearer "+c.APIKey)
        req.Header.Set("Accept", "application/json")
        resp, err := c.HTTP.Do(req)
        if err != nil {
                return nil, fmt.Errorf("ошибка соединения с API ЛИС: %w", err)
        }
        defer resp.Body.Close()
        body, err := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
        if err != nil {
                return nil, fmt.Errorf("ошибка чтения ответа ЛИС: %w", err)
        }
        if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
                return nil, fmt.Errorf("API ЛИС отклонил ключ доступа (HTTP %d)", resp.StatusCode)
        }
        if resp.StatusCode >= 300 {
                return nil, fmt.Errorf("API ЛИС вернул HTTP %d: %s; запрос: GET %s", resp.StatusCode, snippet(body), u.String())
        }
        if len(strings.TrimSpace(string(body))) == 0 || strings.TrimSpace(string(body)) == "[]" {
                return []QCPoint{}, nil
        }
        pts, _, err := ParseQCData(body)
        if err != nil && strings.Contains(err.Error(), "пуст") {
                return []QCPoint{}, nil
        }
        return pts, err
}
