// Package jsdate implements the foreign imports of purescript-js-date's Data.JSDate with
// JavaScript's Date semantics. A JSDate is its time value: milliseconds since the epoch as a
// float64, whole and within 8.64e15 of it, or NaN for an invalid Date. Its UTC components follow
// ECMAScript's day and time arithmetic; local ones follow the process's time zone (TZ, as Go's
// time.Local reads it), as JavaScript's do.
//
// What differs from a JavaScript engine:
//   - toString and toTimeString name the time zone by its abbreviation, "(CET)", where engines
//     write ICU's long name, "(Central European Standard Time)".
//   - parse reads the ISO 8601 forms of Date.parse (date only in UTC, date-time in local time
//     unless it has an offset) and the formats toString and toUTCString write. The other formats
//     engines accept by their own rules give an invalid Date.
package jsdate

import (
	"math"
	"strconv"
	"time"

	"github.com/i-am-the-slime/iris-go/exception"
)

// JSDate is a JavaScript Date: its time value.
type JSDate struct{ time float64 }

// ToJSON is the Date's toJSON, its ISO string, and whether it is valid: as a Foreign, a JSDate is a
// Date to foreignvalue's tagOf and JSON.stringify.
func (date JSDate) ToJSON() (string, bool) {
	if math.IsNaN(date.time) {
		return "", false
	}
	return isoString(date.time), true
}

func Now() JSDate { return JSDate{float64(time.Now().UnixMilli())} }

func IsValid(date JSDate) bool { return !math.IsNaN(date.time) }

// ToInstant is the time value, and whether the Date is valid.
func ToInstant(date JSDate) (float64, bool) { return date.time, !math.IsNaN(date.time) }

func FromTime(time float64) JSDate { return JSDate{timeClip(time)} }

// Jsdate is `Date.UTC` of the components, with a year from 0 to 99 taken literally. The month
// counts from 0.
func Jsdate(day, hour, millisecond, minute, month, second, year float64) JSDate {
	date := timeClip(dateUTC(year, month, day, hour, minute, second, millisecond))
	if year >= 0 && year < 100 {
		date = setUTCFullYear(date, year)
	}
	return JSDate{date}
}

// JsdateLocal is `new Date(y, m, d, h, mi, s, ms)` in local time, with a year from 0 to 99 taken
// literally.
func JsdateLocal(day, hour, millisecond, minute, month, second, year float64) JSDate {
	date := timeClip(utc(makeDate(makeDay(fullYear(year), month, day), makeTime(hour, minute, second, millisecond))))
	if year >= 0 && year < 100 {
		date = setFullYear(date, year)
	}
	return JSDate{date}
}

// Parse is `new Date(text)`.
func Parse(text string) JSDate { return JSDate{timeClip(parse(text))} }

// DateMethod calls the Date method of that name that takes no arguments and gives a Number or a
// String: the getters, in UTC and local time, and the string conversions.
func DateMethod[A any](method string, date JSDate) A {
	var result A
	switch target := any(&result).(type) {
	case *float64:
		*target = date.number(method)
	case *string:
		*target = date.text(method)
	default:
		panic(exception.ErrorWithName("date."+method+" is not a function", "TypeError"))
	}
	return result
}

func (date JSDate) number(method string) float64 {
	t := date.time
	switch method {
	case "getTime", "valueOf":
		return t
	case "getTimezoneOffset":
		if math.IsNaN(t) {
			return t
		}
		// in whole minutes, as JavaScriptCore counts them: an offset of local mean time has seconds
		return math.Trunc((t-localTime(t))/msPerMinute) + 0
	}
	if math.IsNaN(t) {
		return t
	}
	switch method {
	case "getUTCFullYear":
		return float64(yearFromTime(t))
	case "getUTCMonth":
		return float64(monthFromTime(t))
	case "getUTCDate":
		return float64(dateFromTime(t))
	case "getUTCDay":
		return weekDay(t)
	case "getUTCHours":
		return hourFromTime(t)
	case "getUTCMinutes":
		return minFromTime(t)
	case "getUTCSeconds":
		return secFromTime(t)
	case "getUTCMilliseconds":
		return msFromTime(t)
	}
	local := localTime(t)
	switch method {
	case "getFullYear":
		return float64(yearFromTime(local))
	case "getMonth":
		return float64(monthFromTime(local))
	case "getDate":
		return float64(dateFromTime(local))
	case "getDay":
		return weekDay(local)
	case "getHours":
		return hourFromTime(local)
	case "getMinutes":
		return minFromTime(local)
	case "getSeconds":
		return secFromTime(local)
	case "getMilliseconds":
		return msFromTime(local)
	}
	panic(exception.ErrorWithName("date."+method+" is not a function", "TypeError"))
}

