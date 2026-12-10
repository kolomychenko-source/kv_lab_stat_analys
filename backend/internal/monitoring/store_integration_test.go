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
	br, err := svc.RecalcBaseline(ctx, id, from, to)
	if err != nil {
		t.Fatalf("RecalcBaseline: %v", err)
	}
	if br.Saved != 2 { // M и F, сводно (приборы в заглушке не указаны)
		t.Fatalf("базовые линии не установлены: %+v", br)
	}
	c, err := st.GetConfig(ctx, id)
	if err != nil {
		t.Fatal(err)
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
	if bls, err := st.Baselines(ctx, id); err != nil || len(bls) != 2 {
		t.Fatalf("Baselines: %d %v", len(bls), err)
	}
	if ser, err := st.ListSeries(ctx, id); err != nil || len(ser) == 0 || ser[0].Baseline == nil {
		t.Fatalf("ListSeries: %+v %v", ser, err)
	}
	raw, err := st.ListRawValues(ctx, id, to.Format("2006-01-02"), to.Format("2006-01-02"), "", nil, nil)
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

// fakeEquipLIS — два прибора: A (id 101) без сдвига, B (id 102) со сдвигом +20% после shiftFrom.
type fakeEquipLIS struct{ shiftFrom time.Time }

func (f fakeEquipLIS) GetTestStatsBySexAge(_ context.Context, q lis.Query) (*lis.Response, error) {
	r := &lis.Response{ByEquipment: []lis.EquipmentStats{{EquipmentID: 101, Equipment: "A"}, {EquipmentID: 102, Equipment: "B"}}}
	a, b := "A", "B"
	for d := q.DateFrom; !d.After(q.DateTo); d = d.AddDate(0, 0, 1) {
		for i := 0; i < 30; i++ {
			va := 5 + float64(i%7)*0.1 + float64(d.Day()%3)*0.05
			vb := va
			if !d.Before(f.shiftFrom) {
				vb *= 1.2
			}
			ds := d.Format("2006-01-02") + "T10:00:00"
			r.Values = append(r.Values, lis.Value{Age: 40, Sex: q.Sex, RequestDate: ds, Value: &va, Equipment: &a},
				lis.Value{Age: 40, Sex: q.Sex, RequestDate: ds, Value: &vb, Equipment: &b})
		}
	}
	return r, nil
}

// TestEquipmentSeriesIntegration — «все анализаторы»: серии по приборам, тревоги только у сдвинутого прибора,
// сводная строка справочная, пересчёт цепочки после новой базовой линии.
func TestEquipmentSeriesIntegration(t *testing.T) {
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
	base := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	shift := base.AddDate(0, 0, 15)
	svc := New(pool, func(context.Context) (LISClient, error) { return fakeEquipLIS{shiftFrom: shift}, nil }, time.UTC)
	st := svc.Store()
	in := ConfigInput{TestCode: "IT-EQ", Sex: "M"}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateConfig(ctx, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.DeleteConfig(ctx, id) }()
	c, _ := st.GetConfig(ctx, id)
	// Сначала сбор (без базовой линии), затем базовая линия — тревоги появляются пересчётом из сохранённого.
	if _, err := svc.CollectRange(ctx, *c, base, base.AddDate(0, 0, 24)); err != nil {
		t.Fatal(err)
	}
	br, err := svc.RecalcBaseline(ctx, id, base, base.AddDate(0, 0, 9))
	if err != nil {
		t.Fatal(err)
	}
	// базовые линии: 3 серии (A, B, сводно) × (все возрасты + группа, куда попадает возраст 40) = 6, по 15 точек после периода;
	// серии статистики: 3 × (все возрасты + 6 активных групп справочника)
	if br.Saved != 6 || br.Recomputed != 90 {
		t.Fatalf("базовые линии: saved=%d recomputed=%d %+v", br.Saved, br.Recomputed, br.Series)
	}
	ser, err := st.ListSeries(ctx, id)
	if err != nil || len(ser) != 3*(1+6) || ser[0].EquipmentName != "A" || ser[len(ser)-1].EquipmentID != nil || ser[0].Baseline == nil {
		t.Fatalf("серии: %+v %v", ser, err)
	}
	zero, a, b := int64(0), int64(101), int64(102)
	alerts := func(eq *int64) []Alert {
		l, err := st.ListAlerts(ctx, AlertFilter{ConfigID: id, EquipmentID: eq})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := alerts(&zero); len(l) != 0 {
		t.Fatalf("сводная строка не должна давать тревог: %+v", l)
	}
	if l := alerts(&a); len(l) != 0 {
		t.Fatalf("прибор A без сдвига: %+v", l)
	}
	lb := alerts(&b)
	if len(lb) == 0 || lb[0].Severity != SeverityCritical || lb[0].EquipmentName != "B" {
		t.Fatalf("прибор B: %+v", lb)
	}
	stats, err := st.ListStats(ctx, StatFilter{ConfigID: id, EquipmentID: &b, AgeRangeID: &zero})
	if err != nil || len(stats) != 25 {
		t.Fatalf("статистика B: %d %v", len(stats), err)
	}
	raw, err := st.ListRawValues(ctx, id, "", "", "", nil, &a)
	if err != nil || len(raw) != 25*30 || raw[0].EquipmentName != "A" {
		t.Fatalf("сырые A: %d %v", len(raw), err)
	}
	// Прибор пропал из выгрузки — точка n = 0 и тревога «мало данных» по нему.
	svc.newLIS = func(context.Context) (LISClient, error) { return fakeLIS{}, nil }
	day := base.AddDate(0, 0, 25)
	if err := svc.CollectForDate(ctx, *c, day); err != nil {
		t.Fatal(err)
	}
	ds := day.Format("2006-01-02")
	if l, _ := st.ListStats(ctx, StatFilter{ConfigID: id, EquipmentID: &a, AgeRangeID: &zero, From: ds, To: ds}); len(l) != 1 || l[0].N != 0 {
		t.Fatalf("пустая точка прибора A: %+v", l)
	}
}

// TestGroupTreeIntegration — перенос конфигурации между группами и порядок групп (дерево на /monitoring).
func TestGroupTreeIntegration(t *testing.T) {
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
	st := New(pool, nil, time.UTC).Store()

	in := ConfigInput{TestCode: "IT-TREE", Sex: "M"}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	cid, err := st.CreateConfig(ctx, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.DeleteConfig(ctx, cid) }()
	var gids []int
	for _, n := range []string{"IT-дерево-A", "IT-дерево-B", "IT-дерево-C"} {
		g, err := st.CreateGroup(ctx, GroupInput{Name: n, SortOrder: new(int)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		gids = append(gids, g)
		defer func(id int) { _ = st.DeleteGroup(ctx, id) }(g)
	}

	if err := st.SetConfigGroup(ctx, cid, &gids[1]); err != nil {
		t.Fatalf("SetConfigGroup: %v", err)
	}
	if c, _ := st.GetConfig(ctx, cid); c.GroupID == nil || *c.GroupID != gids[1] {
		t.Fatalf("группа не назначена: %+v", c.GroupID)
	}
	bad := 999999
	if err := st.SetConfigGroup(ctx, cid, &bad); err != ErrNotFound {
		t.Fatalf("несуществующая группа: ждали ErrNotFound, получили %v", err)
	}
	if err := st.SetConfigGroup(ctx, cid, nil); err != nil {
		t.Fatal(err)
	}
	if c, _ := st.GetConfig(ctx, cid); c.GroupID != nil {
		t.Fatalf("ждали «без группы», получили %v", *c.GroupID)
	}

	order := []int{gids[2], gids[0], gids[1]}
	if err := st.ReorderGroups(ctx, order); err != nil {
		t.Fatalf("ReorderGroups: %v", err)
	}
	list, err := st.ListGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []int
	for _, g := range list {
		for _, id := range gids {
			if g.ID == id {
				got = append(got, id)
			}
		}
	}
	for i := range order {
		if got[i] != order[i] {
			t.Fatalf("порядок групп %v, ждали %v", got, order)
		}
	}
	if err := st.ReorderGroups(ctx, []int{gids[0], gids[0]}); err == nil || err.Error() != "bad_group_order" {
		t.Fatalf("дубль id: ждали bad_group_order, получили %v", err)
	}
}

// TestRawSampleNoIntegration — номер пробы и единица сохраняются в monitoring_raw_values и читаются для дашборда.
func TestRawSampleNoIntegration(t *testing.T) {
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
	st := New(pool, nil, time.UTC).Store()
	in := ConfigInput{TestCode: "IT-SAMPLE", Sex: "M"}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateConfig(ctx, in, nil)
	if err != nil {
		t.Fatalf("CreateConfig: %v", err)
	}
	defer func() { _ = st.DeleteConfig(ctx, id) }()
	eq := int64(4242)
	done := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	sn, un, ad := "S-001", "ммоль/л", "2026-12-01T09:10:00.123"
	vals := []RawValue{
		{Age: 40, Value: 5.1, EquipmentID: &eq, EquipmentName: "IT-EQ", DoneAt: &done, SampleNo: &sn, Unit: &un, ActivationDate: &ad},
		{Age: 41, Value: 5.2, EquipmentID: &eq, EquipmentName: "IT-EQ", DoneAt: &done},
	}
	if err := st.UpsertRawValues(ctx, id, "2026-12-01", "M", vals); err != nil {
		t.Fatalf("UpsertRawValues: %v", err)
	}
	got, _, err := st.ListDoneValues(ctx, []int{id}, done.Add(-time.Hour), done.Add(time.Hour), "2026-12-01")
	if err != nil || len(got) != 2 {
		t.Fatalf("ListDoneValues: len=%d err=%v", len(got), err)
	}
	withNo := 0
	for _, v := range got {
		if v.SampleNo != nil {
			withNo++
			if *v.SampleNo != sn || v.Unit == nil || *v.Unit != un || v.Activation == nil || *v.Activation != ad {
				t.Fatalf("номер пробы/единица: %+v", v)
			}
		}
	}
	if withNo != 1 {
		t.Fatalf("ожидалось одно значение с номером пробы, получено %d", withNo)
	}
	raw, err := st.ListRawValues(ctx, id, "2026-12-01", "2026-12-01", "", nil, nil)
	if err != nil || len(raw) != 2 {
		t.Fatalf("ListRawValues: len=%d err=%v", len(raw), err)
	}
}
