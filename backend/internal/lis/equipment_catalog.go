package lis

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DefaultEquipmentMethod — метод справочника приборов (анализаторов) ЛИС.
//
//	GET {lis_api_url}?method=get_lis_equipment&OnlyActive=1&Search=
//	Authorization: Bearer <API_KEY>
const DefaultEquipmentMethod = "get_lis_equipment"

// Equipment — прибор из справочника ЛИС (get_lis_equipment).
type Equipment struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Model    string `json:"model"`
	Producer string `json:"producer"`
	Removed  int    `json:"removed"`
	Disabled int    `json:"disabled"`
}

// EquipmentRef — выбранный пользователем прибор (фильтр отчёта или исследования РИ).
type EquipmentRef struct {
	ID   int64  `json:"id"`
	Code string `json:"code,omitempty"`
	Name string `json:"name,omitempty"`
}

// Param — значение параметра EquipmentId для KVAPI: byCode=false — id прибора
// (как equipmentId в byEquipment), byCode=true — code прибора (настройка lis_equipment_param).
// ОТКРЫТЫЙ ВОПРОС к KVAPI: в примере запроса EquipmentId=54 совпадает с code
// («Alifax Roller-20», id=167778411), поэтому режим вынесен в настройку.
func (e *EquipmentRef) Param(byCode bool) string {
	if e == nil {
		return ""
	}
	if byCode && strings.TrimSpace(e.Code) != "" {
		return strings.TrimSpace(e.Code)
	}
	if e.ID > 0 {
		return strconv.FormatInt(e.ID, 10)
	}
	return strings.TrimSpace(e.Code)
}

// ListEquipment возвращает справочник приборов ЛИС (onlyActive — только действующие).
func (c *Client) ListEquipment(ctx context.Context, method, search string, onlyActive bool) ([]Equipment, error) {
	if c.APIKey == "" {
		return nil, errors.New("не задан API-ключ ЛИС (Администрирование → Настройки)")
	}
	if c.BaseURL == "" {
		return nil, errors.New("не задан адрес API ЛИС (настройка lis_api_url)")
	}
	if method == "" {
		method = DefaultEquipmentMethod
	}
	u, err := c.endpoint()
	if err != nil {
		return nil, err
	}
	v := url.Values{}
	v.Set("method", method)
	if onlyActive {
		v.Set("OnlyActive", "1")
	} else {
		v.Set("OnlyActive", "0")
	}
	v.Set("Search", search)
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
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, fmt.Errorf("ошибка чтения ответа ЛИС: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("API ЛИС отклонил ключ доступа (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("API ЛИС вернул HTTP %d: %s; запрос: GET %s", resp.StatusCode, snippet(body), u.String())
	}
	return ParseEquipmentList(body)
}

// ParseEquipmentList разбирает ответ get_lis_equipment: простой массив, обёртки
// {"result_type":..,"data":[...]}, [{"result":"<JSON строкой>"}], текстовый префикс.
// Элементы без id пропускаются.
func ParseEquipmentList(body []byte) ([]Equipment, error) {
	items, err := parseList(body, "id")
	if err != nil {
		return nil, err
	}
	var out []Equipment
	if err := remarshal(items, &out); err != nil {
		return nil, fmt.Errorf("неожиданный формат списка приборов ЛИС: %w", err)
	}
	res := make([]Equipment, 0, len(out))
	for _, e := range out {
		if e.ID == 0 {
			continue
		}
		e.Code, e.Name = strings.TrimSpace(e.Code), strings.TrimSpace(e.Name)
		res = append(res, e)
	}
	return res, nil
}

// FilterEquipment оставляет в ответе только результаты выбранного прибора и пересчитывает
// агрегаты. Защита на случай, если KVAPI проигнорирует параметр EquipmentId. Значения
// сопоставляются по id (через byEquipment), а при неизвестном id — по названию.
// Если в ответе нет сведений о приборах вовсе, ответ возвращается как есть.
func FilterEquipment(r *Response, ref *EquipmentRef) *Response {
	if r == nil || ref == nil || (ref.ID == 0 && ref.Name == "") {
		return r
	}
	hasInfo := len(r.ByEquipment) > 0
	for _, v := range r.Values {
		if v.EquipmentName() != "" {
			hasInfo = true
			break
		}
	}
	if !hasInfo {
		return r
	}
	ids := r.EquipmentIDs()
	name := strings.TrimSpace(ref.Name)
	match := func(n string) bool {
		if id, ok := ids[n]; ok && ref.ID > 0 {
			return id == ref.ID
		}
		return name != "" && n == name
	}
	out := &Response{FilterParams: r.FilterParams, Values: []Value{}}
	for _, e := range r.ByEquipment {
		if (ref.ID > 0 && e.EquipmentID == ref.ID) || (ref.ID == 0 && strings.TrimSpace(e.Equipment) == name) {
			out.ByEquipment = append(out.ByEquipment, e)
		}
	}
	var nums []float64
	for _, v := range r.Values {
		if !match(v.EquipmentName()) {
			continue
		}
		out.Values = append(out.Values, v)
		if v.Value != nil {
			nums = append(nums, *v.Value)
		}
		switch strings.ToLower(strings.TrimSpace(v.NormStatus)) {
		case "normal":
			out.NormalCount++
		case "low":
			out.LowCount++
		case "high":
			out.HighCount++
		default:
			out.NoNormCount++
		}
	}
	out.Count = len(out.Values)
	if len(nums) > 0 {
		mn, mx, avg, med := describe(nums)
		out.MinValue, out.MaxValue, out.AvgValue, out.MedianValue = &mn, &mx, &avg, &med
	}
	return out
}
