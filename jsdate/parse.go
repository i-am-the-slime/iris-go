package jsdate

import (
	"math"
	"strings"
)

// parse is Date.parse for the ISO 8601 forms and the formats toString and toUTCString write, NaN
// for anything else.
//
// The ISO forms are ECMA-262's date time string format with the leniencies of JavaScriptCore and
// V8: a lowercase t or z, a space or a colon between date and time (JavaScriptCore reads
// "2022-01-01:00:00:00Z"), any number of digits of a fraction (the first three count), an offset
// without a colon, and a day of the month up to 31 whatever the month, which carries into the
// next.
func parse(text string) float64 {
	if t, ok := parseISO(text); ok {
		return t
	}
	if t, ok := parseDateString(text); ok {
		return t
	}
	return math.NaN()
}

type scanner struct {
	text     string
	position int
}

func (s *scanner) done() bool { return s.position == len(s.text) }

func (s *scanner) peek() byte {
	if s.done() {
		return 0
	}
	return s.text[s.position]
}

func (s *scanner) skip(c byte) bool {
	if s.peek() == c {
		s.position++
		return true
	}
	return false
}

func (s *scanner) skipAny(cs string) (byte, bool) {
	c := s.peek()
	if c != 0 && strings.IndexByte(cs, c) >= 0 {
		s.position++
		return c, true
	}
	return 0, false
}

// digits reads exactly n digits.
func (s *scanner) digits(n int) (float64, bool) {
	if s.position+n > len(s.text) {
		return 0, false
	}
	value := 0.0
	for _, c := range []byte(s.text[s.position : s.position+n]) {
		if c < '0' || c > '9' {
			return 0, false
		}
		value = value*10 + float64(c-'0')
	}
	s.position += n
	return value, true
}

// someDigits reads one digit or more and gives them with their count.
func (s *scanner) someDigits() (string, bool) {
	start := s.position
	for !s.done() && '0' <= s.peek() && s.peek() <= '9' {
		s.position++
	}
	return s.text[start:s.position], s.position > start
}

func parseISO(text string) (float64, bool) {
	s := &scanner{text: text}
	year, ok := isoYear(s)
	if !ok {
		return 0, false
	}
	month, day := 1.0, 1.0
	if s.skip('-') {
		if month, ok = s.digits(2); !ok || month < 1 || month > 12 {
			return 0, false
		}
		if s.skip('-') {
			if day, ok = s.digits(2); !ok || day < 1 || day > 31 {
				return 0, false
			}
		}
	}
	date := makeDay(year, month-1, day)
	if s.done() {
		return makeDate(date, 0), true
	}
	if _, isUTC := s.skipAny("Zz"); isUTC {
		return makeDate(date, 0), s.done()
	}
	if _, ok := s.skipAny("Tt :"); !ok {
		return 0, false
	}
	within, ok := isoTime(s)
	if !ok {
		return 0, false
	}
	local := makeDate(date, within)
	if s.done() {
		return utc(local), true
	}
	offset, ok := isoOffset(s)
	if !ok || !s.done() {
		return 0, false
	}
	return local - offset, true
}

// isoYear reads four digits, or six with a sign, minus zero excepted.
func isoYear(s *scanner) (float64, bool) {
	sign, signed := s.skipAny("+-")
	if !signed {
		return s.digits(4)
	}
	year, ok := s.digits(6)
	if !ok || (sign == '-' && year == 0) {
		return 0, false
	}
	if sign == '-' {
		year = -year
	}
	return year, true
}

// isoTime reads HH:mm, with :ss and a fraction optional, as milliseconds into the day.
func isoTime(s *scanner) (float64, bool) {
	hour, ok := s.digits(2)
	if !ok || hour > 24 || !s.skip(':') {
		return 0, false
	}
	minute, ok := s.digits(2)
	if !ok || minute > 59 {
		return 0, false
	}
	second, millisecond := 0.0, 0.0
	if s.skip(':') {
		if second, ok = s.digits(2); !ok || second > 59 {
			return 0, false
		}
		if s.skip('.') {
			fraction, ok := s.someDigits()
			if !ok {
				return 0, false
			}
			fraction = (fraction + "00")[:3]
			millisecond = float64(fraction[0]-'0')*100 + float64(fraction[1]-'0')*10 + float64(fraction[2]-'0')
		}
	}
	if hour == 24 && (minute != 0 || second != 0 || millisecond != 0) {
		return 0, false
	}
	return makeTime(hour, minute, second, millisecond), true
}

