package metrics

import (
	"context"
	"log/slog"
	"math"
	"time"
)

const (
	forecastDays  = 28
	forecastLeast = 5   // days with measurements before anything is said about the future
	forecastFar   = 180 // more days than this are no news
)

// DiskFull tells how full the disk with the data is, and in how many days it will be full when it goes on growing
// like in the last weeks. days is 0 when it does not grow, or when nobody can say yet.
func (s *Service) DiskFull(ctx context.Context) (percent, days int) {
	r, ok := s.Reading()
	if !ok || r.DiskTotal == 0 {
		return 0, 0
	}
	percent = int(math.Round(float64(r.DiskUsed) / float64(r.DiskTotal) * 100))
	const day = 24 * 60 * 60
	points, err := s.rows(ctx, "", 900, day, s.now().Add(-forecastDays*24*time.Hour).UnixMilli())
	if err != nil {
		slog.Warn("disk forecast not made", "err", err)
		return percent, 0
	}
	return percent, daysLeft(points, float64(r.DiskTotal)-float64(r.DiskUsed))
}

// daysLeft lays a line through one value a day. A single big file is no growth, so the second half of the time has to
// grow as well.
func daysLeft(points []Sample, room float64) int {
	var used []Sample
	for _, p := range points {
		if p.DiskUsed > 0 { // 0 = not measured
			used = append(used, p)
		}
	}
	if len(used) < forecastLeast || room <= 0 {
		return 0
	}
	all, late := slope(used), slope(used[len(used)/2:])
	if all <= 0 || late <= 0 {
		return 0
	}
	days := math.Ceil(room / min(all, late))
	if days > forecastFar {
		return 0
	}
	return int(days)
}

// slope is the growth in bytes a day.
func slope(points []Sample) float64 {
	const day = float64(24 * 60 * 60 * 1000)
	var x, y, xy, xx float64
	n := float64(len(points))
	for _, p := range points {
		a, b := float64(p.At-points[0].At)/day, float64(p.DiskUsed)
		x, y, xy, xx = x+a, y+b, xy+a*b, xx+a*a
	}
	under := n*xx - x*x
	if under == 0 {
		return 0
	}
	return (n*xy - x*y) / under
}
