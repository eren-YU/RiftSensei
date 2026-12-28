package riotclient

import (
	"math"
	"sort"
	"strconv"

	"riftsensei/internal/contracts"
)

// AnchorPoint represents a time-stamped spatial anchor for a participant along Summoner's Rift.
// Anchors combine sparse 60s LCU/SGP frame positions with high-resolution event coordinates
// (kills, assists, wards, elite monsters, towers, and reachable fountain recalls).
type AnchorPoint struct {
	TimeSec   float64
	X         float64
	Y         float64
	FromEvent bool
	IsDeath   bool
	IsRecall  bool
}

type circleBlocker struct {
	x float64
	y float64
	r float64
}

// riftBlockers models major solid terrain walls (Baron/Dragon pit backs and thick mid-jungle cliffs)
// so sparse cross-jungle segments arc gently around navigable river/lane waypoints instead of sliding
// straight through impassable rock.
var riftBlockers = []circleBlocker{
	{x: 4550, y: 10850, r: 580}, // Baron pit north-west back wall
	{x: 10400, y: 4000, r: 580}, // Dragon pit south-east back wall
	{x: 5600, y: 6900, r: 420},  // Blue-side mid/river raptor cliff
	{x: 9400, y: 8100, r: 420},  // Red-side mid/river raptor cliff
	{x: 4000, y: 8800, r: 420},  // Blue-side upper river rock
	{x: 11000, y: 6200, r: 420}, // Red-side lower river rock
}

type riftWaypoint struct {
	x float64
	y float64
}

// navigableWaypoints lie in open lane corridors, river mouths, and jungle quadrant hubs.
var navigableWaypoints = []riftWaypoint{
	{1600, 1600},   // Blue base exit
	{13400, 13400}, // Red base exit
	{2600, 12400},  // Top lane corner
	{12400, 2600},  // Bot lane corner
	{5200, 9900},   // Baron pit river mouth
	{9650, 4850},   // Dragon pit river mouth
	{6100, 9100},   // Upper mid river
	{8900, 5900},   // Lower mid river
	{7500, 7500},   // Center mid lane
	{3800, 7600},   // Blue wolves hub
	{7200, 3600},   // Blue bot jungle hub
	{7800, 11400},  // Red top jungle hub
	{11200, 7400},  // Red wolves hub
	{6200, 11800},  // Top river brush
	{8800, 3200},   // Bot river brush
}

