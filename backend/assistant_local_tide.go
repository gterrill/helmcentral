package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// localTideRadiusM is how near the boat a place asked about must be for the
// boat's own tide calibration to speak for it. A marina's named position is not
// the berth's, and the tide's timing does not change across one marina.
const localTideRadiusM = 500

// assistantLocalTide is get_tides' local_tide block: the local tide calibration
// (ADR 0274) at the boat's own berth or anchorage.
type assistantLocalTide struct {
	Ready bool `json:"ready"`
	// TideMinutesLater is how many minutes later the tide here runs than the
	// station's, negative if earlier; TidePercentOfStation is how much of the
	// station's range the water here runs.
	TideMinutesLater     *int     `json:"tide_minutes_later,omitempty"`
	TidePercentOfStation *float64 `json:"tide_percent_of_station,omitempty"`
	// TideMinutesLaterMin and Max span TideMinutesLater over every offset the
	// readings cannot rule out.
	TideMinutesLaterMin *int `json:"tide_minutes_later_min,omitempty"`
	TideMinutesLaterMax *int `json:"tide_minutes_later_max,omitempty"`
	// DirectionHere is whether the tide at the boat is Rising or Falling now; the
	// result's now block is the station's.
	DirectionHere   string   `json:"direction_here,omitempty"`
	HoursOfReadings *float64 `json:"hours_of_readings,omitempty"`
	NotReadyWhy     string   `json:"not_ready_why,omitempty"`
	// HereTimesLeftOut says why the extremes carry no here_time although the
	// calibration is ready.
	HereTimesLeftOut string `json:"here_times_left_out,omitempty"`
	// PlaceUnchecked is set when the boat's state could not be read, so the place
	// asked about may or may not be where the boat lies. It words the reading.
	PlaceUnchecked bool `json:"-"`
}

func localTideUnread(why string) *assistantLocalTide {
	return &assistantLocalTide{NotReadyWhy: "the local calibration could not be read: " + why}
}

// localTideAt is the calibration for a get_tides call about (lat, lon) that
// resolved st. It is nil when there is none to speak of: calibration is not
// wired, the boat is neither anchored, moored nor under a watch, has no usable
// position or is elsewhere, or the calibrator holds nothing for this stay. A
// check that fails is said in the block, and get_tides keeps its station times.
// If it is the boat's state that cannot be read, the block does not say the
// place is the boat's.
func (d assistantToolDeps) localTideAt(ctx context.Context, lat, lon float64, st assistantResolvedTideStation) *assistantLocalTide {
	if d.calibrateLowWater == nil || d.vesselState == nil {
		return nil
	}
	state, err := d.vesselState()
	if err != nil {
		// Without the boat's position nothing ties the place asked about to it.
		return &assistantLocalTide{PlaceUnchecked: true, NotReadyWhy: "the boat's state could not be read (" + firstErrorLine(err) +
			"), so it could not be checked whether this is the boat's own berth or anchorage"}
	}
	var watch anchorWatchData
	var watchSet bool
	loadErr := ""
	if d.anchorWatch != nil {
		watch, watchSet, loadErr = d.anchorWatch()
		watchSet = watchSet && loadErr == ""
	}
	boatLat, boatLon, noPosition := boatPosition(state)
	if noPosition != "" || haversineMeters(lat, lon, boatLat, boatLon) > localTideRadiusM {
		return nil
	}
	// A watch still set where the boat no longer is holds that place's
	// calibration, not this one's.
	if watchSet && haversineMeters(boatLat, boatLon, watch.Lat, watch.Lon) > localTideRadiusM {
		return nil
	}
	if !lowWaterApplies(state, watchSet) {
		if loadErr != "" {
			return localTideUnread(loadErr)
		}
		return nil
	}
	if d.tileTide == nil || d.anchorSettings == nil {
		return localTideUnread("the low-water check is not wired")
	}
	res, err := d.lowWaterCheckFor(ctx, state, watch, watchSet, d.now())
	if err != nil {
		return localTideUnread(firstErrorLine(err))
	}
	// With no verdict the calibrator is never asked, so say what stopped it.
	if res.Status == lowWaterUnknown {
		why := lowWaterWhy[res.Reason]
		if res.Detail != "" {
			why += " (" + res.Detail + ")"
		}
		return localTideUnread(why)
	}
	cal := res.Calibration
	if cal == nil {
		if loadErr != "" {
			return localTideUnread(loadErr)
		}
		return nil
	}
	out := &assistantLocalTide{Ready: cal.Ready, HoursOfReadings: floatPtr(cal.HoursOfReadings)}
	if !cal.Ready {
		out.NotReadyWhy = calibrationWhy(cal.NotReady, cal.StationIsPoint)
		if cal.NotReadyDetail != "" {
			out.NotReadyWhy += " (" + cal.NotReadyDetail + ")"
		}
		return out
	}
	// The search ran out before the timing was found. The minutes and the share of
	// the range fitted with them are then no measurement, and stay out.
	if cal.TimingAtLimit == "" {
		out.TideMinutesLater = cal.TideMinutesLater
		if cal.K != nil {
			out.TidePercentOfStation = floatPtr(roundTo(*cal.K*100, 0))
		}
		out.TideMinutesLaterMin, out.TideMinutesLaterMax = cal.TideMinutesLaterMin, cal.TideMinutesLaterMax
	}
	// The minutes are measured against one prediction, so they are added to no
	// other's. A position's id is its rounded position, which can differ across
	// one marina, so for a model the provider alone has to match.
	sameTide := cal.Source == tideCalSourceID(st.providerID, st.info.ID)
	if cal.StationIsPoint {
		sameTide = st.followsPos && strings.HasPrefix(cal.Source, tideCalSourceID(st.providerID, ""))
	}
	if !sameTide {
		against := cal.StationName
		switch {
		case cal.StationIsPoint:
			against = "another tide model"
		case against == "":
			against = "an unnamed station"
		case against == st.info.Name:
			against = "a different prediction for " + against
		}
		out.HereTimesLeftOut = fmt.Sprintf("the calibration is measured against %s, not the tide given here (%s)", against, st.info.Name)
		return out
	}
	if cal.TimingAtLimit != "" {
		out.HereTimesLeftOut = timingLeftOutWhy(cal)
		return out
	}
	// The check works the direction out from the local high and low. With no
	// local high it keeps the station's, which is not passed off as the boat's.
	if cal.HighTideTime != "" {
		out.DirectionHere = res.TideDirection
	}
	return out
}

// timingLeftOutWhy is what the readings do say of the timing when the search ran
// out before it was found.
func timingLeftOutWhy(cal *lowWaterCalibration) string {
	source := "the station's"
	if cal.StationIsPoint {
		source = "the tide model's"
	}
	if cal.TimingAtLimit != tideTimingAtLimit {
		return "the readings do not settle yet how far the tide here runs from " + source
	}
	// The nearest offset the readings allow is all they rule on.
	least, way := *cal.TideMinutesLaterMin, "later"
	if *cal.TideMinutesLater < 0 {
		least, way = -*cal.TideMinutesLaterMax, "earlier"
	}
	return fmt.Sprintf("the tide here runs at least %d minutes %s than %s, and its exact timing is not known", least, way, source)
}

// minutesLaterHere is how long after the station's the tide turns at the boat,
// and whether t gives times here at all.
func minutesLaterHere(t *assistantLocalTide) (time.Duration, bool) {
	if t == nil || !t.Ready || t.HereTimesLeftOut != "" || t.TideMinutesLater == nil {
		return 0, false
	}
	return time.Duration(*t.TideMinutesLater) * time.Minute, true
}
