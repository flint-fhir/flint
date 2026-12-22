package server

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Temporal Parsing & Comparison

func isTemporalFHIRType(ft string) bool {
	switch ft {
	case "System.Date", "System.DateTime", "System.Time", "date", "dateTime", "instant", "time":
		return true
	}
	return false
}

var (
	reDateOnly     = regexp.MustCompile(`^(\d{4})(?:-(\d{2})(?:-(\d{2}))?)?$`)
	reDateTimeFull = regexp.MustCompile(`^(\d{4})(?:-(\d{2})(?:-(\d{2})(?:T(?:(\d{2})(?::(\d{2})(?::(\d{2})(?:\.(\d+))?)?)?)?(Z|[+-]\d{2}:\d{2})?)?)?)?$`)
	reTimeOnly     = regexp.MustCompile(`^T?(\d{2})(?::(\d{2})(?::(\d{2})(?:\.(\d+))?)?)?$`)
)

func toDateConv(v any) (fhirTypedValue, bool) {
	if tv, isTV := v.(fhirTypedValue); isTV {
		switch tv.fhirType {
		case "System.Date", "date":
			return tv, true
		case "System.DateTime", "dateTime", "instant":
			if s, ok := tv.val.(string); ok {
				datePart := s
				if idx := strings.IndexByte(datePart, 'T'); idx != -1 {
					datePart = datePart[:idx]
				}
				if reDateOnly.MatchString(datePart) {
					return fhirTypedValue{val: datePart, fhirType: "System.Date", decText: datePart}, true
				}
			}
			return fhirTypedValue{}, false
		case "System.Time", "time":
			return fhirTypedValue{}, false
		}
		v = tv.val
	}
	s, ok := v.(string)
	if !ok {
		return fhirTypedValue{}, false
	}
	s = strings.TrimPrefix(strings.TrimSpace(s), "@")
	if !reDateOnly.MatchString(s) {
		return fhirTypedValue{}, false
	}
	return fhirTypedValue{val: s, fhirType: "System.Date", decText: s}, true
}

func toDateTimeConv(v any) (fhirTypedValue, bool) {
	if tv, isTV := v.(fhirTypedValue); isTV {
		switch tv.fhirType {
		case "System.DateTime", "dateTime", "instant":
			return tv, true
		case "System.Date", "date":
			if s, ok := tv.val.(string); ok && reDateOnly.MatchString(s) {
				return fhirTypedValue{val: s, fhirType: "System.DateTime", decText: s}, true
			}
			return fhirTypedValue{}, false
		case "System.Time", "time":
			return fhirTypedValue{}, false
		}
		v = tv.val
	}
	s, ok := v.(string)
	if !ok {
		return fhirTypedValue{}, false
	}
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), "@"), "T")
	if s == "" || !reDateTimeFull.MatchString(s) {
		return fhirTypedValue{}, false
	}
	return fhirTypedValue{val: s, fhirType: "System.DateTime", decText: s}, true
}

func toTimeConv(v any) (fhirTypedValue, bool) {
	if tv, isTV := v.(fhirTypedValue); isTV {
		switch tv.fhirType {
		case "System.Time", "time":
			return tv, true
		case "System.Date", "date", "System.DateTime", "dateTime", "instant":
			return fhirTypedValue{}, false
		}
		v = tv.val
	}
	s, ok := v.(string)
	if !ok {
		return fhirTypedValue{}, false
	}
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "@")
	if strings.ContainsAny(s, "Z+-") {
		return fhirTypedValue{}, false
	}
	m := reTimeOnly.FindStringSubmatch(s)
	if m == nil {
		return fhirTypedValue{}, false
	}
	clean := strings.TrimPrefix(s, "T")
	return fhirTypedValue{val: clean, fhirType: "System.Time", decText: "T" + clean}, true
}

type temporalParts struct {
	isTime  bool
	prec    int // 1=Y, 2=M, 3=D, 4=H, 5=Min, 6=Sec/Ms (for Date/DateTime); for Time: 4=H, 5=Min, 6=Sec/Ms
	year    int
	month   int
	day     int
	hour    int
	minute  int
	second  int
	nanos   int
	hasTZ   bool
	tzOffS  int
	rawText string
}

