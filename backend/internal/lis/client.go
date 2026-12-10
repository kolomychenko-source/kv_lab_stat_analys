// Package lis — клиент внешнего API статистики ЛИС (KVAPI).
//
// Настройка lis_api_url — полный URL эндпоинта (например http://192.168.29.137:6060/api/v1/query);
// клиент использует его как есть и добавляет только параметры запроса. Если указан только хост
// (без пути), подставляется /api/v1/query.
//
// Пример запроса:
//
//	GET {lis_api_url}?method=get_lis_test_stats_by_sex_age&AgeFrom=30&AgeTo=50
//	    &DateFrom=01.01.2026&DateTo=10.01.2026&Sex=2&TestCode=10-22F
//	Authorization: Bearer <API_KEY>
package lis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Value — одно значение из ответа ЛИС.
type Value struct {
	Age         int      `json:"age"`
	Sex         int      `json:"sex"`
	RequestDate string   `json:"requestDate"`
	Value       *float64 `json:"value"`
	ValueRaw    string   `json:"valueRaw"`
	Unit        string   `json:"unit"`
	NormLow     *float64 `json:"normLow"`
	NormHigh    *float64 `json:"normHigh"`
	NormStatus  string   `json:"normStatus"`
	// Equipment — название анализатора (прибора), на котором выполнен результат (текущий KVAPI).
	Equipment *string `json:"equipment,omitempty"`
	// Analyzer — название анализатора в старом формате KVAPI (оставлено для обратной совместимости).
	Analyzer *string `json:"analyzer,omitempty"`
	// DoneDate — дата и время выполнения результата (done_date; принимается и doneDate).
	DoneDate      string `json:"done_date,omitempty"`
	DoneDateCamel string `json:"doneDate,omitempty"`
	// Номер пробы: текущий KVAPI его не передаёт; поддерживаются возможные имена поля (строка или число).
	SampleNo      FlexString `json:"sampleNo,omitempty"`
	SampleNumber  FlexString `json:"sampleNumber,omitempty"`
	Barcode       FlexString `json:"barcode,omitempty"`
	RequestNo     FlexString `json:"requestNo,omitempty"`
	RequestNumber FlexString `json:"requestNumber,omitempty"`
	FolderNo      FlexString `json:"folderNo,omitempty"`
	SampleNoSnake FlexString `json:"sample_no,omitempty"`
	// SampleBarcode — штрихкод пробы (текущий KVAPI: sample_barcode).
	SampleBarcode FlexString `json:"sample_barcode,omitempty"`
	// ActivationDate — дата и время активации пробы (activation_date), как пришли из ЛИС (без часового пояса).
	ActivationDate *string `json:"activation_date,omitempty"`
}

// FlexString — строковое поле JSON, принимающее также число (номер пробы может прийти числом); null — "".
type FlexString string

// UnmarshalJSON принимает строку, число или null.
func (f *FlexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if s[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = FlexString(strings.TrimSpace(v))
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = FlexString(n.String())
	return nil
}

// Sample — номер пробы из первого непустого поля (sample_barcode, sampleNo, sampleNumber, barcode, requestNo, requestNumber,
// folderNo, sample_no); "" — ЛИС номер не передала.
func (v Value) Sample() string {
	for _, s := range []FlexString{v.SampleBarcode, v.SampleNo, v.SampleNumber, v.Barcode, v.RequestNo, v.RequestNumber, v.FolderNo, v.SampleNoSnake} {
		if t := strings.TrimSpace(string(s)); t != "" {
			return t
		}
	}
	return ""
}

// Activation — дата активации пробы как пришла из ЛИС ("" — не передана).
func (v Value) Activation() string {
	if v.ActivationDate == nil {
		return ""
	}
	return strings.TrimSpace(*v.ActivationDate)
}

// Done — дата и время выполнения результата как пришли из ЛИС ("" — не переданы).
func (v Value) Done() string {
	if v.DoneDate != "" {
		return v.DoneDate
	}
	return v.DoneDateCamel
}

// Response — ответ метода get_lis_test_stats_by_sex_age.
type Response struct {
	// filterParams в ЛИС — объект {testCode, sex, ageFrom, ...}; в старых версиях/mock — строка.
	// Храним как есть, чтобы принимать оба варианта.
	FilterParams json.RawMessage `json:"filterParams,omitempty"`
	Count        int             `json:"count"`
	MinValue     *float64        `json:"minValue"`
	MaxValue     *float64        `json:"maxValue"`
	AvgValue     *float64        `json:"avgValue"`
	MedianValue  *float64        `json:"medianValue"`
	NormalCount  int             `json:"normalCount"`
	LowCount     int             `json:"lowCount"`
	HighCount    int             `json:"highCount"`
	NoNormCount  int             `json:"noNormCount"`
	// ByEquipment — агрегаты по анализаторам (текущий KVAPI; в старом формате отсутствует).
	ByEquipment []EquipmentStats `json:"byEquipment,omitempty"`
	Values      []Value          `json:"values"`
}

// Query — параметры запроса.
type Query struct {
	TestCode string
	Sex      int // 0 = оба пола (Fetch делает два запроса: Sex=1 и Sex=2), 1 = муж., 2 = жен.
	AgeFrom  int
	AgeTo    int
	DateFrom time.Time
	DateTo   time.Time
	// Equipment — необязательный фильтр по прибору (параметр EquipmentId KVAPI).
	Equipment *EquipmentRef
}

// Client — HTTP-клиент ЛИС.
type Client struct {
	BaseURL string
	APIKey  string
	Method  string
	HTTP    *http.Client
}

func New(baseURL, apiKey, method string, timeout time.Duration) *Client {
	if method == "" {
		method = "get_lis_test_stats_by_sex_age"
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, Method: method,
		HTTP: &http.Client{Timeout: timeout}}
}

const dateFmt = "02.01.2006"

// DefaultPath — путь эндпоинта, подставляемый, если в lis_api_url указан только хост.
const DefaultPath = "/api/v1/query"

// endpoint разбирает lis_api_url. Полный URL используется как есть; если путь не указан
// (например http://192.168.29.137:6060), подставляется DefaultPath.
func (c *Client) endpoint() (*url.URL, error) {
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("некорректный адрес API ЛИС: %q", c.BaseURL)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = DefaultPath
	}
	return u, nil
}