// isoOffset reads Z or ±HH:mm (or ±HHmm) as milliseconds ahead of UTC.
func isoOffset(s *scanner) (float64, bool) {
	if _, isUTC := s.skipAny("Zz"); isUTC {
		return 0, true
	}
	sign, ok := s.skipAny("+-")
	if !ok {
		return 0, false
	}
	hours, ok := s.digits(2)
	if !ok || hours > 23 {
		return 0, false
	}
	s.skip(':')
	minutes, ok := s.digits(2)
	if !ok || minutes > 59 {
		return 0, false
	}
	offset := hours*msPerHour + minutes*msPerMinute
	if sign == '-' {
		offset = -offset
	}
	return offset, true
}

// parseDateString reads what toString writes, "Tue Jan 01 2019 00:00:00 GMT+0100 (CET)", with
// or without the zone's name, and what toUTCString writes, "Tue, 01 Jan 2019 00:00:00 GMT", for
// the years from 100 on. Engines read the years before by rules of their own.
func parseDateString(text string) (float64, bool) {
	s := &scanner{text: text}
	if !weekDayName(s) {
		return 0, false
	}
	var month, date float64
	var ok bool
	if s.skip(',') {
		if !s.skip(' ') {
			return 0, false
		}
		if date, ok = s.digits(2); !ok || !s.skip(' ') {
			return 0, false
		}
		if month, ok = monthName(s); !ok {
			return 0, false
		}
	} else {
		if !s.skip(' ') {
			return 0, false
		}
		if month, ok = monthName(s); !ok || !s.skip(' ') {
			return 0, false
		}
		if date, ok = s.digits(2); !ok {
			return 0, false
		}
	}
	if !s.skip(' ') {
		return 0, false
	}
	year, ok := yearDigits(s)
	if !ok || year < 100 || !s.skip(' ') {
		return 0, false
	}
	hour, ok := s.digits(2)
	if !ok || !s.skip(':') {
		return 0, false
	}
	minute, ok := s.digits(2)
	if !ok || !s.skip(':') {
		return 0, false
	}
	second, ok := s.digits(2)
	if !ok || hour > 23 || minute > 59 || second > 59 || date < 1 || date > 31 {
		return 0, false
	}
	if !s.skip(' ') || !strings.HasPrefix(s.text[s.position:], "GMT") {
		return 0, false
	}
	s.position += 3
	local := makeDate(makeDay(year, month, date), makeTime(hour, minute, second, 0))
	if s.done() {
		return local, true
	}
	sign, ok := s.skipAny("+-")
	if !ok {
		return 0, false
	}
	hours, ok := s.digits(2)
	if !ok {
		return 0, false
	}
	minutes, ok := s.digits(2)
	if !ok || hours > 23 || minutes > 59 {
		return 0, false
	}
	offset := hours*msPerHour + minutes*msPerMinute
	if sign == '-' {
		offset = -offset
	}
	if !s.done() && (!s.skip(' ') || !s.skip('(') || !strings.HasSuffix(s.text, ")")) {
		return 0, false
	}
	return local - offset, true
}

func weekDayName(s *scanner) bool {
	if s.position+3 > len(s.text) {
		return false
	}
	for _, name := range weekDays {
		if s.text[s.position:s.position+3] == name {
			s.position += 3
			return true
		}
	}
	return false
}

// monthName reads a month's abbreviation and gives the month counted from 0.
func monthName(s *scanner) (float64, bool) {
	if s.position+3 > len(s.text) {
		return 0, false
	}
	for index, name := range months {
		if s.text[s.position:s.position+3] == name {
			s.position += 3
			return float64(index), true
		}
	}
	return 0, false
}

// yearDigits reads the four digits or more of a year.
func yearDigits(s *scanner) (float64, bool) {
	digits, ok := s.someDigits()
	if !ok || len(digits) < 4 || len(digits) > 6 {
		return 0, false
	}
	year := 0.0
	for _, c := range []byte(digits) {
		year = year*10 + float64(c-'0')
	}
	return year, true
}
