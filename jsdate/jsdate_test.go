package jsdate

import (
	"math"
	"testing"
	"time"
)

// The expected values are what Bun (JavaScriptCore) answers with TZ=Europe/Berlin. The program in
// iris-go-backend's js-date go_style fixture compares many more with JavaScript in every zone.

func inBerlin(t *testing.T) {
	t.Helper()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zoneinfo for Europe/Berlin")
	}
	local := time.Local
	time.Local = berlin
	t.Cleanup(func() { time.Local = local })
}

func same(a, b float64) bool { return a == b || (math.IsNaN(a) && math.IsNaN(b)) }

func TestJsdateCarriesComponentsAndReadsEarlyYearsLiterally(t *testing.T) {
	cases := []struct {
		year, month, day, hour, minute, second, millisecond float64
		time                                                float64
	}{
		{2019, 0, 1, 0, 0, 0, 0, 1546300800000},
		{0, 0, 1, 0, 0, 0, 0, -62167219200000},
		{99.5, 0, 1, 0, 0, 0, 0, -59042995200000},
		{-1, 0, 1, 0, 0, 0, 0, -62198755200000},
		{275760, 8, 13, 0, 0, 0, 0, 8.64e15},
		{275760, 8, 13, 0, 0, 0, 1, math.NaN()},
		{2019, 0, 32, 25, 61, 61, 1001, 1549072922001},
		{2019, -1.7, -1.7, -1.7, -1.7, -1.7, -1.7, 1543445938999},
		{2019, math.NaN(), 1, 0, 0, 0, 0, math.NaN()},
		// setUTCFullYear(50) starts an invalid Date from the epoch's month and day
		{50, math.NaN(), 1, 0, 0, 0, 0, -60589296000000},
		{2019, 0, 1, 0, 0, 0, math.Inf(1), math.NaN()},
	}
	for _, c := range cases {
		got := Jsdate(c.day, c.hour, c.millisecond, c.minute, c.month, c.second, c.year).time
		if !same(got, c.time) {
			t.Errorf("jsdate %v-%v-%v %v:%v:%v.%v = %v, want %v", c.year, c.month, c.day, c.hour, c.minute, c.second, c.millisecond, got, c.time)
		}
	}
}

func TestStrings(t *testing.T) {
	inBerlin(t)
	cases := []struct {
		time                        float64
		iso, utcString, localString string
	}{
		{0, "1970-01-01T00:00:00.000Z", "Thu, 01 Jan 1970 00:00:00 GMT", "Thu Jan 01 1970 01:00:00 GMT+0100 (CET)"},
		{-62198755200000, "-000001-01-01T00:00:00.000Z", "Fri, 01 Jan -0001 00:00:00 GMT", "Fri Jan 01 -0001 00:53:28 GMT+0053 (LMT)"},
		{8.64e15, "+275760-09-13T00:00:00.000Z", "Sat, 13 Sep 275760 00:00:00 GMT", "Sat Sep 13 275760 02:00:00 GMT+0200 (CEST)"},
		{1553994000000, "2019-03-31T01:00:00.000Z", "Sun, 31 Mar 2019 01:00:00 GMT", "Sun Mar 31 2019 03:00:00 GMT+0200 (CEST)"},
	}
	for _, c := range cases {
		date := FromTime(c.time)
		if got := DateMethod[string]("toISOString", date); got != c.iso {
			t.Errorf("toISOString %v = %q, want %q", c.time, got, c.iso)
		}
		if got := DateMethod[string]("toUTCString", date); got != c.utcString {
			t.Errorf("toUTCString %v = %q, want %q", c.time, got, c.utcString)
		}
		if got := DateMethod[string]("toString", date); got != c.localString {
			t.Errorf("toString %v = %q, want %q", c.time, got, c.localString)
		}
	}
	if got := DateMethod[string]("toString", FromTime(math.NaN())); got != "Invalid Date" {
		t.Errorf("toString of an invalid Date = %q", got)
	}
}

func TestToISOStringOfAnInvalidDateThrows(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("toISOString of an invalid Date did not throw")
		}
	}()
	DateMethod[string]("toISOString", FromTime(math.NaN()))
}

func TestLocalTime(t *testing.T) {
	inBerlin(t)
	cases := []struct {
		label                                         string
		date                                          JSDate
		time, hours, minutes, seconds, timeZoneOffset float64
	}{
		{"02:30 skipped in March reads the offset before", JsdateLocal(31, 2, 0, 30, 2, 0, 2019), 1553995800000, 3, 30, 0, -120},
		{"02:30 twice in October is the earlier", JsdateLocal(27, 2, 0, 30, 9, 0, 2019), 1572136200000, 2, 30, 0, -120},
		{"local mean time has seconds, the offset whole minutes", JsdateLocal(1, 12, 0, 0, 5, 0, 1850), -3773739208000, 12, 0, 0, -53},
		{"a date-time without offset is local", Parse("2019-01-01 10:00"), 1546333200000, 10, 0, 0, -60},
		{"so is one in a gap", Parse("2019-03-31T02:30:00"), 1553995800000, 3, 30, 0, -120},
	}
	for _, c := range cases {
		if !same(c.date.time, c.time) {
			t.Errorf("%s: time %v, want %v", c.label, c.date.time, c.time)
		}
		for method, want := range map[string]float64{"getHours": c.hours, "getMinutes": c.minutes, "getSeconds": c.seconds, "getTimezoneOffset": c.timeZoneOffset} {
			if got := DateMethod[float64](method, c.date); got != want {
				t.Errorf("%s: %s %v, want %v", c.label, method, got, want)
			}
		}
	}
}

func TestParse(t *testing.T) {
	inBerlin(t)
	cases := []struct {
		text string
		time float64
	}{
		{"2019", 1546300800000},
		{"2019-02-31", 1551571200000},
		{"2019-02-32", math.NaN()},
		{"2019-01-01T24:00Z", 1546387200000},
		{"2019-01-01T24:00:01", math.NaN()},
		{"2019-01-01t10:00z", 1546336800000},
		{"2022-01-01:00:00:00Z", 1640995200000},
		{"2019-01-01T10:00:00.123456Z", 1546336800123},
		{"2019-01-01T10:00:00-0530", 1546356600000},
		{"2019-01-01T10:00:00+24:00", math.NaN()},
		{"+275760-09-13T00:00:00.001Z", math.NaN()},
		{"-271821-04-20T00:00:00Z", -8.64e15},
		{"-000000-01-01T00:00:00Z", math.NaN()},
		{"Tue Jan 01 2019 00:00:00 GMT+0100 (CET)", 1546297200000},
		{"Thu, 01 Jan 1970 00:00:00 GMT-0400", 14400000},
		{"2019-01-01T10:00:00Z ", math.NaN()},
		{"", math.NaN()},
	}
	for _, c := range cases {
		if got := Parse(c.text).time; !same(got, c.time) {
			t.Errorf("parse %q = %v, want %v", c.text, got, c.time)
		}
	}
}
