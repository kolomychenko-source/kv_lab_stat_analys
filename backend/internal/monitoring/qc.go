package monitoring

import (
        "context"
        "errors"
        "fmt"
        "math"
        "sort"
        "strconv"
        "strings"
        "time"

        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

// QCWindowDays — окно ежедневной дозагрузки контроля: последние N дней (подхватывает поздно внесённые точки
// и изменение признака IsRemoved).
const QCWindowDays = 7

// QCRecentWindowDays — окно внутридневной дозагрузки контроля (вчера + сегодня, чтобы не терять стык суток).
const QCRecentWindowDays = 2

// QCInitialDays — сколько дней контроля загружается при добавлении теста в мониторинг.
const QCInitialDays = 30

// MaxQCPoints — предел числа точек в одном ответе API.
const MaxQCPoints = 20000

// QCCodeAll — специальный код теста в get_lis_qc_data: возвращает точки контроля сразу по всем тестам за один запрос.
const QCCodeAll = "ALL"

// QCSource — источник данных контроля (метод get_lis_qc_data); реализуется ClientAdapter.
type QCSource interface {
        FetchQC(ctx context.Context, testCode string, from, to time.Time) ([]lis.QCPoint, error)
}

// FetchQC — get_lis_qc_data через *lis.Client с методом из настройки lis_qc_method.
func (a ClientAdapter) FetchQC(ctx context.Context, testCode string, from, to time.Time) ([]lis.QCPoint, error) {
        return a.C.FetchQC(ctx, a.QCMethod, testCode, from, to)
}

// QCPoint — сохранённая точка контроля.
type QCPoint struct {
        lis.QCPoint
        MeasureDay string `json:"measureDay"`
        // Причина исключения точки (указывается в нашей системе; nil — не указана).
        RemoveReason   *string    `json:"removeReason"`
        RemoveComment  string     `json:"removeComment,omitempty"`
        RemoveReasonAt *time.Time `json:"removeReasonAt,omitempty"`
        RemoveReasonBy *string    `json:"removeReasonBy,omitempty"`
}

// QCRemoveReasons — допустимые коды причин исключения точки контроля.
var QCRemoveReasons = map[string]bool{
        "operator_error":   true, // ошибка оператора (не тот уровень/материал, неверная постановка)
        "material_problem": true, // контрольный материал: просрочен, неправильно хранился/восстановлен
        "sample_problem":   true, // пузырь, сгусток, недостаточный объём
        "instrument_error": true, // сбой/флаг прибора
        "reagent_problem":  true, // реагент: закончился, просрочен, нестабилен
        "calibration":      true, // требовалась (или проведена) калибровка
        "repeat":           true, // повторное измерение — точка заменена повтором
        "test_entry":       true, // тестовое/ошибочное внесение
        "other":            true, // другое (обязателен комментарий)
}

// QCCollectResult — итог загрузки контроля.
type QCCollectResult struct {
        Tests  int      `json:"tests"`
        Points int      `json:"points"`
        Errors []string `json:"errors,omitempty"`
}

// QCTest — тест раздела «Контроль качества» (только тесты из мониторинга).
type QCTest struct {
        TestCode    string  `json:"testCode"`
        Name        string  `json:"name"`
        ConfigIDs   []int   `json:"configIds"`
        GroupID     *int    `json:"groupId"`
        Points      int     `json:"points"`
        LastMeasure *string `json:"lastMeasure"`
        // QCAliases — коды тестов, контроль которых применяется к этому тесту (из конфигураций мониторинга).
        QCAliases []string `json:"qcAliases"`
}

// QCSummaryRow — сводка прибор × уровень за период (исключённые точки в расчёт не входят).
type QCSummaryRow struct {
        EquipmentID   int64    `json:"equipmentId"`
        EquipmentName string   `json:"equipmentName"`
        LevelRank     int      `json:"levelRank"`
        N             int      `json:"n"`
        RemovedN      int      `json:"removedN"`
        Mean          *float64 `json:"mean"`
        SD            *float64 `json:"sd"`
        CV            *float64 `json:"cv"`
        TargetMean    *float64 `json:"targetMean"`
        TargetSD      *float64 `json:"targetSd"`
        BiasPct       *float64 `json:"biasPct"` // (mean − targetMean) / targetMean × 100 по последней цели
        MeanZ         *float64 `json:"meanZ"`   // средний z = (x − TargetMean) / TargetSD
        LastMeasure   *string  `json:"lastMeasure"`
        SeriesIDs     []int64  `json:"seriesIds"`
}

func (s *Service) qcSource(ctx context.Context) (QCSource, error) {
        cli, err := s.lisClient(ctx)
        if err != nil {
                return nil, err
        }
        src, ok := cli.(QCSource)
        if !ok {
                return nil, errors.New("qc_not_supported")
        }
        return src, nil
}

// MonitoredTestCodes — коды тестов из конфигураций мониторинга (onlyActive — только активные).
func (s *Service) MonitoredTestCodes(ctx context.Context, onlyActive bool) ([]string, error) {
        cfgs, err := s.store.ListConfigs(ctx, onlyActive)
        if err != nil {
                return nil, err
        }
        seen := map[string]bool{}
        out := []string{}
        for _, c := range cfgs {
                code := strings.TrimSpace(c.TestCode)
                if code != "" && !seen[strings.ToLower(code)] {
                        seen[strings.ToLower(code)] = true
                        out = append(out, code)
                }
        }
        sort.Strings(out)
        return out, nil
}

// QCCodes — коды, данные контроля которых относятся к тесту: сам тест и алиасы из всех его конфигураций.
func (s *Service) QCCodes(ctx context.Context, code string) ([]string, error) {
        code = strings.TrimSpace(code)
        cfgs, err := s.store.ListConfigs(ctx, false)
        if err != nil {
                return nil, err
        }
        out := []string{code}
        for _, c := range cfgs {
                if !strings.EqualFold(strings.TrimSpace(c.TestCode), code) {
                        continue
                }
                for _, a := range c.QCAliases {
                        if !containsFold(out, a) {
                                out = append(out, a)
                        }
                }
        }
        return out, nil
}

// QCCollectCodes — коды для загрузки контроля: тесты мониторинга и их алиасы контроля.
func (s *Service) QCCollectCodes(ctx context.Context, onlyActive bool) ([]string, error) {
        cfgs, err := s.store.ListConfigs(ctx, onlyActive)
        if err != nil {
                return nil, err
        }
        out := []string{}
        for _, c := range cfgs {
                for _, code := range append([]string{c.TestCode}, c.QCAliases...) {
                        if code = strings.TrimSpace(code); code != "" && !containsFold(out, code) {
                                out = append(out, code)
                        }
                }
        }
        sort.Strings(out)
        return out, nil
}

// IsMonitoredTest — есть ли тест в мониторинге (раздел «Контроль качества» показывает только такие тесты).
func (s *Service) IsMonitoredTest(ctx context.Context, code string) (bool, error) {
        codes, err := s.MonitoredTestCodes(ctx, false)
        if err != nil {
                return false, err
        }
        for _, c := range codes {
                if strings.EqualFold(c, strings.TrimSpace(code)) {
                        return true, nil
                }
        }
        return false, nil
}

// CollectQC загружает точки контроля по тестам за период [from; to] (даты без времени) и сохраняет их (UPSERT).
// Ошибка одного теста не прерывает остальные.
func (s *Service) CollectQC(ctx context.Context, codes []string, from, to time.Time) (QCCollectResult, error) {
        res := QCCollectResult{}
        if to.Before(from) {
                return res, errors.New("bad_period")
        }
        if int(to.Sub(from).Hours()/24)+1 > MaxRunDays {
                return res, errors.New("period_too_long")
        }
        src, err := s.qcSource(ctx)
        if err != nil {
                return res, err
        }
        var errs []error
        for _, code := range codes {
                start := time.Now()
                pts, err := src.FetchQC(ctx, code, from, to)
                ev := applog.QueryEvent{UserID: applog.UserFrom(ctx), Kind: "qc_fetch", TestCode: code, Duration: time.Since(start),
                        Success: err == nil, Rows: len(pts), Params: map[string]any{"dateFrom": from.Format("2006-01-02"), "dateTo": to.Format("2006-01-02")}}
                if err != nil {
                        ev.Error = err.Error()
                        applog.RecordQuery(ev)
                        applog.Error(Module, "ошибка загрузки контроля качества", "test", code, "error", err.Error())
                        errs = append(errs, fmt.Errorf("%s: %w", code, err))
                        res.Errors = append(res.Errors, code+": "+err.Error())
                        continue
                }
                applog.RecordQuery(ev)
                checkQCMethod(code, pts)
                n, err := s.store.UpsertQCPoints(ctx, code, pts, s.loc)
                if err != nil {
                        errs = append(errs, fmt.Errorf("%s: %w", code, err))
                        res.Errors = append(res.Errors, code+": "+err.Error())
                        continue
                }
                res.Tests++
                res.Points += n
        }
        return res, errors.Join(errs...)
}

// checkQCMethod сверяет QCMethod (предположительно число уровней) с числом различных LevelRank по прибору и серии;
// расхождение только пишется в журнал — логика на QCMethod не строится.
func checkQCMethod(code string, pts []lis.QCPoint) {
        type key struct{ eq, series int64 }
        levels := map[key]map[int]bool{}
        method := map[key]string{}
        for _, p := range pts {
                k := key{p.EquipmentID, p.SeriesID}
                if levels[k] == nil {
                        levels[k] = map[int]bool{}
                }
                levels[k][p.LevelRank] = true
                if p.QCMethod != "" {
                        method[k] = p.QCMethod
                }
        }
        for k, m := range method {
                n, err := strconv.Atoi(m)
                if err != nil || n == len(levels[k]) {
                        continue
                }
                applog.Warn(Module, "QCMethod не совпадает с числом уровней контроля в данных", "test", code,
                        "equipment", k.eq, "series", k.series, "qcMethod", m, "levels", len(levels[k]))
        }
}

// filterQCPointsByCodes отбирает точки, чей TestCode входит в codes (без учёта регистра), и группирует их по коду.
func filterQCPointsByCodes(pts []lis.QCPoint, codes []string) ([]lis.QCPoint, map[string][]lis.QCPoint) {
        allowed := make(map[string]bool, len(codes))
        for _, c := range codes {
                if k := strings.ToLower(strings.TrimSpace(c)); k != "" {
                        allowed[k] = true
                }
        }
        filtered := make([]lis.QCPoint, 0, len(pts))
        byCode := map[string][]lis.QCPoint{}
        for _, p := range pts {
                tc := strings.TrimSpace(p.TestCode)
                if tc == "" || !allowed[strings.ToLower(tc)] {
                        continue
                }
                filtered = append(filtered, p)
                byCode[tc] = append(byCode[tc], p)
        }
        return filtered, byCode
}

// CollectQCBatch загружает точки контроля сразу по всем тестам одним запросом (TestCode="ALL"),
// отфильтровывает только коды из codes (тесты мониторинга и их алиасы) и сохраняет их (UPSERT).
func (s *Service) CollectQCBatch(ctx context.Context, codes []string, from, to time.Time) (QCCollectResult, error) {
        res := QCCollectResult{}
        if len(codes) == 0 {
                return res, nil
        }
        if to.Before(from) {
                return res, errors.New("bad_period")
        }
        if int(to.Sub(from).Hours()/24)+1 > MaxRunDays {
                return res, errors.New("period_too_long")
        }
        src, err := s.qcSource(ctx)
        if err != nil {
                return res, err
        }
        start := time.Now()
        pts, err := src.FetchQC(ctx, QCCodeAll, from, to)
        ev := applog.QueryEvent{UserID: applog.UserFrom(ctx), Kind: "qc_fetch", TestCode: QCCodeAll, Duration: time.Since(start),
                Success: err == nil, Rows: len(pts), Params: map[string]any{"dateFrom": from.Format("2006-01-02"), "dateTo": to.Format("2006-01-02"), "monitoredCodes": len(codes)}}
        if err != nil {
                ev.Error = err.Error()
                applog.RecordQuery(ev)
                applog.Error(Module, "ошибка пакетной загрузки контроля качества (ALL)", "error", err.Error())
                res.Errors = append(res.Errors, QCCodeAll+": "+err.Error())
                return res, fmt.Errorf("%s: %w", QCCodeAll, err)
        }
        applog.RecordQuery(ev)
        filtered, byCode := filterQCPointsByCodes(pts, codes)
        for code, group := range byCode {
                checkQCMethod(code, group)
        }
        n, err := s.store.UpsertQCPoints(ctx, "", filtered, s.loc)
        if err != nil {
                res.Errors = append(res.Errors, QCCodeAll+": "+err.Error())
                return res, fmt.Errorf("%s: %w", QCCodeAll, err)
        }
        res.Tests = len(byCode)
        res.Points = n
        return res, nil
}

// CollectQCDaily — ежедневная дозагрузка контроля по активным тестам мониторинга за последние QCWindowDays дней
// (включая сегодня) одним запросом TestCode="ALL".
func (s *Service) CollectQCDaily(ctx context.Context) (QCCollectResult, error) {
        codes, err := s.QCCollectCodes(ctx, true)
        if err != nil || len(codes) == 0 {
                return QCCollectResult{}, err
        }
        to := s.Yesterday().AddDate(0, 0, 1)
        res, err := s.CollectQCBatch(ctx, codes, to.AddDate(0, 0, -QCWindowDays), to)
        applog.Info(Module, "загрузка контроля качества завершена", "monitored", len(codes), "matchedTests", res.Tests, "points", res.Points, "failed", len(res.Errors))
        return res, err
}

// CollectQCRecent — внутридневная дозагрузка контроля по активным тестам мониторинга за последние QCRecentWindowDays
// дней (вчера и сегодня) одним запросом TestCode="ALL": быстро обновляет дашборд и маркировку результатов пациентов.
func (s *Service) CollectQCRecent(ctx context.Context) (QCCollectResult, error) {
        codes, err := s.QCCollectCodes(ctx, true)
        if err != nil || len(codes) == 0 {
                return QCCollectResult{}, err
        }
        to := s.Yesterday().AddDate(0, 0, 1)
        from := to.AddDate(0, 0, -(QCRecentWindowDays - 1))
        res, err := s.CollectQCBatch(ctx, codes, from, to)
        applog.Info(Module, "внутридневная дозагрузка контроля качества завершена", "monitored", len(codes), "matchedTests", res.Tests, "points", res.Points, "failed", len(res.Errors))
        return res, err
}

// Summarize — сводка прибор × уровень по точкам (исключённые — только в счётчике removedN).
func SummarizeQC(pts []QCPoint) []QCSummaryRow {
        type key struct {
                eq  int64
                lvl int
        }
        idx := map[key]int{}
        rows := []QCSummaryRow{}
        vals := map[key][]float64{}
        zs := map[key][]float64{}
        seen := map[key]map[int64]bool{}
        for _, p := range pts {
                k := key{p.EquipmentID, p.LevelRank}
                i, ok := idx[k]
                if !ok {
                        i = len(rows)
                        idx[k] = i
                        rows = append(rows, QCSummaryRow{EquipmentID: p.EquipmentID, EquipmentName: p.EquipmentName, LevelRank: p.LevelRank, SeriesIDs: []int64{}})
                        seen[k] = map[int64]bool{}
                }
                r := &rows[i]
                if p.SeriesID != 0 && !seen[k][p.SeriesID] {
                        seen[k][p.SeriesID] = true
                        r.SeriesIDs = append(r.SeriesIDs, p.SeriesID)
                }
                if p.Removed {
                        r.RemovedN++
                        continue
                }
                vals[k] = append(vals[k], p.Value)
                // точки отсортированы по времени: последняя цель — актуальная
                if p.TargetMean != nil {
                        r.TargetMean = p.TargetMean
                }
                if p.TargetSD != nil {
                        r.TargetSD = p.TargetSD
                }
                if p.TargetMean != nil && p.TargetSD != nil && *p.TargetSD > 0 {
                        zs[k] = append(zs[k], (p.Value-*p.TargetMean) / *p.TargetSD)
                }
                d := p.MeasureDay
                r.LastMeasure = &d
        }
        for k, i := range idx {
                r := &rows[i]
                v := vals[k]
                r.N = len(v)
                if r.N == 0 {
                        continue
                }
                m, sd := meanSD(v)
                r.Mean = &m
                if r.N > 1 {
                        r.SD = &sd
                        if m != 0 {
                                cv := sd / math.Abs(m) * 100
                                r.CV = &cv
                        }
                }
                if r.TargetMean != nil && *r.TargetMean != 0 {
                        b := (m - *r.TargetMean) / *r.TargetMean * 100
                        r.BiasPct = &b
                }
                if len(zs[k]) > 0 {
                        mz, _ := meanSD(zs[k])
                        r.MeanZ = &mz
                }
        }
        sort.Slice(rows, func(a, b int) bool {
                if rows[a].EquipmentName != rows[b].EquipmentName {
                        return rows[a].EquipmentName < rows[b].EquipmentName
                }
                if rows[a].EquipmentID != rows[b].EquipmentID {
                        return rows[a].EquipmentID < rows[b].EquipmentID
                }
                return rows[a].LevelRank < rows[b].LevelRank
        })
        return rows
}

func meanSD(v []float64) (float64, float64) {
        if len(v) == 0 {
                return 0, 0
        }
        var s float64
        for _, x := range v {
                s += x
        }
        m := s / float64(len(v))
        if len(v) < 2 {
                return m, 0
        }
        var ss float64
        for _, x := range v {
                ss += (x - m) * (x - m)
        }
        return m, math.Sqrt(ss / float64(len(v)-1))
}
