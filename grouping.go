package main

import (
	"sort"
	"time"
)

const defaultBurstSpan = 1.0
const defaultAdjacentGap = 1.0

// Camera sequence markers take precedence. Without a sequence counter the
// first-to-last duration is the hard limit; adjacent gap and cadence can split
// sooner, never chain the window past that limit.
func groupsFor(photos map[string]*Photo, span float64, adjacentOption ...float64) []Group {
	adjacent := defaultAdjacentGap
	if len(adjacentOption) > 0 && adjacentOption[0] > 0 {
		adjacent = adjacentOption[0]
	}
	list := make([]*Photo, 0, len(photos))
	for _, p := range photos {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Time.Equal(list[j].Time) {
			return list[i].Name < list[j].Name
		}
		return list[i].Time.Before(list[j].Time)
	})
	groups := []Group{}
	for _, p := range list {
		split := len(groups) == 0
		if !split {
			last := groups[len(groups)-1].Photos
			prev := last[len(last)-1]
			first := last[0]
			delta := p.Time.Sub(prev.Time).Seconds()
			split = p.TimeSource != prev.TimeSource || p.Model != prev.Model
			a, b := prev.Sequence, p.Sequence
			if !split {
				switch {
				case a.Mode == "single" || b.Mode == "single" || a.Mode == "other" || b.Mode == "other":
					split = true
				case a.Source != "" && b.Source != "" && a.Source != b.Source:
					split = true
				case a.Source == "olympus" && b.Source == "olympus" && a.Mode == "continuous" && b.Mode == "continuous" && a.Shot > 0 && b.Shot > 0:
					// A reset starts another shutter release; gaps in shot numbers are
					// allowed because a folder may contain only part of a sequence.
					split = b.Shot <= a.Shot || delta > 30
				default:
					split = p.Time.Sub(first.Time).Seconds() > span || delta > adjacent || cadenceBreak(last, p)
				}
			}
		}
		if split {
			groups = append(groups, Group{ID: p.ID, Photos: []*Photo{p}})
		} else {
			g := &groups[len(groups)-1]
			g.Photos = append(g.Photos, p)
			g.Burst = true
		}
	}
	return groups
}
func cadenceBreak(last []*Photo, next *Photo) bool {
	if len(last) < 3 {
		return false
	}
	// Whole-second EXIF quantizes real burst intervals to 0/1 seconds. It
	// cannot establish a useful cadence, so only use the absolute thresholds.
	precise := next.Time.Nanosecond() != 0
	gaps := []float64{}
	for i, p := range last {
		precise = precise || p.Time.Nanosecond() != 0
		if i > 0 {
			d := p.Time.Sub(last[i-1].Time).Seconds()
			if d > 0 {
				gaps = append(gaps, d)
			}
		}
	}
	if !precise || len(gaps) < 2 {
		return false
	}
	sort.Float64s(gaps)
	median := gaps[len(gaps)/2]
	threshold := 3 * median
	if threshold < .15 {
		threshold = .15
	}
	return next.Time.Sub(last[len(last)-1].Time) > time.Duration(threshold*float64(time.Second))
}
