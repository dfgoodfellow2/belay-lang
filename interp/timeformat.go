package interp

import "fmt"

// Int.to_time_str formats milliseconds since the Unix epoch as UTC in the fixed
// shape `YYYY-MM-DDTHH:MM:SSZ`.
//
// The method is pure and total. It reads no capability, no locale, and no host
// clock, and every Int has an answer. The ratified edge ruling: values outside
// year 0001-9999 SATURATE at the representable bounds — below clamps to
// 0001-01-01T00:00:00Z, above to 9999-12-31T23:59:59Z. Negative epochs
// therefore hit the lower bound rather than producing a year 0 or a negative
// year. Totality and the fixed shape are preserved; reverse-parsing is a later
// arc.
//
// The civil-date arithmetic is Howard Hinnant's days/civil conversion, carried
// out with plain integer division (no gmtime, no locale, no platform time).
// The C runtime in backend/runtime/runtime.c implements the identical algorithm
// so the two engines agree byte-for-byte by construction, not by coincidence.
// Fractional milliseconds are floored to the second, matching the truncating
// shape of the format.

const (
	millisPerSecond = int64(1000)
	secondsPerDay   = int64(86400)
	millisPerDay    = millisPerSecond * secondsPerDay
)

// timeLowerMillis is the first millisecond of 0001-01-01T00:00:00Z, the lower
// saturation bound.
var timeLowerMillis = daysFromCivil(1, 1, 1) * millisPerDay

// timeUpperMillis is the last millisecond of 9999-12-31T23:59:59Z, the upper
// saturation bound. Anything at or beyond it renders the upper bound (values
// within that final second render the same non-fractional string anyway).
var timeUpperMillis = daysFromCivil(9999, 12, 31)*millisPerDay + 86399*1000 + 999

// formatMillisUTC renders ms since the Unix epoch as `YYYY-MM-DDTHH:MM:SSZ`,
// saturating at the representable year bounds.
func formatMillisUTC(ms int64) string {
	if ms < timeLowerMillis {
		ms = timeLowerMillis
	}
	if ms > timeUpperMillis {
		ms = timeUpperMillis
	}
	secs := floorDiv(ms, millisPerSecond)
	days := floorDiv(secs, secondsPerDay)
	sod := secs - days*secondsPerDay

	hour := sod / 3600
	minute := (sod % 3600) / 60
	second := sod % 60

	year, month, day := civilFromDays(days)
	return fmt.Sprintf("%04d-%02d-%02dT%02d:%02d:%02dZ",
		year, month, day, hour, minute, second)
}

// floorDiv divides a by b (b > 0), rounding toward negative infinity. Go's `/`
// truncates toward zero, which would put a pre-epoch instant on the wrong day.
func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// daysFromCivil returns the number of days since 1970-01-01 for a proleptic
// Gregorian date (Hinnant's `days_from_civil`).
func daysFromCivil(y, m, d int64) int64 {
	if m <= 2 {
		y--
	}
	era := floorDiv(y, 400)
	yoe := y - era*400 // [0, 399]
	mp := m + 9        // March = 0
	if m > 2 {
		mp = m - 3
	}
	doy := (153*mp+2)/5 + d - 1            // [0, 365]
	doe := yoe*365 + yoe/4 - yoe/100 + doy // [0, 146096]
	return era*146097 + doe - 719468
}

// civilFromDays is the inverse of daysFromCivil: it maps a day count since
// 1970-01-01 to a proleptic Gregorian (year, month, day). Hinnant's
// `civil_from_days`; all operands stay non-negative in the saturated domain.
func civilFromDays(days int64) (y, m, d int64) {
	z := days + 719468
	era := floorDiv(z, 146097)
	doe := z - era*146097                                  // [0, 146096]
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365 // [0, 399]
	y = yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100) // [0, 365]
	mp := (5*doy + 2) / 153                  // [0, 11], March = 0
	d = doy - (153*mp+2)/5 + 1
	if mp < 10 {
		m = mp + 3
	} else {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return y, m, d
}
