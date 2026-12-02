package monitoring

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/db"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

// fakeLIS — заглушка ЛИС: значения за каждый день периода со сдвигом по дню (чтобы σ > 0).
type fakeLIS struct{ vals []float64 }

func (f fakeLIS) GetTestStatsBySexAge(_ context.Context, q lis.Query) (*lis.Response, error) {
	r := &lis.Response{}
	for d := q.DateFrom; !d.After(q.DateTo); d = d.AddDate(0, 0, 1) {
		for i, v := range f.vals {
			v := v + float64(d.Day()%3)*0.05
			r.Values = append(r.Values, lis.Value{Age: 30 + i%40, Sex: 1 + i%2, RequestDate: d.Format("2006-01-02") + "T10:00:00", Value: &v})
		}
	}
	return r, nil
}

// TestStoreIntegration — сквозная проверка на реальной БД (миграции, сбор, базовая линия, события).
// Запуск: MONITORING_TEST_DATABASE_URL=postgres://… go test ./internal/monitoring/ -run Integration
func TestStoreIntegration(t *testing.T) {
	url := os.Getenv("MONITORING_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("MONITORING_TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	if err := db.Migrate(url); err != nil {
		t.Fatalf("миграции: %v", err)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	vals := make([]float64, 40)
	for i := range vals {
		vals[i] = 5 + float64(i%7)*0.1
	}
	svc := New(pool, func(context.Context) (LISClient, error) { return fakeLIS{vals: vals}, nil }, time.UTC)
	st := svc.Store()

	in := ConfigInput{TestCode: "IT-TEST", Sex: "both"}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateConfig(ctx, in, nil)
	if err != nil {
		t.Fatalf("CreateConfig: %v", err)
	}
	defer func() { _ = st.DeleteConfig(ctx, id) }()

	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 9)
	c, err := svc.RecalcBaseline(ctx, id, from, to)
	if err != nil {
		t.Fatalf("RecalcBaseline: %v", err)
	}
	if !c.HasBaseline() {
		t.Fatalf("базовая линия не установлена: %+v", c)
	}
	n, err := svc.CollectRange(ctx, *c, from, to)
	if err != nil || n != 10 {
		t.Fatalf("CollectRange: n=%d err=%v", n, err)
	}
	// повторный сбор за ту же дату перезаписывает точку (уникальный индекс)
	if err := svc.CollectForDate(ctx, *c, to); err != nil {
		t.Fatalf("CollectForDate повтор: %v", err)
	}
	z := int64(0)
	// sex=both: серии считаются раздельно для M и F
	list, err := st.ListStats(ctx, StatFilter{ConfigID: id, AgeRangeID: &z, Sex: SexMale})
	if err != nil || len(list) != 10 {
		t.Fatalf("ListStats M: len=%d err=%v", len(list), err)
	}
	if lf, err := st.ListStats(ctx, StatFilter{ConfigID: id, AgeRangeID: &z, Sex: SexFemale}); err != nil || len(lf) != 10 {
		t.Fatalf("ListStats F: len=%d err=%v", len(lf), err)
	}
	if lb, _ := st.ListStats(ctx, StatFilter{ConfigID: id, Sex: SexBoth}); len(lb) != 0 {
		t.Fatalf("строки sex=both не должны создаваться: %d", len(lb))
	}
	raw, err := st.ListRawValues(ctx, id, to.Format("2006-01-02"), to.Format("2006-01-02"), "", nil)
	if err != nil || len(raw) != 80 {
		t.Fatalf("ListRawValues: len=%d err=%v", len(raw), err)
	}
	gid, err := st.CreateGroup(ctx, GroupInput{Name: "IT-группа", SortOrder: new(int)}, nil)
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if err := st.DeleteGroup(ctx, gid); err != nil {
		t.Fatalf("DeleteGroup: %v", err)
	}
	if list[0].N != 40 || list[0].EWMA == nil {
		t.Fatalf("точка: %+v", list[0])
	}

	eq := int64(15)
	ev := EventInput{TestCode: "IT-TEST", EquipmentID: &eq, EventType: "calibration", EventDate: "2026-11-05",
		ExternalSystem: "lis", ExternalID: "cal-1", Source: "external"}
	if err := ev.Normalize(time.UTC); err != nil {
		t.Fatal(err)
	}
	eid, created, err := st.CreateEvent(ctx, ev, nil)
	if err != nil || !created {
		t.Fatalf("CreateEvent: created=%v err=%v", created, err)
	}
	defer func() { _ = st.DeleteEvent(ctx, eid) }()
	ev.Description = "повтор"
	eid2, created2, err := st.CreateEvent(ctx, ev, nil)
	if err != nil || created2 || eid2 != eid {
		t.Fatalf("идемпотентность: id=%d/%d created=%v err=%v", eid, eid2, created2, err)
	}
	evs, err := st.ListEvents(ctx, EventFilter{ConfigID: id})
	if err != nil {
		t.Fatal(err)
	}
	var ext, sys bool
	for _, e := range evs {
		ext = ext || e.ID == eid
		sys = sys || e.EventType == EventBaselineReset
	}
	if !ext || !sys {
		t.Fatalf("события конфигурации: внешнее=%v системное=%v (%d шт.)", ext, sys, len(evs))
	}
}
