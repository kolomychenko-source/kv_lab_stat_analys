package reagents

import (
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

// StockTimeout — таймаут запроса к складской системе.
const StockTimeout = 5 * time.Second

// StockConfig — настройки проверки склада (reagent_stock_check_*).
type StockConfig struct {
	Enabled bool
	URL     string
	Token   string
	Mapping FieldMapping
}

// FieldMapping — настраиваемый формат запроса и ответа складской системы (reagent_stock_check_*).
// Пустой маппинг — прежний формат: ?lot=... и ответ {"available":bool,"quantity":number,"packages":[...]}.
type FieldMapping struct {
	ExtraParams    string // дополнительные query-параметры, напр. "method=get_wh_product_cart_info"
	LotParam       string // имя параметра с номером лота, напр. "barcode"; пусто — "lot"
	QuantityField  string // путь к количеству: "quantity_location[].quantity" (сумма по массиву) или "quantity"
	AvailableField string // путь к доступности (bool или число > 0); пусто — quantity > 0
}

// IsEmpty — маппинг не настроен (прежний формат ответа).
func (f FieldMapping) IsEmpty() bool {
	return f.ExtraParams == "" && f.LotParam == "" && f.QuantityField == "" && f.AvailableField == ""
}

// StockConfigFrom читает настройки из карты system_settings.
func StockConfigFrom(m map[string]string) StockConfig {
	c := StockConfig{
		Enabled: strings.EqualFold(strings.TrimSpace(m["reagent_stock_check_enabled"]), "true"),
		URL:     strings.TrimSpace(m["reagent_stock_check_url"]),
		Token:   strings.TrimSpace(m["reagent_stock_check_token"]),
	}
	c.Mapping = FieldMapping{
		ExtraParams:    strings.TrimSpace(m["reagent_stock_check_extra_params"]),
		LotParam:       strings.TrimSpace(m["reagent_stock_check_lot_param"]),
		QuantityField:  strings.TrimSpace(m["reagent_stock_check_field_quantity"]),
		AvailableField: strings.TrimSpace(m["reagent_stock_check_field_available"]),
	}
	return c
}

// StockQuery — что ищем на складе: остатки предыдущего лота реагента.
type StockQuery struct {
	Lot         string
	Article     string
	ReagentName string
	EquipmentID int64
}

// StockResult — результат проверки склада (сохраняется в reagent_lots.stock_check).
type StockResult struct {
	Status    string          `json:"status"` // ok | error | disabled
	Lot       string          `json:"lot,omitempty"`
	Available bool            `json:"available"`
	Quantity  float64         `json:"quantity"`
	Packages  json.RawMessage `json:"packages,omitempty"`
	Error     string          `json:"error,omitempty"`
	CheckedAt time.Time       `json:"checkedAt"`
}

// CheckStock запрашивает GET {url}?{extraParams}&{lotParam|lot}=&article=&reagentName=&equipmentId= с заголовком
// Authorization: Bearer <token>. Без маппинга ожидает {"available":bool,"quantity":number,"packages":[...]};
// с маппингом количество и доступность берутся по путям FieldMapping.
// Ошибки не прерывают регистрацию: возвращается Status="error".
func CheckStock(ctx context.Context, c StockConfig, q StockQuery, client *http.Client) StockResult {
	res := StockResult{Lot: q.Lot, CheckedAt: time.Now().UTC()}
	if !c.Enabled || c.URL == "" {
		res.Status = "disabled"
		return res
	}
	if err := doStock(ctx, c, q, client, &res); err != nil {
		res.Status = "error"
		res.Error = err.Error()
		return res
	}
	res.Status = "ok"
	return res
}

func doStock(ctx context.Context, c StockConfig, q StockQuery, client *http.Client, res *StockResult) error {
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("stock_bad_url")
	}
	v := u.Query()
	if p := c.Mapping.ExtraParams; p != "" {
		extra, err := url.ParseQuery(strings.TrimPrefix(p, "?"))
		if err != nil {
			return errors.New("stock_bad_extra_params")
		}
		for k, vals := range extra {
			for i, x := range vals {
				if i == 0 {
					v.Set(k, x)
				} else {
					v.Add(k, x)
				}
			}
		}
	}
	lotParam := c.Mapping.LotParam
	if lotParam == "" {
		lotParam = "lot"
	}
	v.Set(lotParam, q.Lot)
	if q.Article != "" {
		v.Set("article", q.Article)
	}
	if q.ReagentName != "" {
		v.Set("reagentName", q.ReagentName)
	}
	if q.EquipmentID > 0 {
		v.Set("equipmentId", fmt.Sprint(q.EquipmentID))
	}
	u.RawQuery = v.Encode()
	ctx, cancel := context.WithTimeout(ctx, StockTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return errors.New("stock_bad_url")
	}
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if client == nil {
		client = &http.Client{Timeout: StockTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("stock_unavailable: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("stock_unauthorized: HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("stock_http_error: HTTP %d", resp.StatusCode)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil || raw == nil {
		return errors.New("stock_bad_response")
	}
	m := c.Mapping
	if m.QuantityField == "" && m.AvailableField == "" {
		// прежний формат: поле available обязательно
		if _, ok := raw["available"].(bool); !ok {
			return errors.New("stock_bad_response")
		}
	}
	qty, ok := extractQuantity(raw, m.QuantityField)
	if !ok && m.QuantityField != "" {
		return errors.New("stock_bad_response")
	}
	res.Quantity = qty
	res.Available = extractAvailable(raw, m, qty)
	if p, ok := raw["packages"]; ok && p != nil {
		if b, err := json.Marshal(p); err == nil {
			res.Packages = b
		}
	}
	return nil
}

// toNumber — число из JSON (number, строка с числом или bool).
func toNumber(x any) (float64, bool) {
	switch n := x.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(n, ",", ".")), 64)
		return f, err == nil
	case bool:
		if n {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// lookupPath — значение по пути «a.b.c» во вложенных объектах.
func lookupPath(raw map[string]any, path string) (any, bool) {
	var cur any = raw
	for _, part := range strings.Split(path, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = obj[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// extractQuantity — количество по пути: «arr[].field» — сумма field по элементам массива arr; «a.b» — число;
// пустой путь — поле quantity (прежний формат). ok=false — путь задан, но значение не найдено.
func extractQuantity(raw map[string]any, field string) (float64, bool) {
	if field == "" {
		n, ok := toNumber(raw["quantity"])
		return n, ok
	}
	if i := strings.Index(field, "[]."); i >= 0 {
		arrV, ok := lookupPath(raw, field[:i])
		if !ok {
			return 0, false
		}
		arr, ok := arrV.([]any)
		if !ok {
			return 0, arrV == nil // null — пустой список
		}
		sum := 0.0
		for _, it := range arr {
			obj, ok := it.(map[string]any)
			if !ok {
				continue
			}
			if v, ok := lookupPath(obj, field[i+3:]); ok {
				if n, ok := toNumber(v); ok {
					sum += n
				}
			}
		}
		return sum, true
	}
	v, ok := lookupPath(raw, field)
	if !ok {
		return 0, false
	}
	return toNumber(v)
}

// extractAvailable — доступность: по пути AvailableField (bool или число > 0); без пути — поле available
// (прежний формат, если путь количества не задан), иначе quantity > 0.
func extractAvailable(raw map[string]any, m FieldMapping, qty float64) bool {
	if m.AvailableField == "" {
		if m.QuantityField == "" {
			if b, ok := raw["available"].(bool); ok {
				return b
			}
		}
		return qty > 0
	}
	v, ok := lookupPath(raw, m.AvailableField)
	if !ok {
		return qty > 0
	}
	if b, ok := v.(bool); ok {
		return b
	}
	n, ok := toNumber(v)
	return ok && n > 0
}
