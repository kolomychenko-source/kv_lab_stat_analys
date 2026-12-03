package monitoring

import (
	"reflect"
	"testing"
)

func sfp(v float64) *float64 { return &v }

func TestSeverity(t *testing.T) {
	mu, sd := sfp(100), sfp(2)
	cases := []struct {
		typ       string
		value     *float64
		escalated bool
		want      string
	}{
		{AlertCUSUMPos, sfp(6), false, SeverityCritical},
		{AlertCUSUMNeg, nil, false, SeverityCritical},
		{AlertEWMAHigh, sfp(105), false, SeverityWarning},    // 2.5σ
		{AlertEWMAHigh, sfp(106.5), false, SeverityCritical}, // 3.25σ
		{AlertEWMALow, sfp(93), false, SeverityCritical},
		{AlertEWMALow, sfp(95), true, SeverityCritical}, // эскалация при CUSUM−
		{AlertEWMALow, nil, false, SeverityWarning},
		{AlertTrendUp, sfp(101), false, SeverityWarning},
		{AlertTrendDown, sfp(99), false, SeverityWarning},
		{AlertLowN, sfp(3), false, SeverityInfo},
	}
	for _, c := range cases {
		if got := Severity(c.typ, c.value, mu, sd, c.escalated); got != c.want {
			t.Errorf("%s value=%v esc=%v: %s, want %s", c.typ, c.value, c.escalated, got, c.want)
		}
	}
	if got := Severity(AlertEWMAHigh, sfp(200), nil, nil, false); got != SeverityWarning {
		t.Errorf("без базовой линии: %s", got)
	}
}

func TestApplySeverityEscalation(t *testing.T) {
	al := []Alert{{AlertType: AlertCUSUMPos}, {AlertType: AlertEWMAHigh, Value: sfp(104)}, {AlertType: AlertEWMALow, Value: sfp(96)}}
	ApplySeverity(al, sfp(100), sfp(2))
	got := []string{al[0].Severity, al[1].Severity, al[2].Severity}
	want := []string{SeverityCritical, SeverityCritical, SeverityWarning}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
}

func TestParseSeveritiesAndTypes(t *testing.T) {
	if _, err := ParseSeverities("critical,bogus"); err == nil {
		t.Fatal("ожидалась ошибка")
	}
	s, err := ParseSeverities(" Critical , info ")
	if err != nil || !reflect.DeepEqual(s, []string{"critical", "info"}) {
		t.Fatalf("%v %v", s, err)
	}
	if s, _ := ParseSeverities(""); len(s) != 0 {
		t.Fatal("пусто — без фильтра")
	}
	if got := alertTypesFor([]string{SeverityInfo}); !reflect.DeepEqual(got, []string{AlertLowN}) {
		t.Fatal(got)
	}
	if got := alertTypesFor([]string{SeverityCritical}); len(got) != 4 {
		t.Fatal(got)
	}
	if SeverityRank(SeverityCritical) >= SeverityRank(SeverityWarning) || SeverityRank(SeverityWarning) >= SeverityRank(SeverityInfo) {
		t.Fatal("порядок уровней")
	}
}