func (date JSDate) text(method string) string {
	t := date.time
	if method == "toISOString" {
		if math.IsNaN(t) {
			panic(exception.ErrorWithName("Invalid time value", "RangeError"))
		}
		return isoString(t)
	}
	if math.IsNaN(t) {
		switch method {
		case "toString", "toDateString", "toTimeString", "toUTCString":
			return "Invalid Date"
		}
	}
	switch method {
	case "toString":
		local := localTime(t)
		return dateString(local) + " " + timeString(local) + timeZoneString(t)
	case "toDateString":
		return dateString(localTime(t))
	case "toTimeString":
		return timeString(localTime(t)) + timeZoneString(t)
	case "toUTCString":
		return weekDays[int(weekDay(t))] + ", " + pad(dateFromTime(t), 2) + " " +
			months[monthFromTime(t)] + " " + yearString(yearFromTime(t)) + " " + timeString(t)
	}
	panic(exception.ErrorWithName("date."+method+" is not a function", "TypeError"))
}

// ECMAScript's time values (ECMA-262 21.4.1).

const (
	msPerSecond = 1000.0
	msPerMinute = 60000.0
	msPerHour   = 3600000.0
	msPerDay    = 86400000.0
	// maximumTime is TimeClip's bound: 10^8 days either side of the epoch.
	maximumTime = 8.64e15
	// maximumYear bounds the years MakeDay computes with integers, far beyond the years of
	// valid Dates (±275 760) so that a day of the month can still bring one back into range.
	maximumYear = 1e8
)

func day(t float64) float64 { return math.Floor(t / msPerDay) }

func timeWithinDay(t float64) float64 { return modulo(t, msPerDay) }

func weekDay(t float64) float64 { return modulo(day(t)+4, 7) }

func hourFromTime(t float64) float64 { return modulo(math.Floor(t/msPerHour), 24) }

func minFromTime(t float64) float64 { return modulo(math.Floor(t/msPerMinute), 60) }

func secFromTime(t float64) float64 { return modulo(math.Floor(t/msPerSecond), 60) }

func msFromTime(t float64) float64 { return modulo(t, msPerSecond) }

func yearFromTime(t float64) int64 {
	year, _, _ := civilFromDays(int64(day(t)))
	return year
}

// monthFromTime counts months from 0.
func monthFromTime(t float64) int64 {
	_, month, _ := civilFromDays(int64(day(t)))
	return month - 1
}

func dateFromTime(t float64) int64 {
	_, _, date := civilFromDays(int64(day(t)))
	return date
}

func makeTime(hour, minute, second, millisecond float64) float64 {
	if !finite(hour) || !finite(minute) || !finite(second) || !finite(millisecond) {
		return math.NaN()
	}
	return math.Trunc(hour)*msPerHour + math.Trunc(minute)*msPerMinute +
		math.Trunc(second)*msPerSecond + math.Trunc(millisecond)
}

// makeDay is the days from the epoch to the given date of a month counted from 0, either of
// which may lie outside its range and carry into the year.
func makeDay(year, month, date float64) float64 {
	if !finite(year) || !finite(month) || !finite(date) {
		return math.NaN()
	}
	y, m, dt := math.Trunc(year), math.Trunc(month), math.Trunc(date)
	ym := y + math.Floor(m/12)
	if math.Abs(ym) > maximumYear {
		return math.NaN()
	}
	mn := modulo(m, 12)
	return float64(daysFromCivil(int64(ym), int64(mn)+1, 1)) + dt - 1
}

func makeDate(day, time float64) float64 {
	t := day*msPerDay + time
	if !finite(t) {
		return math.NaN()
	}
	return t
}

func timeClip(t float64) float64 {
	if !finite(t) || math.Abs(t) > maximumTime {
		return math.NaN()
	}
	return math.Trunc(t) + 0
}

// fullYear reads a year from 0 to 99 as 1900 to 1999, as Date.UTC and the Date constructor do.
func fullYear(year float64) float64 {
	if math.IsNaN(year) {
		return year
	}
	if whole := math.Trunc(year); 0 <= whole && whole <= 99 {
		return 1900 + whole
	}
	return year
}

func dateUTC(year, month, day, hour, minute, second, millisecond float64) float64 {
	return makeDate(makeDay(fullYear(year), month, day), makeTime(hour, minute, second, millisecond))
}

// setUTCFullYear keeps the month, the date and the time within the day, of the epoch when the
// Date is invalid.
func setUTCFullYear(t, year float64) float64 {
	if math.IsNaN(t) {
		t = 0
	}
	return timeClip(makeDate(makeDay(year, float64(monthFromTime(t)), float64(dateFromTime(t))), timeWithinDay(t)))
}

