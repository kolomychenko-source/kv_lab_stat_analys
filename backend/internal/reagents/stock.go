package reagents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
}

// StockConfigFrom читает настройки из карты system_settings.
func StockConfigFrom(m map[string]string) StockConfig {
	return StockConfig{
		Enabled: strings.EqualFold(strings.TrimSpace(m["reagent_stock_check_enabled"]), "true"),
		URL:     strings.TrimSpace(m["reagent_stock_check_url"]),
		Token:   strings.TrimSpace(m["reagent_stock_check_token"]),
	}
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

// stockResponse — ожидаемый ответ складской системы.
type stockResponse struct {
	Available *bool           `json:"available"`
	Quantity  float64         `json:"quantity"`
	Packages  json.RawMessage `json:"packages"`
}

// CheckStock запрашивает GET {url}?lot=&article=&reagentName=&equipmentId= с заголовком
// Authorization: Bearer <token> и ожидает {"available":bool,"quantity":number,"packages":[...]}.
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
	v.Set("lot", q.Lot)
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
	var sr stockResponse
	if err := json.Unmarshal(body, &sr); err != nil || sr.Available == nil {
		return errors.New("stock_bad_response")
	}
	res.Available = *sr.Available
	res.Quantity = sr.Quantity
	if len(sr.Packages) > 0 && string(sr.Packages) != "null" {
		res.Packages = sr.Packages
	}
	return nil
}