// BuildURL формирует URL запроса (без ключа — ключ передаётся только в заголовке).
func (c *Client) BuildURL(q Query) (string, error) {
	if c.BaseURL == "" {
		return "", errors.New("не задан адрес API ЛИС (настройка lis_api_url)")
	}
	u, err := c.endpoint()
	if err != nil {
		return "", err
	}
	v := url.Values{}
	v.Set("method", c.Method)
	v.Set("AgeFrom", strconv.Itoa(q.AgeFrom))
	v.Set("AgeTo", strconv.Itoa(q.AgeTo))
	v.Set("DateFrom", q.DateFrom.Format(dateFmt))
	v.Set("DateTo", q.DateTo.Format(dateFmt))
	if q.Sex == 1 || q.Sex == 2 {
		v.Set("Sex", strconv.Itoa(q.Sex))
	}
	v.Set("TestCode", q.TestCode)
	if p := q.Equipment.Param(); p != "" {
		v.Set("EquipmentId", p)
	}
	u.RawQuery = v.Encode()
	return u.String(), nil
}

// Fetch выполняет запрос и возвращает разобранный ответ и сырое тело.
// Если задан q.Equipment, в KVAPI передаётся EquipmentId, а ответ дополнительно
// фильтруется по прибору (FilterEquipment).
// API ЛИС требует параметр Sex, поэтому для «оба пола» (Sex=0) выполняются два запроса
// (Sex=1 и Sex=2), результаты объединяются; сырое тело — от последнего запроса.
func (c *Client) Fetch(ctx context.Context, q Query) (*Response, []byte, error) {
	if q.Sex == 1 || q.Sex == 2 {
		r, body, err := c.fetchOne(ctx, q)
		if err != nil {
			return r, body, err
		}
		return FilterEquipment(r, q.Equipment), body, nil
	}
	var parts []*Response
	var raw []byte
	for _, sex := range []int{1, 2} {
		qq := q
		qq.Sex = sex
		r, body, err := c.fetchOne(ctx, qq)
		if err != nil {
			return nil, body, err
		}
		parts, raw = append(parts, FilterEquipment(r, q.Equipment)), body
	}
	return Merge(parts...), raw, nil
}

// Merge объединяет ответы ЛИС (например, по мужчинам и женщинам) в один.
// Агрегаты byEquipment объединяются по equipmentId (см. mergeEquipment).
func Merge(parts ...*Response) *Response {
	out := &Response{Values: []Value{}}
	var nums []float64
	for _, p := range parts {
		if p == nil {
			continue
		}
		if len(out.FilterParams) == 0 {
			out.FilterParams = p.FilterParams
		}
		out.Count += p.Count
		out.NormalCount += p.NormalCount
		out.LowCount += p.LowCount
		out.HighCount += p.HighCount
		out.NoNormCount += p.NoNormCount
		out.Values = append(out.Values, p.Values...)
		for _, v := range p.Values {
			if v.Value != nil {
				nums = append(nums, *v.Value)
			}
		}
	}
	out.ByEquipment = mergeEquipment(parts, out.Values)
	if len(nums) > 0 {
		mn, mx, avg, med := describe(nums)
		out.MinValue, out.MaxValue, out.AvgValue, out.MedianValue = &mn, &mx, &avg, &med
	}
	return out
}