// setFullYear is setUTCFullYear in local time.
func setFullYear(t, year float64) float64 {
	if math.IsNaN(t) {
		t = 0
	} else {
		t = localTime(t)
	}
	return timeClip(utc(makeDate(makeDay(year, float64(monthFromTime(t)), float64(dateFromTime(t))), timeWithinDay(t))))
}

// Local time.

// offsetAt is the local time zone's offset from UTC at the time value, in milliseconds.
func offsetAt(t float64) float64 {
	_, seconds := time.UnixMilli(int64(t)).In(time.Local).Zone()
	return float64(seconds) * msPerSecond
}

func localTime(t float64) float64 { return t + offsetAt(t) }

// utc is the time value of a local time. A local time that occurs twice, where clocks go back,
// is the earlier one; one skipped where clocks go forward is read with the offset before the
// transition, as ECMA-262's UTC(t) says.
func utc(local float64) float64 {
	if !finite(local) {
		return math.NaN()
	}
	before := offsetAt(local - msPerDay)
	after := offsetAt(local + msPerDay)
	earlier, later := local-math.Max(before, after), local-math.Min(before, after)
	switch {
	case offsetAt(earlier) == local-earlier:
		return earlier
	case offsetAt(later) == local-later:
		return later
	}
	return local - before
}

// Strings.

var weekDays = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

var months = [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

func dateString(t float64) string {
	return weekDays[int(weekDay(t))] + " " + months[monthFromTime(t)] + " " +
		pad(dateFromTime(t), 2) + " " + yearString(yearFromTime(t))
}

func timeString(t float64) string {
	return pad(int64(hourFromTime(t)), 2) + ":" + pad(int64(minFromTime(t)), 2) + ":" +
		pad(int64(secFromTime(t)), 2) + " GMT"
}

func timeZoneString(t float64) string {
	offset := offsetAt(t)
	sign := "+"
	if offset < 0 {
		sign = "-"
	}
	minutes := int64(math.Abs(offset) / msPerMinute)
	name, _ := time.UnixMilli(int64(t)).In(time.Local).Zone()
	return sign + pad(minutes/60, 2) + pad(minutes%60, 2) + " (" + name + ")"
}

func yearString(year int64) string {
	if year < 0 {
		return "-" + pad(-year, 4)
	}
	return pad(year, 4)
}

func isoString(t float64) string {
	year := yearFromTime(t)
	var yearText string
	switch {
	case 0 <= year && year <= 9999:
		yearText = pad(year, 4)
	case year < 0:
		yearText = "-" + pad(-year, 6)
	default:
		yearText = "+" + pad(year, 6)
	}
	return yearText + "-" + pad(monthFromTime(t)+1, 2) + "-" + pad(dateFromTime(t), 2) +
		"T" + pad(int64(hourFromTime(t)), 2) + ":" + pad(int64(minFromTime(t)), 2) + ":" +
		pad(int64(secFromTime(t)), 2) + "." + pad(int64(msFromTime(t)), 3) + "Z"
}

func pad(n int64, width int) string {
	digits := strconv.FormatInt(n, 10)
	for len(digits) < width {
		digits = "0" + digits
	}
	return digits
}

// Arithmetic.

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func modulo(a, b float64) float64 {
	r := math.Mod(a, b)
	if r < 0 {
		r += b
	}
	return r + 0
}

// daysFromCivil counts the days from 1970-01-01 to a proleptic Gregorian date, with the month
// from 1.
func daysFromCivil(year, month, day int64) int64 {
	if month <= 2 {
		year--
	}
	era := floorDivide(year, 400)
	yearOfEra := year - era*400
	shiftedMonth := (month + 9) % 12
	dayOfYear := (153*shiftedMonth+2)/5 + day - 1
	dayOfEra := yearOfEra*365 + yearOfEra/4 - yearOfEra/100 + dayOfYear
	return era*146097 + dayOfEra - 719468
}

// civilFromDays is daysFromCivil's inverse: the year, the month from 1 and the day of the month.
func civilFromDays(days int64) (int64, int64, int64) {
	days += 719468
	era := floorDivide(days, 146097)
	dayOfEra := days - era*146097
	yearOfEra := (dayOfEra - dayOfEra/1460 + dayOfEra/36524 - dayOfEra/146096) / 365
	dayOfYear := dayOfEra - (365*yearOfEra + yearOfEra/4 - yearOfEra/100)
	shiftedMonth := (5*dayOfYear + 2) / 153
	day := dayOfYear - (153*shiftedMonth+2)/5 + 1
	month := shiftedMonth + 3
	if month > 12 {
		month -= 12
	}
	year := yearOfEra + era*400
	if month <= 2 {
		year++
	}
	return year, month, day
}

func floorDivide(a, b int64) int64 {
	quotient := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		quotient--
	}
	return quotient
}