func extractTemporalParts(v any) (temporalParts, bool) {
	var ft string
	var s string
	if tv, isTV := v.(fhirTypedValue); isTV {
		ft = tv.fhirType
		str, ok := tv.val.(string)
		if !ok {
			return temporalParts{}, false
		}
		s = str
	} else {
		return temporalParts{}, false
	}
	if !isTemporalFHIRType(ft) {
		return temporalParts{}, false
	}
	s = strings.TrimSpace(s)
	if ft == "System.Time" || ft == "time" {
		m := reTimeOnly.FindStringSubmatch(s)
		if m == nil {
			return temporalParts{}, false
		}
		tp := temporalParts{isTime: true, prec: 4, rawText: strings.TrimPrefix(s, "T")}
		tp.hour, _ = strconv.Atoi(m[1])
		if m[2] != "" {
			tp.prec = 5
			tp.minute, _ = strconv.Atoi(m[2])
		}
		if m[3] != "" {
			tp.prec = 6
			tp.second, _ = strconv.Atoi(m[3])
		}
		if m[4] != "" {
			tp.nanos = parseFracNanos(m[4])
		}
		return tp, true
	}

	norm := strings.TrimSuffix(s, "T")
	m := reDateTimeFull.FindStringSubmatch(norm)
	if m == nil {
		return temporalParts{}, false
	}
	tp := temporalParts{prec: 1, month: 1, day: 1, rawText: s}
	tp.year, _ = strconv.Atoi(m[1])
	if m[2] != "" {
		tp.prec = 2
		tp.month, _ = strconv.Atoi(m[2])
	}
	if m[3] != "" {
		tp.prec = 3
		tp.day, _ = strconv.Atoi(m[3])
	}
	if m[4] != "" {
		tp.prec = 4
		tp.hour, _ = strconv.Atoi(m[4])
	}
	if m[5] != "" {
		tp.prec = 5
		tp.minute, _ = strconv.Atoi(m[5])
	}
	if m[6] != "" {
		tp.prec = 6
		tp.second, _ = strconv.Atoi(m[6])
	}
	if m[7] != "" {
		tp.nanos = parseFracNanos(m[7])
	}
	if m[8] != "" {
		tp.hasTZ = true
		tp.tzOffS = parseTZOffsetSeconds(m[8])
	}
	return tp, true
}

func parseFracNanos(frac string) int {
	if len(frac) > 9 {
		frac = frac[:9]
	} else {
		frac += strings.Repeat("0", 9-len(frac))
	}
	n, _ := strconv.Atoi(frac)
	return n
}

func parseTZOffsetSeconds(tz string) int {
	if tz == "Z" || tz == "z" {
		return 0
	}
	if len(tz) == 6 && (tz[0] == '+' || tz[0] == '-') {
		hh, _ := strconv.Atoi(tz[1:3])
		mm, _ := strconv.Atoi(tz[4:6])
		sec := hh*3600 + mm*60
		if tz[0] == '-' {
			sec = -sec
		}
		return sec
	}
	return 0
}

func compareTemporalsTri(a, b temporalParts) (int, bool, bool) {
	// returns (cmp, ok, diffKind): diffKind=true when Date/DateTime vs Time (never equal, not uncertain)
	if a.isTime != b.isTime {
		return 0, false, true
	}
	if a.isTime {
		valsA := [4]int{a.hour, a.minute, a.second, a.nanos}
		valsB := [4]int{b.hour, b.minute, b.second, b.nanos}
		minP := a.prec
		if b.prec < minP {
			minP = b.prec
		}
		// prec 4 -> idx 0; prec 5 -> idx 1; prec 6 -> idx 2 + nanos idx 3
		maxIdx := minP - 4
		for i := 0; i <= maxIdx; i++ {
			if valsA[i] < valsB[i] {
				return -1, true, false
			}
			if valsA[i] > valsB[i] {
				return 1, true, false
			}
		}
		if a.prec != b.prec {
			return 0, false, false
		}
		if a.prec == 6 {
			if a.nanos < b.nanos {
				return -1, true, false
			}
			if a.nanos > b.nanos {
				return 1, true, false
			}
		}
		return 0, true, false
	}

	// Both have TZ and equal precision (>= 4)
	if a.hasTZ && b.hasTZ && a.prec == b.prec {
		ta := time.Date(a.year, time.Month(a.month), a.day, a.hour, a.minute, a.second, a.nanos, time.FixedZone("", a.tzOffS))
		tb := time.Date(b.year, time.Month(b.month), b.day, b.hour, b.minute, b.second, b.nanos, time.FixedZone("", b.tzOffS))
		if ta.Before(tb) {
			return -1, true, false
		}
		if ta.After(tb) {
			return 1, true, false
		}
		return 0, true, false
	}

	// One has TZ and the other does not (or mixed date vs dateTime with TZ): check worst-case [-14h, +14h]
	if a.hasTZ != b.hasTZ {
		minA, maxA := temporalInstantBounds(a)
		minB, maxB := temporalInstantBounds(b)
		if maxA.Before(minB) {
			return -1, true, false
		}
		if minA.After(maxB) {
			return 1, true, false
		}
		return 0, false, false
	}

	// Neither has TZ (or both have TZ with different precisions)
	if a.hasTZ && b.hasTZ && a.prec != b.prec {
		minA, maxA := temporalInstantBounds(a)
		minB, maxB := temporalInstantBounds(b)
		if maxA.Before(minB) {
			return -1, true, false
		}
		if minA.After(maxB) {
			return 1, true, false
		}
		return 0, false, false
	}

	valsA := [6]int{a.year, a.month, a.day, a.hour, a.minute, a.second}
	valsB := [6]int{b.year, b.month, b.day, b.hour, b.minute, b.second}
	minP := a.prec
	if b.prec < minP {
		minP = b.prec
	}
	for i := 0; i < minP; i++ {
		if valsA[i] < valsB[i] {
			return -1, true, false
		}
		if valsA[i] > valsB[i] {
			return 1, true, false
		}
	}
	if a.prec != b.prec {
		return 0, false, false
	}
	if a.prec == 6 {
		if a.nanos < b.nanos {
			return -1, true, false
		}
		if a.nanos > b.nanos {
			return 1, true, false
		}
	}
	return 0, true, false
}