func (c *Client) fetchOne(ctx context.Context, q Query) (*Response, []byte, error) {
	if c.APIKey == "" {
		return nil, nil, errors.New("не задан API-ключ ЛИС (Администрирование → Настройки)")
	}
	full, err := c.BuildURL(q)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, full, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Accept", "application/json")
	start := time.Now()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, &RequestError{Msg: fmt.Sprintf("ошибка соединения с API ЛИС: %v", err), URL: full, Elapsed: time.Since(start)}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 200<<20))
	rerr := func(msg string) *RequestError {
		return &RequestError{Msg: msg, Status: resp.StatusCode, URL: full, Elapsed: time.Since(start),
			ContentType: resp.Header.Get("Content-Type"), RequestID: requestID(resp.Header),
			BodySize: len(body), Body: head(body, 4000)}
	}
	if err != nil {
		return nil, nil, rerr(fmt.Sprintf("ошибка чтения ответа ЛИС: %v", err))
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, body, rerr(fmt.Sprintf("API ЛИС отклонил ключ доступа (HTTP %d)", resp.StatusCode))
	}
	if resp.StatusCode >= 300 {
		// URL запроса (без ключа — он только в заголовке) помогает сверить вызов с Postman.
		return nil, body, rerr(fmt.Sprintf("API ЛИС вернул HTTP %d: %s; запрос: GET %s", resp.StatusCode, snippet(body), full))
	}
	r, err := Parse(body)
	if err != nil {
		return nil, body, rerr(fmt.Sprintf("%v; ответ: %s; запрос: GET %s", err, snippet(body), full))
	}
	return r, body, nil
}

// RequestError — ошибка обращения к API ЛИС с диагностикой для журнала
// (статус, URL без ключа, время, заголовки, начало тела ответа).
type RequestError struct {
	Msg         string
	Status      int
	URL         string
	Elapsed     time.Duration
	ContentType string
	RequestID   string
	BodySize    int
	Body        string
}

func (e *RequestError) Error() string { return e.Msg }

// LogFields — пары ключ/значение для applog.
func (e *RequestError) LogFields() []any {
	return []any{"http_status", e.Status, "url", e.URL, "elapsed_ms", e.Elapsed.Milliseconds(),
		"content_type", e.ContentType, "request_id", e.RequestID, "response_bytes", e.BodySize, "response", e.Body}
}

func requestID(h http.Header) string {
	for _, k := range []string{"X-Request-Id", "X-Request-ID", "X-Correlation-Id", "Request-Id"} {
		if v := h.Get(k); v != "" {
			return v
		}
	}
	return ""
}

func head(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len([]rune(s)) > 300 {
		s = string([]rune(s)[:300]) + "…"
	}
	return s
}

// Parse разбирает ответ. Допускаются обёртки {"data": {...}}, {"data": [{...}]}, [{...}],
// а также текстовый префикс перед JSON.
func Parse(body []byte) (*Response, error) {
	body = bytes.TrimSpace(body)
	if i := bytes.IndexAny(body, "{["); i > 0 {
		body = body[i:]
	}
	if len(body) == 0 {
		return nil, errors.New("пустой ответ API ЛИС")
	}
	var probe any
	if err := json.Unmarshal(body, &probe); err != nil {
		return nil, fmt.Errorf("ответ API ЛИС не является JSON: %w", err)
	}
	obj, err := unwrap(probe)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(obj)
	var r Response
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("неожиданный формат ответа ЛИС: %w", err)
	}
	if r.Values == nil {
		r.Values = []Value{}
	}
	return &r, nil
}

func unwrap(v any) (map[string]any, error) {
	for depth := 0; depth < 6; depth++ {
		switch t := v.(type) {
		case []any:
			if len(t) == 0 {
				return map[string]any{"values": []any{}}, nil
			}
			v = t[0]
		case map[string]any:
			if _, ok := t["values"]; ok {
				return t, nil
			}
			if _, ok := t["count"]; ok {
				return t, nil
			}
			found := false
			for _, k := range []string{"data", "result", "rows", "items"} {
				if inner, ok := t[k]; ok {
					v, found = inner, true
					break
				}
			}
			if !found {
				if msg, ok := t["error"]; ok {
					return nil, fmt.Errorf("API ЛИС вернул ошибку: %v", msg)
				}
				return nil, errors.New("в ответе ЛИС не найдено поле values")
			}
		case string:
			// ЛИС может вернуть JSON, упакованный в строку: [{"result":"{...}"}]
			var inner any
			if err := json.Unmarshal([]byte(t), &inner); err != nil {
				return nil, errors.New("неожиданный формат ответа ЛИС")
			}
			v = inner
		default:
			return nil, errors.New("неожиданный формат ответа ЛИС")
		}
	}
	return nil, errors.New("слишком глубокая вложенность ответа ЛИС")
}

// Ping проверяет соединение и ключ: выполняет короткий запрос за 1 день.
func (c *Client) Ping(ctx context.Context, testCode string) (int, error) {
	if testCode == "" {
		testCode = "__ping__"
	}
	now := time.Now()
	r, _, err := c.Fetch(ctx, Query{TestCode: testCode, Sex: 2, AgeFrom: 0, AgeTo: 120, DateFrom: now, DateTo: now})
	if err != nil {
		return 0, err
	}
	return r.Count, nil
}
