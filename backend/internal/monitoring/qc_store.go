package monitoring

import (
        "context"
        "fmt"
        "strings"
        "time"

        "github.com/jackc/pgx/v5"

        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

// UpsertQCPoints сохраняет точки контроля теста (ключ — QCPointId). День измерения считается в часовом поясе loc.
// Код теста берётся из запроса, если ЛИС не вернула TestCode.
func (s *Store) UpsertQCPoints(ctx context.Context, code string, pts []lis.QCPoint, loc *time.Location) (int, error) {
        if len(pts) == 0 {
                return 0, nil
        }
        if loc == nil {
                loc = time.UTC
        }
        b := &pgx.Batch{}
        for _, p := range pts {
                tc := strings.TrimSpace(p.TestCode)
                if tc == "" {
                        tc = code
                }
                var testID *int64
                if p.TestID != 0 {
                        id := p.TestID
                        testID = &id
                }
                b.Queue(`INSERT INTO qc_points (point_id, series_id, series_name, series_start, series_end, series_active, point_index, level_rank,
                        qc_method, equipment_id, equipment_name, test_code, test_id, test_name, measure_date, measure_day, value,
                        target_mean, target_sd, target_cv, z_score, deviation_pct, removed)
                        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::date,$17,$18,$19,$20,$21,$22,$23)
                        ON CONFLICT (point_id) DO UPDATE SET series_id=EXCLUDED.series_id, series_name=EXCLUDED.series_name,
                        series_start=EXCLUDED.series_start, series_end=EXCLUDED.series_end,
                        series_active=COALESCE(EXCLUDED.series_active, qc_points.series_active),
                        point_index=EXCLUDED.point_index,
                        level_rank=EXCLUDED.level_rank, qc_method=EXCLUDED.qc_method, equipment_id=EXCLUDED.equipment_id,
                        equipment_name=EXCLUDED.equipment_name, test_code=EXCLUDED.test_code, test_id=EXCLUDED.test_id,
                        test_name=EXCLUDED.test_name, measure_date=EXCLUDED.measure_date, measure_day=EXCLUDED.measure_day,
                        value=EXCLUDED.value, target_mean=EXCLUDED.target_mean, target_sd=EXCLUDED.target_sd,
                        target_cv=EXCLUDED.target_cv, z_score=EXCLUDED.z_score, deviation_pct=EXCLUDED.deviation_pct,
                        removed=EXCLUDED.removed, updated_at=now()`,
                        p.PointID, p.SeriesID, p.SeriesName, p.SeriesStart, p.SeriesEnd, p.SeriesActive, p.PointIndex, p.LevelRank,
                        p.QCMethod, p.EquipmentID, p.EquipmentName, tc, testID, p.TestName, p.MeasureDate,
                        p.MeasureDate.In(loc).Format("2006-01-02"), p.Value, p.TargetMean, p.TargetSD, p.TargetCV, p.ZScore,
                        p.DeviationPct, p.Removed)
        }
        br := s.db.SendBatch(ctx, b)
        defer br.Close()
        for range pts {
                if _, err := br.Exec(); err != nil {
                        return 0, err
                }
        }
        return len(pts), nil
}

// QCFilter — выборка точек контроля.
type QCFilter struct {
        TestCode string
        // TestCodes — коды, точки которых выбираются (тест и его алиасы контроля); пусто — только TestCode.
        TestCodes   []string
        From, To    string // YYYY-MM-DD (день измерения), включительно
        EquipmentID *int64
        LevelRank   *int
        Limit       int
}

// ListQCPoints — точки контроля по фильтру в хронологическом порядке (включая исключённые оператором);
// при превышении предела возвращаются самые свежие точки.
func (s *Store) ListQCPoints(ctx context.Context, f QCFilter) ([]QCPoint, error) {
        codes := []string{}
        for _, c := range append([]string{f.TestCode}, f.TestCodes...) {
                if c = strings.ToLower(strings.TrimSpace(c)); c != "" {
                        codes = append(codes, c)
                }
        }
        where := []string{"lower(test_code) = ANY($1)"}
        args := []any{codes}
        add := func(cond string, v any) {
                args = append(args, v)
                where = append(where, fmt.Sprintf(cond, len(args)))
        }
        if f.From != "" {
                add("measure_day >= $%d::date", f.From)
        }
        if f.To != "" {
                add("measure_day <= $%d::date", f.To)
        }
        if f.EquipmentID != nil {
                add("equipment_id = $%d", *f.EquipmentID)
        }
        if f.LevelRank != nil {
                add("level_rank = $%d", *f.LevelRank)
        }
        limit := f.Limit
        if limit <= 0 || limit > MaxQCPoints {
                limit = MaxQCPoints
        }
        rows, err := s.db.Query(ctx, `SELECT point_id, series_id, series_name, series_start, series_end, series_active, point_index, level_rank,
                qc_method, equipment_id, equipment_name, test_code, COALESCE(test_id, 0), test_name, measure_date,
                to_char(measure_day, 'YYYY-MM-DD'), value, target_mean, target_sd, target_cv, z_score, deviation_pct, removed,
                r.reason, COALESCE(r.comment, ''), r.updated_at, NULLIF(COALESCE(NULLIF(u.display_name, ''), u.username), '')
                FROM (SELECT * FROM qc_points WHERE `+strings.Join(where, " AND ")+
                fmt.Sprintf(` ORDER BY measure_date DESC, level_rank DESC, point_id DESC LIMIT %d) t
                LEFT JOIN qc_point_reasons r USING (point_id)
                LEFT JOIN users u ON u.id = r.updated_by
                ORDER BY measure_date, level_rank, point_id`, limit), args...)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        out := []QCPoint{}
        for rows.Next() {
                var p QCPoint
                if err := rows.Scan(&p.PointID, &p.SeriesID, &p.SeriesName, &p.SeriesStart, &p.SeriesEnd, &p.SeriesActive, &p.PointIndex, &p.LevelRank,
                        &p.QCMethod, &p.EquipmentID, &p.EquipmentName, &p.TestCode, &p.TestID, &p.TestName, &p.MeasureDate,
                        &p.MeasureDay, &p.Value, &p.TargetMean, &p.TargetSD, &p.TargetCV, &p.ZScore, &p.DeviationPct, &p.Removed,
                        &p.RemoveReason, &p.RemoveComment, &p.RemoveReasonAt, &p.RemoveReasonBy); err != nil {
                        return nil, err
                }
                p.MeasureDate = p.MeasureDate.UTC()
                out = append(out, p)
        }
        return out, rows.Err()
}

// QCTestStats — число точек и последний день измерения по кодам тестов (ключ — код в нижнем регистре).
func (s *Store) QCTestStats(ctx context.Context) (map[string]struct {
        Points int
        Last   string
}, error) {
        rows, err := s.db.Query(ctx, `SELECT lower(test_code), count(*), to_char(max(measure_day), 'YYYY-MM-DD') FROM qc_points GROUP BY 1`)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        out := map[string]struct {
                Points int
                Last   string
        }{}
        for rows.Next() {
                var code, last string
                var n int
                if err := rows.Scan(&code, &n, &last); err != nil {
                        return nil, err
                }
                out[code] = struct {
                        Points int
                        Last   string
                }{n, last}
        }
        return out, rows.Err()
}

// QCTests — тесты мониторинга (только они показываются в разделе «Контроль качества») со сводкой загруженного контроля.
func (s *Service) QCTests(ctx context.Context) ([]QCTest, error) {
        cfgs, err := s.store.ListConfigs(ctx, false)
        if err != nil {
                return nil, err
        }
        st, err := s.store.QCTestStats(ctx)
        if err != nil {
                return nil, err
        }
        idx := map[string]int{}
        out := []QCTest{}
        for _, c := range cfgs {
                code := strings.TrimSpace(c.TestCode)
                if code == "" {
                        continue
                }
                k := strings.ToLower(code)
                i, ok := idx[k]
                if !ok {
                        i = len(out)
                        idx[k] = i
                        name := c.Name
                        if name == "" {
                                name = code
                        }
                        t := QCTest{TestCode: code, Name: name, ConfigIDs: []int{}, GroupID: c.GroupID, QCAliases: []string{}}
                        out = append(out, t)
                }
                out[i].ConfigIDs = append(out[i].ConfigIDs, c.ID)
                for _, a := range c.QCAliases {
                        if !containsFold(out[i].QCAliases, a) && !strings.EqualFold(a, code) {
                                out[i].QCAliases = append(out[i].QCAliases, a)
                        }
                }
        }
        for i := range out {
                for _, c := range append([]string{out[i].TestCode}, out[i].QCAliases...) {
                        v, ok := st[strings.ToLower(c)]
                        if !ok {
                                continue
                        }
                        out[i].Points += v.Points
                        if out[i].LastMeasure == nil || v.Last > *out[i].LastMeasure {
                                last := v.Last
                                out[i].LastMeasure = &last
                        }
                }
        }
        return out, nil
}

// SetQCPointReason сохраняет причину исключения точки контроля; пустой reason удаляет причину.
func (s *Store) SetQCPointReason(ctx context.Context, pointID int64, reason, comment string, by int64) error {
        var exists bool
        if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM qc_points WHERE point_id=$1)`, pointID).Scan(&exists); err != nil {
                return err
        }
        if !exists {
                return ErrNotFound
        }
        if reason == "" {
                _, err := s.db.Exec(ctx, `DELETE FROM qc_point_reasons WHERE point_id=$1`, pointID)
                return err
        }
        _, err := s.db.Exec(ctx, `INSERT INTO qc_point_reasons (point_id, reason, comment, updated_by) VALUES ($1,$2,$3,$4)
                ON CONFLICT (point_id) DO UPDATE SET reason=EXCLUDED.reason, comment=EXCLUDED.comment,
                updated_by=EXCLUDED.updated_by, updated_at=now()`, pointID, reason, comment, by)
        return err
}

// NormalizeQCReason проверяет причину исключения. Ошибка — машинный код.
func NormalizeQCReason(reason, comment string) (string, string, error) {
        reason, comment = strings.TrimSpace(reason), strings.TrimSpace(comment)
        if reason == "" {
                return "", "", nil
        }
        if !QCRemoveReasons[reason] {
                return "", "", fmt.Errorf("bad_reason")
        }
        if len([]rune(comment)) > 1000 {
                return "", "", fmt.Errorf("too_long")
        }
        if reason == "other" && comment == "" {
                return "", "", fmt.Errorf("comment_required")
        }
        return reason, comment, nil
}

func containsFold(a []string, s string) bool {
        for _, x := range a {
                if strings.EqualFold(x, s) {
                        return true
                }
        }
        return false
}