func temporalInstantBounds(tp temporalParts) (time.Time, time.Time) {
	y1, m1, d1, h1, min1, s1, ns1 := tp.year, 1, 1, 0, 0, 0, 0
	y2, m2, d2, h2, min2, s2, ns2 := tp.year, 12, 31, 23, 59, 59, 999999999
	if tp.prec >= 2 {
		m1, m2 = tp.month, tp.month
		d2 = daysInMonth(tp.year, tp.month)
	}
	if tp.prec >= 3 {
		d1, d2 = tp.day, tp.day
	}
	if tp.prec >= 4 {
		h1, h2 = tp.hour, tp.hour
	}
	if tp.prec >= 5 {
		min1, min2 = tp.minute, tp.minute
	}
	if tp.prec >= 6 {
		s1, s2 = tp.second, tp.second
		ns1, ns2 = tp.nanos, tp.nanos
	}
	if tp.hasTZ {
		loc := time.FixedZone("", tp.tzOffS)
		return time.Date(y1, time.Month(m1), d1, h1, min1, s1, ns1, loc),
			time.Date(y2, time.Month(m2), d2, h2, min2, s2, ns2, loc)
	}
	// Unknown TZ: earliest instant is +14:00, latest instant is -14:00
	locEarly := time.FixedZone("", 14*3600)
	locLate := time.FixedZone("", -14*3600)
	return time.Date(y1, time.Month(m1), d1, h1, min1, s1, ns1, locEarly),
		time.Date(y2, time.Month(m2), d2, h2, min2, s2, ns2, locLate)
}

