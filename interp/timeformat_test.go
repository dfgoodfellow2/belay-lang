package interp

import "testing"

// TestFormatMillisUTC pins the pure formatting verb at its edges: the epoch,
// a known mid date, a leap-year February 29, floor-to-the-second, negative
// (pre-epoch) instants, and both ratified saturation bounds. The format is
// exact: a fixed 20-byte `YYYY-MM-DDTHH:MM:SSZ` shape for every Int.
func TestFormatMillisUTC(t *testing.T) {
	cases := []struct {
		name string
		ms   int64
		want string
	}{
		{"epoch zero", 0, "1970-01-01T00:00:00Z"},
		{"one millisecond before epoch", -1, "1969-12-31T23:59:59Z"},
		{"known mid date", 946684800000, "2000-01-01T00:00:00Z"},
		{"leap year feb 29", 1709210096000, "2024-02-29T12:34:56Z"},
		{"same second floors", 1709210096999, "2024-02-29T12:34:56Z"},
		{"day boundary", 86400000 - 1, "1970-01-01T23:59:59Z"},
		{"lower saturation", -62135596800001, "0001-01-01T00:00:00Z"},
		{"min int64 saturates low", -9223372036854775807 - 1, "0001-01-01T00:00:00Z"},
		{"upper saturation", 253402300800000, "9999-12-31T23:59:59Z"},
		{"max int64 saturates high", 9223372036854775807, "9999-12-31T23:59:59Z"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatMillisUTC(tc.ms)
			if got != tc.want {
				t.Fatalf("formatMillisUTC(%d) = %q, want %q", tc.ms, got, tc.want)
			}
			if len(got) != 20 || got[4] != '-' || got[7] != '-' ||
				got[10] != 'T' || got[13] != ':' || got[16] != ':' ||
				got[19] != 'Z' {
				t.Fatalf("formatMillisUTC(%d) = %q, not the fixed YYYY-MM-DDTHH:MM:SSZ shape", tc.ms, got)
			}
		})
	}
}

// TestToTimeStrMethod exercises the verb end to end through the interpreter's
// type-directed dispatch, including a negative receiver and the saturation
// edges. The C differential fixture pins the same values against the backend.
func TestToTimeStrMethod(t *testing.T) {
	const src = `fn main(out: PrintCapability) -> Int
{
  let epoch = 0
  let leap = 1709210096000
  let pre = 0 - 1000
  let low = 0 - 9223372036854775807 - 1
  let high = 9223372036854775807
  let _ = out.print(epoch.to_time_str())
  let _ = out.print(leap.to_time_str())
  let _ = out.print(pre.to_time_str())
  let _ = out.print(low.to_time_str())
  let _ = out.print(high.to_time_str())
  0
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	want := "" +
		"1970-01-01T00:00:00Z\n" +
		"2024-02-29T12:34:56Z\n" +
		"1969-12-31T23:59:59Z\n" +
		"0001-01-01T00:00:00Z\n" +
		"9999-12-31T23:59:59Z\n"
	if res.out != want {
		t.Fatalf("stdout =\n%q\nwant\n%q", res.out, want)
	}
}