// BuildEventAnchors merges sparse raw frame positions with spatial event coordinates
// to produce sorted, deduplicated per-participant anchor tracks.
func BuildEventAnchors(
	frames []rawFrame,
	events []contracts.MatchEvent,
	participants []contracts.ParticipantInfo,
	sideByID map[int]string,
	deathIntervals map[int][]deathSpan,
) map[int][]AnchorPoint {
	tracks := make(map[int][]AnchorPoint, len(participants))

	// 1. Seed raw 60s frame positions.
	for _, f := range frames {
		tSec := float64(f.Timestamp) / 1000.0
		for k, pf := range f.ParticipantFrames {
			pid := pf.ParticipantID
			if pid == 0 {
				pid, _ = strconv.Atoi(k)
			}
			if pid <= 0 || pf.Position == nil {
				continue
			}
			if pf.Position.X == 0 && pf.Position.Y == 0 {
				continue
			}
			tracks[pid] = append(tracks[pid], AnchorPoint{
				TimeSec: tSec,
				X:       clamp(pf.Position.X, 0, 15000),
				Y:       clamp(pf.Position.Y, 0, 15000),
			})
		}
	}

	// 2. Insert event-anchored coordinates (kills, assists, objectives, wards, towers).
	for _, ev := range events {
		if ev.X <= 0 && ev.Y <= 0 {
			continue
		}
		ex := clamp(ev.X, 0, 15000)
		ey := clamp(ev.Y, 0, 15000)
		ts := float64(ev.TimestampSec)

		if ev.ActorId > 0 {
			tracks[ev.ActorId] = append(tracks[ev.ActorId], AnchorPoint{
				TimeSec:   ts,
				X:         ex,
				Y:         ey,
				FromEvent: true,
			})
		}
		if ev.Type == "KILL" {
			if ev.TargetId > 0 {
				tracks[ev.TargetId] = append(tracks[ev.TargetId], AnchorPoint{
					TimeSec:   ts,
					X:         ex,
					Y:         ey,
					FromEvent: true,
					IsDeath:   true,
				})
			}
			// Slightly fan assisters around the skirmish point so icons remain distinguishable.
			for idx, aid := range ev.Assisters {
				if aid <= 0 || aid == ev.ActorId || aid == ev.TargetId {
					continue
				}
				angle := float64(idx) * (2.0 * math.Pi / float64(maxInt(1, len(ev.Assisters))))
				ox := clamp(ex+math.Cos(angle)*180.0, 0, 15000)
				oy := clamp(ey+math.Sin(angle)*180.0, 0, 15000)
				tracks[aid] = append(tracks[aid], AnchorPoint{
					TimeSec:   ts,
					X:         ox,
					Y:         oy,
					FromEvent: true,
				})
			}
		}
	}

	// 3. Add fountain respawn anchors at end of deaths and physically reachable recall anchors for item purchases.
	for _, p := range participants {
		pid := p.ParticipantId
		bx, by := blueBaseX, blueBaseY
		if sideByID[pid] == "red" {
			bx, by = redBaseX, redBaseY
		}

		// Ensure deaths release cleanly at fountain when respawning.
		for _, d := range deathIntervals[pid] {
			tracks[pid] = append(tracks[pid], AnchorPoint{
				TimeSec:   d.startSec,
				X:         clamp(d.x, 0, 15000),
				Y:         clamp(d.y, 0, 15000),
				FromEvent: true,
				IsDeath:   true,
			})
			tracks[pid] = append(tracks[pid], AnchorPoint{
				TimeSec:   d.endSec,
				X:         bx,
				Y:         by,
				FromEvent: true,
				IsRecall:  true,
			})
		}

		// Insert a fountain recall anchor on shop purchases ONLY when:
		//   - player is alive at that timestamp (shopping while dead happens in gray screen!)
		//   - item cost >= 300g
		//   - moving to fountain is physically plausible given adjacent frame positions
		sort.SliceStable(tracks[pid], func(i, j int) bool {
			return tracks[pid][i].TimeSec < tracks[pid][j].TimeSec
		})
		baseAnchors := tracks[pid]
		for _, ie := range p.ItemEvents {
			ts := float64(ie.TimestampSec)
			if ts < 15 || ie.Cost < 300 {
				continue
			}
			if isDeadAt(deathIntervals[pid], ts) {
				continue
			}
			if isPhysicallyReachableRecall(baseAnchors, ts, bx, by) {
				tracks[pid] = append(tracks[pid], AnchorPoint{
					TimeSec:   ts,
					X:         bx,
					Y:         by,
					FromEvent: true,
					IsRecall:  true,
				})
			}
		}
	}

	// 4. Sort and deduplicate near-simultaneous anchors (within 1.5s), keeping highest priority.
	for pid, list := range tracks {
		if len(list) == 0 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool {
			if math.Abs(list[i].TimeSec-list[j].TimeSec) < 0.001 {
				return anchorPriority(list[i]) > anchorPriority(list[j])
			}
			return list[i].TimeSec < list[j].TimeSec
		})
		dedup := list[:0]
		for _, a := range list {
			if len(dedup) > 0 && math.Abs(a.TimeSec-dedup[len(dedup)-1].TimeSec) < 1.5 {
				if anchorPriority(a) > anchorPriority(dedup[len(dedup)-1]) {
					dedup[len(dedup)-1] = a
				}
				continue
			}
			dedup = append(dedup, a)
		}
		tracks[pid] = dedup
	}

	return tracks
}

// SampleTrajectory computes the champion's terrain-smoothed (x, y) coordinate at tSec
// across its sorted anchor track.
func SampleTrajectory(anchors []AnchorPoint, tSec float64) (float64, float64, bool) {
	n := len(anchors)
	if n == 0 {
		return 0, 0, false
	}
	if tSec <= anchors[0].TimeSec {
		return anchors[0].X, anchors[0].Y, true
	}
	if tSec >= anchors[n-1].TimeSec {
		return anchors[n-1].X, anchors[n-1].Y, true
	}

	hi := sort.Search(n, func(i int) bool {
		return anchors[i].TimeSec >= tSec
	})
	lo := hi - 1
	if lo < 0 {
		lo = 0
	}
	a0, a1 := anchors[lo], anchors[hi]
	dt := a1.TimeSec - a0.TimeSec
	if dt <= 0.001 {
		return a1.X, a1.Y, true
	}
	alpha := clamp((tSec-a0.TimeSec)/dt, 0, 1)

	// Short segments or segments that stay open use crisp direct interpolation.
	x, y := bendThroughWaypoints(a0.X, a0.Y, a1.X, a1.Y, alpha)
	return clamp(x, 0, 15000), clamp(y, 0, 15000), true
}

