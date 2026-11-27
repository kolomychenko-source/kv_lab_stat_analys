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
        "strings"
)

// DefaultTestsMethod — метод поиска тестов ЛИС по неполному коду или названию.
//
//      GET {lis_api_url}?method=get_lis_tests&Search=10-D
//      Authorization: Bearer <API_KEY>
const DefaultTestsMethod = "get_lis_tests"

// LisTest — тест из справочника ЛИС.
type LisTest struct {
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

// SearchTests ищет тесты ЛИС по неполному коду или названию.
func (c *Client) SearchTests(ctx context.Context, method, search string) ([]LisTest, error) {
        if c.APIKey == "" {
                return nil, errors.New("не задан API-ключ ЛИС (Администрирование → Настройки)")
        }
        if c.BaseURL == "" {
                return nil, errors.New("не задан адрес API ЛИС (настройка lis_api_url)")
        }
        if method == "" {
                method = DefaultTestsMethod
        }
        u, err := c.endpoint()
        if err != nil {
                return nil, err
        }
        v := url.Values{}
        v.Set("method", method)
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
        return ParseTests(body)
}

// ParseTests разбирает ответ get_lis_tests. Поддерживает текстовый префикс,
// обёртку [{"result":"<JSON-массив строкой>"}], а также простой массив тестов.
func ParseTests(body []byte) ([]LisTest, error) {
        body = bytes.TrimSpace(body)
        if i := bytes.IndexAny(body, "["); i > 0 {
                // Если до '[' есть '{' — это объект-обёртка, начинаем с него.
                if j := bytes.IndexByte(body, '{'); j >= 0 && j < i && !looksLikeText(body[:j]) {
                        body = body[j:]
                } else {
                        body = body[i:]
                }
        }
        if len(body) == 0 {
                return nil, errors.New("пустой ответ API ЛИС")
        }
        var probe any
        if err := json.Unmarshal(body, &probe); err != nil {
                return nil, fmt.Errorf("ответ API ЛИС не является JSON: %w", err)
        }
        items, err := flattenTests(probe, 0)
        if err != nil {
                return nil, err
        }
        b, _ := json.Marshal(items)
        var out []LisTest
        if err := json.Unmarshal(b, &out); err != nil {
                return nil, fmt.Errorf("неожиданный формат списка тестов ЛИС: %w", err)
        }
        res := make([]LisTest, 0, len(out))
        for _, t := range out {
                t.Code = strings.TrimSpace(t.Code)
                if t.Code == "" {
                        continue
                }
                res = append(res, t)
        }
        return res, nil
}

func looksLikeText(b []byte) bool { return len(bytes.TrimSpace(b)) > 0 }

func flattenTests(v any, depth int) ([]any, error) {
        if depth > 5 {
                return nil, errors.New("слишком глубокая вложенность ответа ЛИС")
        }
        switch t := v.(type) {
        case string:
                var inner any
                if err := json.Unmarshal([]byte(t), &inner); err != nil {
                        return nil, errors.New("неожиданный формат списка тестов ЛИС")
                }
                return flattenTests(inner, depth+1)
        case []any:
                out := []any{}
                for _, el := range t {
                        m, ok := el.(map[string]any)
                        if !ok {
                                continue
                        }
                        if _, has := m["code"]; has {
                                out = append(out, m)
                                continue
                        }
                        for _, k := range []string{"result", "data", "rows", "items"} {
                                if inner, ok := m[k]; ok {
                                        sub, err := flattenTests(inner, depth+1)
                                        if err != nil {
                                                return nil, err
                                        }
                                        out = append(out, sub...)
                                        break
                                }
                        }
                }
                return out, nil
        case map[string]any:
                if _, has := t["code"]; has {
                        return []any{t}, nil
                }
                for _, k := range []string{"result", "data", "rows", "items"} {
                        if inner, ok := t[k]; ok {
                                return flattenTests(inner, depth+1)
                        }
                }
                if msg, ok := t["error"]; ok {
                        return nil, fmt.Errorf("API ЛИС вернул ошибку: %v", msg)
                }
                return []any{}, nil
        }
        return nil, errors.New("неожиданный формат списка тестов ЛИС")
}