func daysInMonth(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func evalTemporalDurationOp(lhs any, op string, rhs any) ([]any, bool, bool) {
	tp, okT := extractTemporalParts(lhs)
	if !okT {
		return nil, false, false
	}
	q, okQ := extractQuantityInfo(rhs)
	if !okQ {
		return nil, true, true
	}
	tvL, _ := lhs.(fhirTypedValue)
	sign := 1
	if op == "-" {
		sign = -1
	}

	rawUnit := q.unit
	if !q.isCal && q.code != "" {
		rawUnit = q.code
	}
	var years, months, days int
	var dur time.Duration
	whole := int(math.Trunc(q.val)) * sign

	switch rawUnit {
	case "year", "years":
		years = whole
	case "month", "months":
		months = whole
	case "week", "weeks", "wk":
		days = whole * 7
	case "day", "days", "d":
		days = whole
	case "hour", "hours", "h":
		if tp.prec < 4 && !tp.isTime {
			return nil, true, true
		}
		dur = time.Duration(whole) * time.Hour
	case "minute", "minutes", "min":
		if tp.prec < 4 && !tp.isTime {
			return nil, true, true
		}
		dur = time.Duration(whole) * time.Minute
	case "second", "seconds", "s":
		if tp.prec < 4 && !tp.isTime {
			return nil, true, true
		}
		if rawUnit == "s" && !q.isCal && math.Trunc(q.val) != q.val {
			// FHIRPath R4 §6.6.1: fractional 's' truncates to the precision of the operand (or whole seconds if prec <= 6)
			dur = time.Duration(int64(math.Trunc(q.val))) * time.Second * time.Duration(sign)
		} else {
			dur = time.Duration(whole) * time.Second
		}
	case "millisecond", "milliseconds", "ms":
		if tp.prec < 4 && !tp.isTime {
			return nil, true, true
		}
		dur = time.Duration(int64(math.Trunc(q.val))*int64(sign)) * time.Millisecond
	default:
		// UCUM 'a', 'mo', 'cm', etc. are invalid in Date/DateTime +/- arithmetic
		return nil, true, true
	}

	loc := time.UTC
	if tp.hasTZ {
		loc = time.FixedZone("", tp.tzOffS)
	}
	base := time.Date(tp.year, time.Month(tp.month), tp.day, tp.hour, tp.minute, tp.second, tp.nanos, loc)
	res := base.AddDate(years, months, days).Add(dur)
	formatted := formatTemporalWithInputStyle(res, tvL)
	return []any{fhirTypedValue{
		val:      formatted,
		fhirType: tvL.fhirType,
		decText:  formatted,
	}}, true, false
}

func formatTemporalWithInputStyle(t time.Time, orig fhirTypedValue) string {
	raw, _ := orig.val.(string)
	if orig.decText != "" {
		raw = orig.decText
	}
	raw = strings.TrimPrefix(raw, "@")
	if orig.fhirType == "System.Date" || orig.fhirType == "date" {
		switch len(raw) {
		case 4:
			return fmt.Sprintf("%04d", t.Year())
		case 7:
			return fmt.Sprintf("%04d-%02d", t.Year(), int(t.Month()))
		default:
			return fmt.Sprintf("%04d-%02d-%02d", t.Year(), int(t.Month()), t.Day())
		}
	}
	// Preserve original precision & TZ suffix string
	tzSuffix := ""
	core := raw
	if strings.HasSuffix(core, "Z") {
		tzSuffix = "Z"
		core = core[:len(core)-1]
	} else if len(core) >= 6 && (core[len(core)-6] == '+' || core[len(core)-6] == '-') && core[len(core)-3] == ':' {
		tzSuffix = core[len(core)-6:]
		core = core[:len(core)-6]
	}
	fracLen := 0
	if dot := strings.IndexByte(core, '.'); dot != -1 {
		fracLen = len(core) - dot - 1
	}
	tIdx := strings.IndexByte(core, 'T')
	if tIdx == -1 {
		switch len(core) {
		case 4:
			return fmt.Sprintf("%04d", t.Year())
		case 7:
			return fmt.Sprintf("%04d-%02d", t.Year(), int(t.Month()))
		default:
			return fmt.Sprintf("%04d-%02d-%02d", t.Year(), int(t.Month()), t.Day())
		}
	}
	timePart := core[tIdx+1:]
	colons := strings.Count(timePart, ":")
	switch colons {
	case 0:
		return fmt.Sprintf("%04d-%02d-%02dT%02d%s", t.Year(), int(t.Month()), t.Day(), t.Hour(), tzSuffix)
	case 1:
		return fmt.Sprintf("%04d-%02d-%02dT%02d:%02d%s", t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), tzSuffix)
	default:
		if fracLen > 0 {
			nsStr := fmt.Sprintf("%09d", t.Nanosecond())
			if fracLen < 9 {
				nsStr = nsStr[:fracLen]
			}
			return fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d.%s%s", t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second(), nsStr, tzSuffix)
		}
		return fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02d%s", t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second(), tzSuffix)
	}
}

// Precision & Boundary Functions

func fracDigitsCount(s string) int {
	s = strings.TrimSpace(s)
	if eIdx := strings.IndexAny(s, "eE"); eIdx != -1 {
		mant := s[:eIdx]
		exp, _ := strconv.Atoi(s[eIdx+1:])
		m := 0
		if dot := strings.IndexByte(mant, '.'); dot != -1 {
			m = len(mant) - dot - 1
		}
		if m-exp > 0 {
			return m - exp
		}
		return 0
	}
	if dot := strings.IndexByte(s, '.'); dot != -1 {
		return len(s) - dot - 1
	}
	return 0
}