// bendThroughWaypoints applies gentle quadratic Bezier curvature around a navigable
// river/lane waypoint whenever a long direct segment cuts across a solid jungle cliff or pit back wall.
func bendThroughWaypoints(x0, y0, x1, y1, alpha float64) (float64, float64) {
	segLen := math.Hypot(x1-x0, y1-y0)
	if segLen < 1800 {
		return lerp(x0, x1, alpha), lerp(y0, y1, alpha)
	}

	blocker, blocked := findBlockingTerrain(x0, y0, x1, y1)
	if !blocked {
		return lerp(x0, x1, alpha), lerp(y0, y1, alpha)
	}

	wp, ok := pickBestDetourWaypoint(x0, y0, x1, y1, blocker)
	if !ok {
		return lerp(x0, x1, alpha), lerp(y0, y1, alpha)
	}

	// Blend control point subtly between straight midpoint and detour waypoint so movement feels natural.
	midX, midY := (x0+x1)*0.5, (y0+y1)*0.5
	ctrlX := lerp(midX, wp.x, 0.85)
	ctrlY := lerp(midY, wp.y, 0.85)

	// Quadratic Bezier: B(t) = (1-t)^2 P0 + 2(1-t)t P1 + t^2 P2
	inv := 1.0 - alpha
	bx := inv*inv*x0 + 2.0*inv*alpha*ctrlX + alpha*alpha*x1
	by := inv*inv*y0 + 2.0*inv*alpha*ctrlY + alpha*alpha*y1
	return bx, by
}

func findBlockingTerrain(x0, y0, x1, y1 float64) (circleBlocker, bool) {
	for _, b := range riftBlockers {
		// Ignore blockers that already enclose an endpoint (e.g. an anchor pinned right next to a pit wall).
		if math.Hypot(x0-b.x, y0-b.y) < b.r*0.95 || math.Hypot(x1-b.x, y1-b.y) < b.r*0.95 {
			continue
		}
		if pointToSegmentDist(b.x, b.y, x0, y0, x1, y1) < b.r {
			return b, true
		}
	}
	return circleBlocker{}, false
}

func pickBestDetourWaypoint(x0, y0, x1, y1 float64, blocker circleBlocker) (riftWaypoint, bool) {
	direct := math.Hypot(x1-x0, y1-y0)
	bestScore := math.MaxFloat64
	var best riftWaypoint
	found := false

	for _, wp := range navigableWaypoints {
		// Candidate must clear the blocker comfortably.
		if math.Hypot(wp.x-blocker.x, wp.y-blocker.y) < blocker.r*1.15 {
			continue
		}
		d := math.Hypot(wp.x-x0, wp.y-y0) + math.Hypot(x1-wp.x, y1-wp.y)
		// Reject wild detours that more than double travel distance.
		if d > direct*2.05 {
			continue
		}
		// Penalize waypoints whose sub-segments still clip the blocker.
		penalty := 0.0
		if pointToSegmentDist(blocker.x, blocker.y, x0, y0, wp.x, wp.y) < blocker.r {
			penalty += 2500
		}
		if pointToSegmentDist(blocker.x, blocker.y, wp.x, wp.y, x1, y1) < blocker.r {
			penalty += 2500
		}
		score := d + penalty
		if score < bestScore {
			bestScore = score
			best = wp
			found = true
		}
	}
	return best, found
}

func pointToSegmentDist(px, py, x0, y0, x1, y1 float64) float64 {
	dx, dy := x1-x0, y1-y0
	lenSq := dx*dx + dy*dy
	if lenSq == 0 {
		return math.Hypot(px-x0, py-y0)
	}
	t := clamp(((px-x0)*dx+(py-y0)*dy)/lenSq, 0, 1)
	cx, cy := x0+t*dx, y0+t*dy
	return math.Hypot(px-cx, py-cy)
}

func isPhysicallyReachableRecall(anchors []AnchorPoint, ts, bx, by float64) bool {
	if len(anchors) == 0 {
		return false
	}
	// Find surrounding anchors around ts.
	hi := sort.Search(len(anchors), func(i int) bool {
		return anchors[i].TimeSec >= ts
	})
	if hi == 0 || hi >= len(anchors) {
		return false
	}
	prev, next := anchors[hi-1], anchors[hi]
	// Don't double-insert if an anchor is already right at fountain.
	if math.Hypot(prev.X-bx, prev.Y-by) < 1200 || math.Hypot(next.X-bx, next.Y-by) < 1200 {
		return false
	}
	dtAfter := next.TimeSec - ts
	if dtAfter < 1.0 {
		return false
	}
	// Allow recall anchor only if player could plausibly walk out from fountain by the next frame (~480 u/s max w/ Homeguard/boots).
	distFromBase := math.Hypot(next.X-bx, next.Y-by)
	maxOutTravel := 480.0 * dtAfter
	return distFromBase <= maxOutTravel
}

func isDeadAt(spans []deathSpan, ts float64) bool {
	for _, d := range spans {
		if ts >= d.startSec && ts < d.endSec {
			return true
		}
	}
	return false
}

func anchorPriority(a AnchorPoint) int {
	if a.IsDeath {
		return 3
	}
	if a.IsRecall {
		return 2
	}
	if a.FromEvent {
		return 1
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
