package metrics

import "testing"

func TestDaysUntilTheDiskIsFull(t *testing.T) {
	const gb, day = 1 << 30, 24 * 60 * 60 * 1000
	line := func(used ...uint64) (out []Sample) {
		for i, u := range used {
			out = append(out, Sample{At: int64(i) * day, DiskUsed: u * gb})
		}
		return out
	}
	for name, c := range map[string]struct {
		points []Sample
		want   int
	}{
		"grows by two a day":      {line(10, 12, 14, 16, 18, 20), 10},
		"too few days":            {line(10, 12, 14, 16), 0},
		"stays":                   {line(10, 10, 10, 10, 10, 10), 0},
		"shrinks":                 {line(20, 18, 16, 14, 12, 10), 0},
		"one big file":            {line(10, 10, 40, 40, 40, 40, 40), 0},
		"slower than anyone asks": {line(100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 101), 0},
		"days without a value":    {append(line(10, 0, 12), line(0, 0, 0, 13, 14, 15, 16)[3:]...), 20},
	} {
		if got := daysLeft(c.points, 20*gb); got != c.want {
			t.Errorf("%s: %d days, want %d", name, got, c.want)
		}
	}
}
