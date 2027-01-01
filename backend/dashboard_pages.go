package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

var validDashboardWidgetIDs = map[string]bool{
	"vessel":              true,
	"wind":                true,
	"depth-tide":          true,
	"position":            true,
	"today-now":           true,
	"anchor-watch":        true,
	"tanks":               true,
	"route":               true,
	"nearby-vessels":      true,
	"battery-power":       true,
	"solar":               true,
	"alternator":          true,
	"generator":           true,
	"hot-water":           true,
	"security-alarm":      true,
	"autopilot":           true,
	"clock":               true,
	"current-conditions":  true,
	"forecast-conditions": true,
	"water-current":       true,
	"rain-radar":          true,
}

// Widget ids that existed in a previous release and have been retired. Saved
// pages are stripped of them on load and rewritten, so a stale id can never
// fail validateDashboardWidgets on the next PATCH. See ADR 0047.
//
// forecast-days and sea-state (ADR 0125) were merged into one
// forecast-conditions tile; the boat's own "Wall: Conditions" page still
// held both ids and 400'd on every PATCH until they landed here.
var retiredDashboardWidgetIDs = map[string]bool{
	"rode-scope":    true,
	"forecast-days": true,
	"sea-state":     true,
	// The Radar Targets tile left with the radar integration (ADR 0270).
	"radar-targets": true,
	// The CZone Switches tile was removed (ADR 0312).
	"czone-switches": true,
}

const dashboardLayoutMaxCoord = 1000

// equipmentIDMaxLen bounds an equipment item id stored on a tile.
const equipmentIDMaxLen = 64

// Embed widgets (ADR 0031) are the one widget type that can appear more than
// once on a page, so their id carries a per-instance token: "embed:<token>".
// The token only needs to be unique within a page — it is a layout key, not a
// secret — which is why the frontend mints it without crypto.randomUUID (that
// API is secure-context-only and undefined over plain HTTP on a boat LAN).
const embedWidgetIDPrefix = "embed:"

// Gauge widgets (ADR 0039) are the second multi-instance widget type, following
// exactly the precedent ADR 0031 set for embeds: a per-instance token in the id
// and per-instance config riding on the layout item.
const gaugeWidgetIDPrefix = "gauge:"

const (
	gaugeLabelMaxLen = 48
	gaugePathMaxLen  = 256
)

// Display kinds a gauge can render as.
var validGaugeDisplays = map[string]bool{
	"numeric": true, "radial": true, "bar": true, "lamp": true, "trend": true,
}

var validGaugeRingStyles = map[string]bool{"": true, "plain": true, "instrument": true}
var validGaugeReadouts = map[string]bool{"": true, "below": true, "inside": true}

// Gauge groups (ADR 0049) are the third multi-instance widget type. A group is
// a named cluster of gauges in one tile — "Port" holding RPM, oil pressure and
// exhaust temperature — built once and then duplicated for the other engine.
const gaugeGroupWidgetIDPrefix = "gauge-group:"

const (
	gaugeGroupTitleMaxLen = 48
	gaugeGroupMaxGauges   = 12
	gaugeGroupMaxColumns  = 4
)

// dashboardGaugeGroupConfig reuses dashboardGaugeConfig unchanged, so the
// per-gauge validation and the bound-path walker are shared, not forked.
// Lamp strips (ADR 0052) are the fourth multi-instance widget: a dense row of
// indicator lamps plus an optional CHK rollup, pinned to each page the way
// N2KView's indicator ribbon is repeated across every display.
const lampStripWidgetIDPrefix = "lamps:"

const (
	lampStripMaxLamps    = 16
	lampStripLabelMaxLen = 12
	lampStripGroupMaxLen = 16
)

// lampIconNames mirrors frontend/src/lib/lamp-icons.ts. A closed set, so a
// saved ribbon can never name an icon the renderer does not have.
var lampIconNames = map[string]bool{
	"engine": true, "generator": true, "plug": true, "inverter": true,
	"alternator": true, "battery": true, "fridge": true, "thermometer": true,
	"droplet": true, "watermaker": true, "bilge": true, "flame": true,
	"lightbulb": true, "anchor": true, "navlight": true, "generic": true,
}

type dashboardLamp struct {
	// Path is a SignalK path read directly, for a single-instance signal (a
	// bilge float, a fault line). A lamp for something with several instances
	// (an engine, the generator, an alternator) names its equipment item and a
	// suffix instead, and the path is worked out from the item's source
	// (ADR 0187). Exactly one of the two forms is set.
	Path        string `json:"path"`
	EquipmentID string `json:"equipmentId,omitempty"`
	Suffix      string `json:"suffix,omitempty"`
	// SourceGroup names which of the item's sources the suffix is read under, such
	// as "ac" for a generator's AC meter. Empty reads the item's own source. Not
	// the lamp's Group, which is its heading.
	SourceGroup string `json:"sourceGroup,omitempty"`
	Label       string `json:"label"`
	// Invert lights the lamp when the value is zero or absent, for a signal
	// whose healthy state is "off" (a bilge float, a fault line).
	Invert bool `json:"invert,omitempty"`
	// Icon is a name from the ribbon's icon set; inferred from the path when unset.
	Icon string `json:"icon,omitempty"`
	// Group is a short operator label; consecutive lamps sharing one render
	// under a single heading.
	Group string `json:"group,omitempty"`
}

type dashboardLampStripConfig struct {
	Title string          `json:"title"`
	Lamps []dashboardLamp `json:"lamps"`
	// ShowCheck appends the CHK rollup, coloured by the worst active alarm.
	ShowCheck bool `json:"showCheck,omitempty"`
}

// Engine clusters (ADR 0054) are the fifth multi-instance widget: a ticked ring
// with the primary reading inside it and mask-cut cards in the corners, the
// layout wind-tile.tsx established and a marine MFD uses.
const clusterWidgetIDPrefix = "cluster:"

const (
	clusterMaxCorners = 4
	// One reading per corner card and two tanks on the fuel fan (Engine
	// Cluster v2): a cap above what is drawn would accept a config the tile
	// silently ignores.
	clusterMaxCornerRows = 1
	clusterMaxFuelBars   = 2
)

// Which edge of the tile the fuel rail sits on, not which side of the boat the
// tanks are. A starboard cluster laid out on the left of a page wants its rail
// on the left; the tanks' side is carried by their paths and the tile's title.
var validClusterFuelSides = map[string]bool{"left": true, "right": true}

// POI map widgets (ADR 0091 phase 3b) are the sixth multi-instance widget: a
// map of points of interest near the vessel, following the same
// <kind>:<token> id scheme every other multi-instance widget uses.
const poiMapWidgetIDPrefix = "poi-map:"

// Range and category bounds are not redeclared here: they are poiRadiusNmMin,
// poiRadiusNmMax and poiCategoryIDs/isValidPOICategory in poi_providers.go,
// the same package, so a widget config that validates here can never be
// rejected by the GET /api/poi request it goes on to drive.
var validPoiMapLayouts = map[string]bool{"map": true, "split": true}

// Bounds for the split layout's ranked-list summary cycle; mirrors
// POI_MAP_SUMMARY_CYCLE_SECONDS_MIN/MAX in frontend/src/lib/dashboard-widgets.ts.
const (
	poiMapSummaryCycleSecondsMin = 3
	poiMapSummaryCycleSecondsMax = 120
)

var validPageSkins = map[string]bool{"": true, "default": true, "instrument": true}

// Display assignment fields (ADR 0089, superseded in part by ADR 0110) turn
// an ordinary page into one that can appear in a wall display's rotation at
// /display/<slug>: a display id, how long the page shows, and an optional
// condition. dwellSecondsMin/Max bound the duration to something a human
// will actually notice cycle; 5s is fast but visible, 3600s (an hour) is
// long enough that a page on a display with no duration would just mean
// "forever" by another name, which is what the zero value already means.
const (
	dwellSecondsMin = 5
	dwellSecondsMax = 3600
)

// Empty means "always" - an unset page needs no value, matching skin and
// hero's own empty-string-means-default convention. The explicit values
// mirror signalk-autostate's navigation.state vocabulary.
var validShowWhen = map[string]bool{"": true, "always": true, "anchored": true, "motoring": true, "sailing": true, "moored": true}

// validatePageDisplayFields holds the rules for the three display-assignment
// fields together, shared by create (an all-at-once body) and patch (a
// field-by-field rebuild, see patchDashboardPageHandler) so both fail closed
// the same way. displayExists is threaded through rather than read from
// package state directly so this function needs no lock of its own -
// callers already hold dashboardPagesMu (read or write) when they call it.
//
// dwell is validated whenever it is non-zero, independent of displayID: a
// stored duration that survives clearing the display (see patch's
// carry-forward comment) must already have been a valid one, and a caller
// setting dwell without also setting display_id in the same request should
// not be able to smuggle in a value that would be rejected the moment the
// page actually lands on a display.
func validatePageDisplayFields(displayID string, dwell int, when string, displayExists func(string) bool) string {
	if !validShowWhen[when] {
		return "unknown show_when condition: " + when
	}
	if dwell != 0 && (dwell < dwellSecondsMin || dwell > dwellSecondsMax) {
		return fmt.Sprintf("dwell_seconds must be between %d and %d", dwellSecondsMin, dwellSecondsMax)
	}
	if displayID != "" {
		if dwell == 0 {
			return "a page on a display requires dwell_seconds"
		}
		if !displayExists(displayID) {
			return "unknown display_id: " + displayID
		}
	}
	return ""
}

// heroWidgetExists reports whether hero is unset, or names a widget actually
// present in widgets. Shared by create and patch so both fail closed the same
// way (ADR 0072, following the precedent ADR 0060 set for skin).
func heroWidgetExists(hero string, widgets []dashboardLayoutItem) bool {
	if hero == "" {
		return true
	}
	for _, w := range widgets {
		if w.ID == hero {
			return true
		}
	}
	return false
}

// A closed set, mirroring CLUSTER_ICONS in frontend/src/lib/cluster-icons.ts.
// An allowlist rather than any lucide name, so a saved config can never point
// at a component that does not exist.
var validClusterIcons = map[string]bool{
	"":            true,
	"thermometer": true, "cog": true, "rabbit": true, "clock": true,
	"fuel": true, "gauge": true, "zap": true, "waves": true, "activity": true,
}

// dashboardClusterCorner is one corner card. Rows let a single card stack
// several readings, which is how the temperatures share one box.
type dashboardClusterCorner struct {
	Label string                 `json:"label"`
	Icon  string                 `json:"icon,omitempty"`
	Rows  []dashboardGaugeConfig `json:"rows"`
}

// dashboardClusterConfig reuses dashboardGaugeConfig for every slot, the same
// decision that made gauge groups cheap: zones, units and scales all work per
// slot with no new machinery.
type dashboardClusterConfig struct {
	// EquipmentID is the engine item the cluster shows (ADR 0187). Empty means
	// none is picked yet and the tile asks for one. Every slot below reads a
	// suffix of that item's source, and its zones come from the item's profile.
	EquipmentID string `json:"equipmentId,omitempty"`
	// Source is the SignalK source the tile read before any equipment was
	// picked (set by the conversion, cleared when equipment is chosen). Only the
	// zones the tile still holds use it, so their alarms keep running.
	Source string `json:"source,omitempty"`
	// Title overrides the item's name; empty shows the name.
	Title      string                   `json:"title"`
	Ring       dashboardGaugeConfig     `json:"ring"`
	Centre     dashboardGaugeConfig     `json:"centre"`
	CentreIcon string                   `json:"centreIcon,omitempty"`
	Corners    []dashboardClusterCorner `json:"corners,omitempty"`
	// Side is port or stbd: which way the tile is laid out. Empty is port.
	Side string `json:"side,omitempty"`
	// Arcs are the two temperature arcs in the dial's gap; Footer the cards
	// under it. A slot not set is absent, and the tile draws nothing for it.
	Arcs   *dashboardClusterArcs   `json:"arcs,omitempty"`
	Footer *dashboardClusterFooter `json:"footer,omitempty"`
	// Telltales is what a cluster held before Engine Cluster v2. Only
	// moveLegacyTelltales reads it (it moves the coolant and gearbox readings
	// onto the arcs and footer and clears it); a save that still carries one is
	// refused.
	Telltales []dashboardGaugeConfig `json:"telltales,omitempty"`
	// A fuel rail down one edge (ADR 0061). Every field the renderer reads has
	// to reach the struct below: the decoder drops unknown keys in silence, so
	// one left out is discarded on save and the rail renders its default.
	Fuel *dashboardClusterFuelRail `json:"fuel,omitempty"`
}

// dashboardClusterFuelBar is one tank, by the equipment item that owns its
// source (ADR 0187). Its level and capacity are that source's currentLevel and
// capacity, read as a ratio and a volume. Empty TankID is a bar with no tank
// picked yet.
type dashboardClusterFuelBar struct {
	TankID string `json:"tankId,omitempty"`
	Label  string `json:"label,omitempty"`
	// Source is the tank's SignalK source while no tank item is picked.
	Source string `json:"source,omitempty"`
	// Level and Capacity are the two paths a bar held before it named a tank.
	// Only the one-off conversion at startup reads them (it turns them into
	// TankID and clears them); a save that still carries one is refused.
	Level    *dashboardGaugeConfig `json:"level,omitempty"`
	Capacity *dashboardGaugeConfig `json:"capacity,omitempty"`
}

// dashboardClusterFuelRail is the curved bar gauge down one edge of the tile
// (ADR 0061).
type dashboardClusterFuelRail struct {
	Side string                    `json:"side"`
	Bars []dashboardClusterFuelBar `json:"bars"`
}

type dashboardGaugeGroupConfig struct {
	// EquipmentKind marks a group that shows one piece of equipment (ADR 0187):
	// the source group its item belongs to, such as "engine" or "alternator".
	// Its gauges then read suffixes of the item's source and take their zones
	// from the item's profile. Empty is a plain group of directly picked paths.
	EquipmentKind string `json:"equipmentKind,omitempty"`
	// EquipmentID is the item shown; empty until one is picked.
	EquipmentID string `json:"equipmentId,omitempty"`
	// Source is the SignalK source the group read before any equipment was
	// picked; see dashboardClusterConfig.Source.
	Source string `json:"source,omitempty"`
	// Title overrides the item's name; empty shows the name.
	Title   string                 `json:"title"`
	Columns *int                   `json:"columns,omitempty"`
	Hero    *int                   `json:"hero,omitempty"`
	Gauges  []dashboardGaugeConfig `json:"gauges"`
}

const (
	embedURLMaxLen   = 2048
	embedTitleMaxLen = 64
)

var embedWidgetTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

type dashboardLayoutItem struct {
	ID    string                `json:"id"`
	X     int                   `json:"x"`
	Y     int                   `json:"y"`
	W     int                   `json:"w"`
	H     int                   `json:"h"`
	Embed *dashboardEmbedConfig `json:"embed,omitempty"`
	Gauge *dashboardGaugeConfig `json:"gauge,omitempty"`
	// Present only on `gauge-group:` widgets; rejected on any other id.
	GaugeGroup *dashboardGaugeGroupConfig `json:"gaugeGroup,omitempty"`
	// Present only on `lamps:` widgets; rejected on any other id.
	Lamps *dashboardLampStripConfig `json:"lamps,omitempty"`
	// Present only on `cluster:` widgets; rejected on any other id.
	Cluster *dashboardClusterConfig `json:"cluster,omitempty"`
	// Present only on `poi-map:` widgets; rejected on any other id.
	PoiMap *dashboardPoiMapConfig `json:"poiMap,omitempty"`
	// Present only on `floorplan:` widgets; rejected on any other id.
	Floorplan *dashboardFloorplanConfig `json:"floorplan,omitempty"`
}

// dashboardGaugeConfig binds one widget to one SignalK path. Like the embed
// config it is per-instance and per-page, so it rides on the layout item.
// omitempty keeps existing dashboard-pages.json files byte-identical.
type dashboardGaugeConfig struct {
	Path string `json:"path"`
	// Suffix replaces Path on a slot of a tile that shows an equipment item:
	// the reading under the item's source, such as oilPressure or fuel.rate.
	Suffix string `json:"suffix,omitempty"`
	// SourceGroup names which of the item's sources the suffix is read under, such
	// as "ac" for a generator's AC meter. Empty reads the item's own source.
	SourceGroup string `json:"sourceGroup,omitempty"`
	// EquipmentID reads this slot from another item than the tile's own, for the
	// cluster's footer: the starter battery, the alternator and the exhaust are
	// different pieces of equipment from the engine. Empty reads the tile's item.
	EquipmentID string `json:"equipmentId,omitempty"`
	// ZoneIndex is the position in the id (zone:<tile>:<index>:<n>) of the zones
	// this slot still holds, when it is not where its position would put it. Set
	// only when a slot moves (a telltale onto an arc), so the alarm it already
	// raised keeps its id. Never sent by a client.
	ZoneIndex *int        `json:"zoneIndex,omitempty"`
	Label     string      `json:"label"`
	Display   string      `json:"display"`
	Quantity  string      `json:"quantity"`
	Unit      string      `json:"unit"`
	Decimals  *int        `json:"decimals,omitempty"`
	Min       *float64    `json:"min,omitempty"`
	Max       *float64    `json:"max,omitempty"`
	Zones     []gaugeZone `json:"zones,omitempty"`

	// Every field the renderer reads has to live here. Go's JSON decoder drops
	// unknown keys without complaint, so one missing from this struct is
	// silently discarded on save and the widget quietly renders its default.
	//
	// Window is the trend history window (ADR 0051); the rest shape an
	// instrument ring (ADR 0054).
	Window       string   `json:"window,omitempty"`
	RingStyle    string   `json:"ringStyle,omitempty"`
	Readout      string   `json:"readout,omitempty"`
	LabelDivisor *float64 `json:"labelDivisor,omitempty"`
}

// gaugeZone colours a band of the range by alarm severity, reusing the same
// vocabulary as alarms (ADR 0038) rather than inventing gauge-only colours.
type gaugeZone struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	State string  `json:"state"`
}

// dashboardEmbedConfig is per-instance and per-page, so it rides on the layout
// item rather than living in settings.yaml.
type dashboardEmbedConfig struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	// Frameless drops the Tile title bar and padding so the embed fills the
	// widget, for wall-display strips where chrome is wasted space. It is
	// ignored by the frontend while the dashboard is in layout-editing mode,
	// since editing still needs the gear icon and title reachable.
	// omitempty keeps existing dashboard-pages.json files byte-identical.
	Frameless bool `json:"frameless,omitempty"`
}

// dashboardPoiMapConfig is per-instance and per-page, so it rides on the
// layout item rather than living in settings.yaml, matching every other
// multi-instance widget config. RangeNm, Categories and Layout mirror the
// fields a poi-map-tile.tsx render needs to call GET /api/poi and lay out its
// split view; ShowAis/ShowTrail are local rendering toggles the endpoint
// itself never sees.
type dashboardPoiMapConfig struct {
	Title      string   `json:"title"`
	RangeNm    float64  `json:"rangeNm"`
	Categories []string `json:"categories"`
	// "map" fills the tile with just the map; "split" adds the ranked list.
	Layout string `json:"layout"`
	// omitempty on both: an unconfigured widget or one saved before these
	// existed keeps the byte-identical file the other ADR 0031 configs do.
	ShowAis   bool `json:"showAis,omitempty"`
	ShowTrail bool `json:"showTrail,omitempty"`
	// How long the split layout's ranked list highlights one POI (ring on
	// its marker, row expanded, summary shown if it has one) before cycling
	// to the next POI in rank order. omitempty + zero-means-unset: no valid
	// value is ever 0 (poiMapSummaryCycleSecondsMin is 3), so a widget saved
	// before this field existed, or one that never set it, keeps the
	// byte-identical file the other optional fields above do, and the
	// frontend's own default (10s) applies whenever it's absent.
	SummaryCycleSeconds int `json:"summaryCycleSeconds,omitempty"`
}

// defaultDashboardLayout recreates the pre-bento 3-column arrangement, used to
// synthesize a first page for a genuinely fresh install (mirrors the frontend's
// former App.tsx DEFAULT_DASHBOARD_LAYOUT constant, now owned by the backend).
var defaultDashboardLayout = []dashboardLayoutItem{
	{ID: "vessel", X: 0, Y: 0, W: 12, H: 3},
	{ID: "wind", X: 0, Y: 3, W: 4, H: 8},
	{ID: "depth-tide", X: 0, Y: 11, W: 4, H: 8},
	{ID: "position", X: 0, Y: 19, W: 4, H: 5},
	{ID: "today-now", X: 0, Y: 24, W: 4, H: 5},
	// H:10 fits the always-on map at full height plus the rode readout and
	// Drop/Raise button (ADR 0059); at H:8 the tile's map has to shrink.
	{ID: "anchor-watch", X: 4, Y: 3, W: 4, H: 10},
	{ID: "tanks", X: 4, Y: 17, W: 4, H: 4},
	{ID: "route", X: 4, Y: 21, W: 4, H: 4},
	{ID: "nearby-vessels", X: 4, Y: 25, W: 4, H: 5},
	{ID: "battery-power", X: 8, Y: 3, W: 4, H: 12},
	{ID: "solar", X: 8, Y: 15, W: 4, H: 5},
	{ID: "alternator", X: 8, Y: 20, W: 4, H: 7},
	{ID: "generator", X: 8, Y: 27, W: 4, H: 8},
	{ID: "hot-water", X: 8, Y: 35, W: 4, H: 4},
}

type dashboardPageData struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Shared navigation order. Older files omit this field (zero); creation
	// time and ID break ties until load normalizes the positions.
	Position int `json:"position"`
	// Selects the token set every widget on this page renders against: the
	// app theme, or the always-dark instrument skin. Was a per-cluster-widget
	// setting until ADR 0060 moved it here, since a page is already a mode
	// ("Anchored", "Underway") and the skin is a property of that, not of one
	// tile. Empty means the app theme, so an unset page needs no value.
	Skin string `json:"skin,omitempty"`
	// Hero names the one widget on this page that gets the enlarged,
	// full-width treatment (design critique batch, ADR 0072). Empty means no
	// hero. A dangling hero can never persist: an explicit patch that names a
	// widget not on the page is rejected the same way an unknown skin is, and
	// a widgets-only patch that removes the hero's own widget clears it
	// automatically rather than failing an otherwise-ordinary widget removal
	// (see patchDashboardPageHandler).
	Hero string `json:"hero,omitempty"`
	// Display assignment (ADR 0089, superseded in part by ADR 0110): DisplayID
	// names the wall display this page appears on, or "" for an ordinary
	// dashboard page; DwellSeconds is how long it shows before the rotation
	// advances; ShowWhen is an optional condition ("anchored" restricts the
	// page to while the anchor watch is active, empty means always).
	// omitempty on all three keeps existing files byte-identical - a page
	// with no display never gains any of these keys just because the struct
	// grew them.
	DisplayID    string                `json:"display_id,omitempty"`
	DwellSeconds int                   `json:"dwell_seconds,omitempty"`
	ShowWhen     string                `json:"show_when,omitempty"`
	Widgets      []dashboardLayoutItem `json:"widgets"`
	CreatedAt    time.Time             `json:"created_at"`
	UpdatedAt    time.Time             `json:"updated_at"`
}

type dashboardPagesFile struct {
	Pages []*dashboardPageData `json:"pages"`
	// Ribbon is the one vessel-level indicator ribbon (ADR 0082): a lamp
	// strip promoted out of the per-page widget so it renders identically on
	// every page instead of being copied by hand onto each one. Nil when the
	// operator has not pinned one. omitempty keeps a file with no ribbon
	// byte-identical to one written before this field existed.
	Ribbon *dashboardLampStripConfig `json:"ribbon,omitempty"`
	// Displays are the wall screens a page can be assigned to (ADR 0110), a
	// third sibling key under the same lock and the same file rather than a
	// separate file — deleting a display has to clear DisplayID on every
	// page that referenced it in one atomic write, and a second file would
	// make that two writes to keep in sync. omitempty keeps a file with no
	// displays byte-identical to one written before this field existed.
	Displays []*displayData `json:"displays,omitempty"`
	// EquipmentConverted records that the one-off conversion of tiles to
	// equipment items has run (dashboard_equipment_convert.go), so a plain
	// group of paths made afterwards is never converted by a later start.
	EquipmentConverted bool `json:"equipment_converted,omitempty"`
}

// dashboardPagesListResponse is the wire shape for GET /api/dashboard-pages
// and the reorder response — deliberately distinct from dashboardPagesFile
// (the on-disk shape) so Displays can never leak into a page listing by a
// careless reuse of the file struct, nor be silently dropped from disk by a
// handler built against this narrower one.
type dashboardPagesListResponse struct {
	Pages []*dashboardPageData `json:"pages"`
}

var (
	dashboardPagesMu    sync.RWMutex
	dashboardPagesState map[string]*dashboardPageData
	// dashboardRibbonState is guarded by dashboardPagesMu, the same lock that
	// guards dashboardPagesState — it lives in the same file and every writer
	// of that file must carry it forward (see dashboardPagesSnapshotLocked).
	dashboardRibbonState *dashboardLampStripConfig
	// dashboardEquipmentConverted is guarded by dashboardPagesMu and written
	// back with every save, so the marker is never lost to an unrelated edit.
	dashboardEquipmentConverted bool
	// dashboardPagesLoadErr is why the pages file (or the legacy layout file)
	// could not be read at load, guarded by dashboardPagesMu. No pages then
	// means unknown, not none: nothing is written or served until a restart
	// reads a good file.
	dashboardPagesLoadErr error
)

// dashboardPagesUnreadableMessage is what every dashboard page and wall display
// route answers while dashboardPagesLoadErr stands.
const dashboardPagesUnreadableMessage = "The dashboard pages file couldn't be read at start, so your pages can't be shown or changed. " +
	"The file has been left as it was. Alarms set on dashboard gauges are off until it's fixed. See Settings > Logs."

var errDashboardPagesUnreadable = errors.New("the dashboard pages couldn't be read at start")

func dashboardPagesFilePath() string {
	return cacheFilePath("DASHBOARD_PAGES_FILE", "data/dashboard-pages.json")
}

func orderedDashboardPagesLocked() []*dashboardPageData {
	list := make([]*dashboardPageData, 0, len(dashboardPagesState))
	for _, p := range dashboardPagesState {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Position != list[j].Position {
			return list[i].Position < list[j].Position
		}
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].ID < list[j].ID
		}
		return list[i].CreatedAt.Before(list[j].CreatedAt)
	})
	return list
}

// dashboardPagesSnapshotLocked assembles the complete on-disk shape — pages,
// ribbon and displays — from the three package-level states that share
// dashboardPagesMu. It is the one place that convention is spelled out;
// every writer of dashboard-pages.json (saveDashboardPagesLocked and the
// handlers that publish to memory only after the write) starts from this
// snapshot, so none of them can forget a sibling key the way reorder used to
// have to carry the ribbon forward by hand.
func dashboardPagesSnapshotLocked() dashboardPagesFile {
	return dashboardPagesFile{
		Pages:    orderedDashboardPagesLocked(),
		Ribbon:   dashboardRibbonState,
		Displays: orderedDisplaysLocked(),

		EquipmentConverted: dashboardEquipmentConverted,
	}
}

// writeDashboardPagesLocked is the only write of dashboard-pages.json. It
// refuses while the file couldn't be read, so what's on disk is never
// replaced by the empty state that failure left in memory.
func writeDashboardPagesLocked(snap dashboardPagesFile) error {
	if dashboardPagesLoadErr != nil {
		return fmt.Errorf("dashboard pages not written, they couldn't be read at start: %w", dashboardPagesLoadErr)
	}
	return writeJSONFileAtomic(dashboardPagesFilePath(), snap)
}

func saveDashboardPagesLocked() error {
	return writeDashboardPagesLocked(dashboardPagesSnapshotLocked())
}

// refuseUnreadDashboardPages makes every route in the list answer 500 while the
// pages file couldn't be read, rather than showing an empty dashboard.
func refuseUnreadDashboardPages(routes []apiRoute) []apiRoute {
	for i := range routes {
		next := routes[i].Handler
		routes[i].Handler = func(c echo.Context) error {
			dashboardPagesMu.RLock()
			loadErr := dashboardPagesLoadErr
			dashboardPagesMu.RUnlock()
			if loadErr != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{"error": dashboardPagesUnreadableMessage})
			}
			return next(c)
		}
	}
	return routes
}

// validateEmbedWidget guards the one widget whose content is operator-supplied.
// The frontend's isValidEmbedUrl in lib/dashboard-widgets.ts applies the same
// rules for synchronous feedback in the config dialog; keep the two in step.
//
// The embed is rendered in an iframe carrying allow-scripts +
// allow-same-origin (see embed-tile.tsx). That pair is safe for a
// third-party embed - the frame keeps its own origin, so the grant buys it
// nothing against us, and Grafana and similar need it for their own session
// - but a frame pointed at OUR origin is then not sandboxed at all: it
// reaches window.top.document, the app's state, and same-origin fetches
// carrying the session cookie. Hence ownOrigin, derived by the caller the
// way corsOwnOrigin does it. An empty ownOrigin means the caller could not
// determine one; the check is skipped rather than guessed, which is why
// every request-bound caller passes a real value.
func validateEmbedWidget(w dashboardLayoutItem, ownOrigin string) string {
	token := strings.TrimPrefix(w.ID, embedWidgetIDPrefix)
	if !embedWidgetTokenPattern.MatchString(token) {
		return "invalid embed widget id: " + w.ID
	}
	if w.GaugeGroup != nil {
		return "gauge group config not allowed on embed widget: " + w.ID
	}
	if w.Lamps != nil {
		return "lamp config not allowed on embed widget: " + w.ID
	}
	if w.Cluster != nil {
		return "cluster config not allowed on embed widget: " + w.ID
	}
	if w.PoiMap != nil {
		return "poi map config not allowed on embed widget: " + w.ID
	}
	if w.Floorplan != nil {
		return "floorplan config not allowed on embed widget: " + w.ID
	}
	if w.Embed == nil {
		return "embed widget requires embed config: " + w.ID
	}
	if len(w.Embed.URL) > embedURLMaxLen {
		return "embed url is too long"
	}
	if len(w.Embed.Title) > embedTitleMaxLen {
		return "embed title is too long"
	}

	parsed, err := url.Parse(strings.TrimSpace(w.Embed.URL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "embed url must be an http(s) URL"
	}
	if ownOrigin != "" && strings.EqualFold(parsed.Scheme+"://"+parsed.Host, ownOrigin) {
		return "embed url cannot point at Helmcentral itself"
	}
	return ""
}

func validateDashboardWidgets(widgets []dashboardLayoutItem, ownOrigin string) string {
	seen := make(map[string]bool, len(widgets))
	for _, w := range widgets {
		if strings.HasPrefix(w.ID, embedWidgetIDPrefix) {
			if msg := validateEmbedWidget(w, ownOrigin); msg != "" {
				return msg
			}
		} else if strings.HasPrefix(w.ID, clusterWidgetIDPrefix) {
			if msg := validateClusterWidget(w); msg != "" {
				return msg
			}
		} else if strings.HasPrefix(w.ID, lampStripWidgetIDPrefix) {
			if msg := validateLampStripWidget(w); msg != "" {
				return msg
			}
		} else if strings.HasPrefix(w.ID, gaugeGroupWidgetIDPrefix) {
			if msg := validateGaugeGroupWidget(w); msg != "" {
				return msg
			}
		} else if strings.HasPrefix(w.ID, gaugeWidgetIDPrefix) {
			if msg := validateGaugeWidget(w); msg != "" {
				return msg
			}
		} else if strings.HasPrefix(w.ID, poiMapWidgetIDPrefix) {
			if msg := validatePoiMapWidget(w); msg != "" {
				return msg
			}
		} else if strings.HasPrefix(w.ID, floorplanWidgetIDPrefix) {
			if msg := validateFloorplanWidget(w); msg != "" {
				return msg
			}
		} else {
			if !validDashboardWidgetIDs[w.ID] {
				return "unknown widget id: " + w.ID
			}
			// Reject rather than silently drop: config the renderer will never
			// read means the caller has misunderstood the model.
			if w.Embed != nil {
				return "embed config not allowed on widget id: " + w.ID
			}
			if w.Gauge != nil {
				return "gauge config not allowed on widget id: " + w.ID
			}
			if w.GaugeGroup != nil {
				return "gauge group config not allowed on widget id: " + w.ID
			}
			if w.Lamps != nil {
				return "lamp config not allowed on widget id: " + w.ID
			}
			if w.Cluster != nil {
				return "cluster config not allowed on widget id: " + w.ID
			}
			if w.PoiMap != nil {
				return "poi map config not allowed on widget id: " + w.ID
			}
			if w.Floorplan != nil {
				return "floorplan config not allowed on widget id: " + w.ID
			}
		}
		// Embed tokens are unique per instance, so the duplicate check below
		// covers both widget kinds unchanged.
		if seen[w.ID] {
			return "duplicate widget id: " + w.ID
		}
		seen[w.ID] = true
		if w.W <= 0 || w.H <= 0 {
			return "widget w/h must be positive"
		}
		if w.X < 0 || w.Y < 0 {
			return "widget x/y must be non-negative"
		}
		if w.X > dashboardLayoutMaxCoord || w.Y > dashboardLayoutMaxCoord ||
			w.W > dashboardLayoutMaxCoord || w.H > dashboardLayoutMaxCoord {
			return "widget coordinate out of bounds"
		}
	}
	return ""
}

// stripRetiredWidgets removes any widget whose id is in retiredDashboardWidgetIDs,
// reporting whether anything was actually removed so the caller only rewrites
// the file when there's a real change to persist.
func stripRetiredWidgets(widgets []dashboardLayoutItem) ([]dashboardLayoutItem, bool) {
	changed := false
	kept := make([]dashboardLayoutItem, 0, len(widgets))
	for _, w := range widgets {
		if retiredDashboardWidgetIDs[w.ID] {
			log.Printf("dashboard pages: dropped the retired %q tile from a page", w.ID)
			changed = true
			continue
		}
		kept = append(kept, w)
	}
	return kept, changed
}

// kioskPageProbe reads a page's legacy kiosk fields (ADR 0089) straight off
// the wire, independently of dashboardPageData - which must never carry
// "kiosk"/"kiosk_seconds"/"kiosk_when" again once the ADR 0110 rename lands,
// so the only way to still learn what a v1 file said is a second, narrower
// unmarshal of the same bytes (plan §1 step 1).
type kioskPageProbe struct {
	ID           string `json:"id"`
	Kiosk        bool   `json:"kiosk"`
	KioskSeconds int    `json:"kiosk_seconds"`
	KioskWhen    string `json:"kiosk_when"`
}

// convertKioskPagesToFlybridgeDisplayLocked absorbs a v1 file's kiosk fields
// into the display model (plan §1, ADR 0110), reporting whether it changed
// anything the caller must now persist. Called with dashboardPagesMu held
// and dashboardPagesState/displaysState already populated from loaded.
func convertKioskPagesToFlybridgeDisplayLocked(data []byte, loaded dashboardPagesFile) bool {
	var probe struct {
		Pages []kioskPageProbe `json:"pages"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		// The bytes already parsed once into dashboardPagesFile above; a
		// second, narrower parse of the same bytes failing at all means a
		// legacy kiosk field is present but the wrong JSON type (e.g.
		// "kiosk": "true"). Surfacing this rather than silently skipping
		// it is the fail-loud stance AGENTS.md asks for, short of refusing
		// to boot over one hand-edited field.
		log.Printf("dashboard pages: could not read legacy kiosk fields for conversion: %v", err)
		return false
	}

	changed := false
	anyKiosk := false
	for _, kp := range probe.Pages {
		if kp.Kiosk {
			anyKiosk = true
		}
		page, ok := dashboardPagesState[kp.ID]
		if !ok {
			continue
		}
		// Runs for every page that carries a stale dwell/condition,
		// flagged or not: an unflagged page can still carry a duration
		// from a past un-ticking, and dropping it would lose the
		// carry-forward the patch handler deliberately preserves.
		if kp.KioskSeconds != 0 {
			page.DwellSeconds = kp.KioskSeconds
			changed = true
		}
		if kp.KioskWhen != "" {
			page.ShowWhen = kp.KioskWhen
			changed = true
		}
	}

	if !anyKiosk || len(loaded.Displays) != 0 {
		return changed
	}

	now := time.Now().UTC()
	flybridge := &displayData{
		ID:        uuid.NewString(),
		Name:      "Flybridge",
		Slug:      "flybridge",
		Width:     1920,
		Height:    360,
		Rotate:    180,
		CreatedAt: now,
		UpdatedAt: now,
	}
	displaysState[flybridge.ID] = flybridge
	changed = true

	assigned, heroCleared, skipped := 0, 0, 0
	for _, kp := range probe.Pages {
		if !kp.Kiosk {
			continue
		}
		page, ok := dashboardPagesState[kp.ID]
		if !ok {
			continue
		}
		if page.DwellSeconds == 0 {
			// Validation forbade a kiosk page with no duration; one should
			// never exist. Inventing a duration here would be guessing, so
			// this page is left off the display and named in the log
			// instead (plan §1 step 4).
			skipped++
			log.Printf("dashboard pages: page %q (%s) was flagged kiosk with no stored duration; leaving it off the synthesized Flybridge display", page.Name, page.ID)
			continue
		}
		page.DisplayID = flybridge.ID
		assigned++
		if page.Hero != "" {
			page.Hero = ""
			heroCleared++
		}
	}
	log.Printf("dashboard pages: synthesized the Flybridge display (1920x360, rotate 180) for %d kiosk page(s), %d hero(es) cleared, %d left unassigned for missing duration",
		assigned, heroCleared, skipped)
	return changed
}

// repairDanglingDisplayReferencesLocked clears a display_id naming no
// display, and a hero on any page that has a display_id, reporting whether
// it changed anything. Independent of the kiosk conversion above - this is
// what makes a hand-edited file safe, the same repair-on-load stance
// stripRetiredWidgets and the hero-orphan patch rule already take (plan §1
// step 5).
func repairDanglingDisplayReferencesLocked() bool {
	changed := false
	for _, page := range dashboardPagesState {
		if page.DisplayID != "" && !displayExistsLocked(page.DisplayID) {
			page.DisplayID = ""
			changed = true
		}
		if page.DisplayID != "" && page.Hero != "" {
			page.Hero = ""
			changed = true
		}
	}
	return changed
}

// loadDashboardPages loads pages from the new format, or migrates from the legacy single-layout format.
// Migration logic:
// 1. Try reading the new pages file. If it exists and parses, use it. Done.
// 2. Else, try reading the legacy layout file. If it exists and parses, create one page named "Anchored" from it and persist as new format.
// 3. If neither file exists, this is a fresh install: synthesize one default page named "Anchored" from defaultDashboardLayout and persist it.
// A file that exists but can't be read or parsed stops the load there: it sets
// dashboardPagesLoadErr and writes nothing.
func loadDashboardPages() {
	dashboardPagesMu.Lock()
	defer dashboardPagesMu.Unlock()

	dashboardPagesState = make(map[string]*dashboardPageData)
	dashboardRibbonState = nil
	dashboardEquipmentConverted = false
	displaysState = make(map[string]*displayData)
	dashboardPagesLoadErr = nil
	unreadable := func(path string, err error) {
		log.Printf("dashboard pages: could not read %s: %v. The file has been left as it was; fix it, then restart Helmcentral", path, err)
		dashboardPagesLoadErr = err
	}

	// Try loading new format first
	data, err := os.ReadFile(dashboardPagesFilePath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		unreadable(dashboardPagesFilePath(), err)
		return
	}
	if err == nil {
		// New file exists, try to parse it
		var loaded dashboardPagesFile
		parseErr := json.Unmarshal(data, &loaded)
		if parseErr == nil {
			dashboardRibbonState = loaded.Ribbon
			dashboardEquipmentConverted = loaded.EquipmentConverted
			for _, d := range loaded.Displays {
				displaysState[d.ID] = d
			}
			anyStripped := false
			for _, p := range loaded.Pages {
				for i := range p.Widgets {
					// Only once the equipment conversion has run: before it a
					// telltale still holds a path that conversion turns into a
					// suffix, and that is what decides where it goes.
					cl := p.Widgets[i].Cluster
					if cl == nil {
						continue
					}
					if loaded.EquipmentConverted && moveLegacyTelltales(cl) {
						anyStripped = true
					}
					if normalizeClusterCaps(p.Name, cl) {
						anyStripped = true
					}
				}
				if kept, changed := stripRetiredWidgets(p.Widgets); changed {
					p.Widgets = kept
					anyStripped = true
				}
				if retiredDashboardWidgetIDs[p.Hero] {
					p.Hero = ""
					anyStripped = true
				}
				dashboardPagesState[p.ID] = p
			}
			// Absorb a v1 file's kiosk fields into the display model (ADR
			// 0110), then repair any display reference a hand edit could
			// have left dangling - independently of whether the file ever
			// had kiosk fields at all.
			conversionChanged := convertKioskPagesToFlybridgeDisplayLocked(data, loaded)
			if repairDanglingDisplayReferencesLocked() {
				conversionChanged = true
			}
			// Normalize legacy creation order and gaps left by page deletion.
			// Existing explicit positions take precedence over creation time.
			orderChanged := false
			for i, p := range orderedDashboardPagesLocked() {
				if p.Position != i {
					p.Position = i
					orderChanged = true
				}
			}
			if anyStripped || orderChanged || conversionChanged {
				if err := saveDashboardPagesLocked(); err != nil {
					log.Printf("Failed to persist migrated dashboard pages: %v", err)
				}
			}
			return
		}
		// If new file exists but is corrupt, still return empty (don't fall back to legacy)
		unreadable(dashboardPagesFilePath(), parseErr)
		return
	}

	// New file doesn't exist, try legacy migration
	legacyPath := cacheFilePath("DASHBOARD_LAYOUT_FILE", "data/dashboard-layout.json")
	legacyData, err := os.ReadFile(legacyPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		unreadable(legacyPath, err)
		return
	}
	if err != nil {
		// Neither file exists: this is a genuinely fresh install. Synthesize
		// one default page so a fresh dashboard has content on first load,
		// without a client-side bootstrap effect.
		now := time.Now().UTC()
		page := &dashboardPageData{
			ID:        uuid.NewString(),
			Name:      "Anchored",
			Widgets:   defaultDashboardLayout,
			CreatedAt: now,
			UpdatedAt: now,
		}
		dashboardPagesState[page.ID] = page

		if err := saveDashboardPagesLocked(); err != nil {
			log.Printf("Failed to persist synthesized default dashboard page: %v", err)
		}
		return
	}

	// Legacy file exists, try to parse it
	type legacyDashboardLayoutData struct {
		Widgets   []dashboardLayoutItem `json:"widgets"`
		UpdatedAt time.Time             `json:"updated_at"`
	}
	var legacy legacyDashboardLayoutData
	if err := json.Unmarshal(legacyData, &legacy); err != nil {
		// Legacy file is corrupt, leave state empty
		unreadable(legacyPath, err)
		return
	}

	// Create one page from legacy data
	now := time.Now().UTC()
	createdAt := legacy.UpdatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	page := &dashboardPageData{
		ID:        uuid.NewString(),
		Name:      "Anchored",
		Widgets:   legacy.Widgets,
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
	}
	dashboardPagesState[page.ID] = page

	// Persist migrated data to the new format
	if err := saveDashboardPagesLocked(); err != nil {
		log.Printf("Failed to persist migrated dashboard page: %v", err)
	}
}

// GET /api/dashboard-pages
func listDashboardPagesHandler(c echo.Context) error {
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()

	return c.JSON(http.StatusOK, dashboardPagesListResponse{Pages: orderedDashboardPagesLocked()})
}

// PUT /api/dashboard-pages/order replaces the complete shared order. Requiring
// every current ID rejects stale lists after a concurrent create or delete.
func reorderDashboardPagesHandler(c echo.Context) error {
	var body struct {
		PageIDs []string `json:"page_ids"`
	}
	if err := c.Bind(&body); err != nil || body.PageIDs == nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "page_ids must be an array of every current page ID"})
	}

	dashboardPagesMu.Lock()
	defer dashboardPagesMu.Unlock()
	if len(body.PageIDs) != len(dashboardPagesState) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "page_ids must include every current page exactly once; reload the page list and try again"})
	}
	seen := make(map[string]bool, len(body.PageIDs))
	list := make([]*dashboardPageData, 0, len(body.PageIDs))
	now := time.Now().UTC()
	for i, id := range body.PageIDs {
		page, ok := dashboardPagesState[id]
		if !ok || seen[id] {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "unknown or duplicate page ID: " + id + "; reload the page list and try again"})
		}
		seen[id] = true
		updated := *page
		if updated.Position != i {
			updated.Position = i
			updated.UpdatedAt = now
		}
		list = append(list, &updated)
	}

	// Publish only after the entire order is durable. A failed write must not
	// leave readers seeing an order that will vanish at the next restart.
	// This handler writes a snapshot rather than calling
	// saveDashboardPagesLocked (the page order isn't reflected in
	// dashboardPagesState until after the write succeeds), so it starts from
	// the same snapshot every other writer does and only swaps in the new
	// order — the ribbon and displays ride along by construction rather than
	// by a comment reminding the next editor to carry them forward by hand.
	snap := dashboardPagesSnapshotLocked()
	snap.Pages = list
	if err := writeDashboardPagesLocked(snap); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to persist page order"})
	}
	for _, page := range list {
		dashboardPagesState[page.ID] = page
	}
	return c.JSON(http.StatusOK, dashboardPagesListResponse{Pages: list})
}

// POST /api/dashboard-pages
func createDashboardPageHandler(c echo.Context) error {
	var body struct {
		Name         string                `json:"name"`
		Skin         string                `json:"skin"`
		Hero         string                `json:"hero"`
		DisplayID    string                `json:"display_id"`
		DwellSeconds int                   `json:"dwell_seconds"`
		ShowWhen     string                `json:"show_when"`
		Widgets      []dashboardLayoutItem `json:"widgets"`
	}
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}

	name := strings.TrimSpace(body.Name)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "name is required"})
	}
	if !validPageSkins[body.Skin] {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "unknown page skin: " + body.Skin})
	}

	// Handle nil slice: ensure it's an empty slice for consistency
	if body.Widgets == nil {
		body.Widgets = []dashboardLayoutItem{}
	}
	// A client holding a retired tile (a tab opened before an upgrade) saves
	// without it rather than failing the whole layout.
	body.Widgets, _ = stripRetiredWidgets(body.Widgets)
	if retiredDashboardWidgetIDs[body.Hero] {
		body.Hero = ""
	}

	if msg := validateDashboardWidgets(body.Widgets, corsOwnOrigin(c.Request())); msg != "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": msg})
	}

	if !heroWidgetExists(body.Hero, body.Widgets) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "hero must name a widget on this page: " + body.Hero})
	}
	// Hero and display are mutually exclusive (plan §1): unlike a patch,
	// create has no prior state to silently repair, so a caller asking for
	// both in the same request is a caller error, not something to guess
	// about by picking one field to win.
	if body.Hero != "" && body.DisplayID != "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "a page cannot have both a hero and a display; a page on a wall display has no hero"})
	}

	now := time.Now().UTC()
	page := &dashboardPageData{
		ID:           uuid.NewString(),
		Name:         name,
		Skin:         body.Skin,
		Hero:         body.Hero,
		DisplayID:    body.DisplayID,
		DwellSeconds: body.DwellSeconds,
		ShowWhen:     body.ShowWhen,
		Widgets:      body.Widgets,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	dashboardPagesMu.Lock()
	// The display-exists check reads shared state, so it has to happen
	// inside the lock even though every other create validation above runs
	// against the request body alone (plan §1: "consequence: createDashboard
	// PageHandler validates before taking the lock; the existence check
	// moves inside").
	if msg := validatePageDisplayFields(page.DisplayID, page.DwellSeconds, page.ShowWhen, displayExistsLocked); msg != "" {
		dashboardPagesMu.Unlock()
		return c.JSON(http.StatusBadRequest, map[string]string{"error": msg})
	}
	// Inside the lock, so a plan can't be deleted between this and the save.
	// A new page may be a copy of one, so every page's tiles count as held.
	var held []dashboardLayoutItem
	for _, existing := range dashboardPagesState {
		held = append(held, existing.Widgets...)
	}
	if status, msg := checkFloorplanTilesLocked(page.Widgets, held); status != 0 {
		dashboardPagesMu.Unlock()
		return c.JSON(status, map[string]string{"error": msg})
	}
	for _, existing := range dashboardPagesState {
		if existing.Position >= page.Position {
			page.Position = existing.Position + 1
		}
	}
	dashboardPagesState[page.ID] = page
	err := saveDashboardPagesLocked()
	dashboardPagesMu.Unlock()

	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to persist"})
	}

	return c.JSON(http.StatusCreated, page)
}

// GET /api/dashboard-pages/:id
func getDashboardPageHandler(c echo.Context) error {
	id := c.Param("id")

	dashboardPagesMu.RLock()
	page, ok := dashboardPagesState[id]
	dashboardPagesMu.RUnlock()

	if !ok {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "page not found"})
	}
	return c.JSON(http.StatusOK, page)
}

// PATCH /api/dashboard-pages/:id
func patchDashboardPageHandler(c echo.Context) error {
	id := c.Param("id")

	var body struct {
		Name         *string                `json:"name"`
		Skin         *string                `json:"skin"`
		Hero         *string                `json:"hero"`
		DisplayID    *string                `json:"display_id"`
		DwellSeconds *int                   `json:"dwell_seconds"`
		ShowWhen     *string                `json:"show_when"`
		Widgets      *[]dashboardLayoutItem `json:"widgets"`
	}
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}
	if body.Name == nil && body.Skin == nil && body.Hero == nil && body.Widgets == nil &&
		body.DisplayID == nil && body.DwellSeconds == nil && body.ShowWhen == nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "no patch fields provided"})
	}
	if body.Name != nil && strings.TrimSpace(*body.Name) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "name cannot be empty"})
	}
	if body.Skin != nil && !validPageSkins[*body.Skin] {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "unknown page skin: " + *body.Skin})
	}
	if body.Hero != nil && retiredDashboardWidgetIDs[*body.Hero] {
		cleared := ""
		body.Hero = &cleared
	}
	if body.Widgets != nil {
		kept, _ := stripRetiredWidgets(*body.Widgets)
		body.Widgets = &kept
		if msg := validateDashboardWidgets(*body.Widgets, corsOwnOrigin(c.Request())); msg != "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": msg})
		}
	}

	dashboardPagesMu.Lock()
	defer dashboardPagesMu.Unlock()

	current, ok := dashboardPagesState[id]
	if !ok {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "page not found"})
	}

	finalWidgets := current.Widgets
	if body.Widgets != nil {
		finalWidgets = *body.Widgets
		// Inside the lock, so a plan can't be deleted between this and the save.
		if status, msg := checkFloorplanTilesLocked(finalWidgets, current.Widgets); status != 0 {
			return c.JSON(status, map[string]string{"error": msg})
		}
	}
	// An explicit hero patch is validated against the widget set it will land
	// on, fail closed exactly like an unknown skin.
	if body.Hero != nil && !heroWidgetExists(*body.Hero, finalWidgets) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "hero must name a widget on this page: " + *body.Hero})
	}
	// Hero and display are mutually exclusive (plan §1). This is the
	// direction that rejects rather than repairs: an explicit non-empty hero
	// landing on a page that has (or is gaining, in this same patch) a
	// display is the caller asking for two things that cannot both render,
	// so the caller has to take the page off the wall first rather than the
	// server silently picking one.
	finalDisplayID := current.DisplayID
	if body.DisplayID != nil {
		finalDisplayID = *body.DisplayID
	}
	if body.Hero != nil && *body.Hero != "" && finalDisplayID != "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "this page is on a wall display; clear display_id before setting a hero"})
	}

	updated := &dashboardPageData{
		ID:           current.ID,
		Name:         current.Name,
		Position:     current.Position,
		Skin:         current.Skin,
		Hero:         current.Hero,
		DisplayID:    current.DisplayID,
		DwellSeconds: current.DwellSeconds,
		ShowWhen:     current.ShowWhen,
		Widgets:      current.Widgets,
		CreatedAt:    current.CreatedAt,
		UpdatedAt:    time.Now().UTC(),
	}
	if body.Name != nil {
		updated.Name = strings.TrimSpace(*body.Name)
	}
	if body.Skin != nil {
		updated.Skin = *body.Skin
	}
	if body.Hero != nil {
		updated.Hero = *body.Hero
	}
	if body.DisplayID != nil {
		updated.DisplayID = *body.DisplayID
	}
	if body.DwellSeconds != nil {
		updated.DwellSeconds = *body.DwellSeconds
	}
	if body.ShowWhen != nil {
		updated.ShowWhen = *body.ShowWhen
	}
	if body.Widgets != nil {
		updated.Widgets = *body.Widgets
	}
	// Validated on the merged triple, not the raw patch fields:
	// {"display_id":"<id>"} alone must succeed when dwell is already on
	// record from an earlier save, and {"display_id":""} alone must leave
	// dwell and condition alone so re-assigning the page remembers them (see
	// the carry-forward above) - neither of those is visible from
	// body.DisplayID/body.DwellSeconds/body.ShowWhen in isolation.
	if msg := validatePageDisplayFields(updated.DisplayID, updated.DwellSeconds, updated.ShowWhen, displayExistsLocked); msg != "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": msg})
	}
	// A hero not named explicitly in this patch can still be orphaned by it,
	// e.g. a widgets-only patch that drops the widget that was the hero (this
	// is exactly what the X button's remove-widget patch sends). Rather than
	// rejecting an ordinary widget removal because of an unrelated field, the
	// stale reference is repaired here - the same stance stripRetiredWidgets
	// takes on load: a dangling reference is corrected on write, not treated
	// as the caller's error.
	if body.Hero == nil && !heroWidgetExists(updated.Hero, updated.Widgets) {
		updated.Hero = ""
	}
	// Assigning a display clears a pre-existing hero rather than rejecting
	// the patch (plan §1): a page-widgets-only kind of repair, not a caller
	// error, since the caller who explicitly asked for a hero in this same
	// patch was already rejected above.
	if body.Hero == nil && updated.DisplayID != "" {
		updated.Hero = ""
	}

	dashboardPagesState[id] = updated
	if err := saveDashboardPagesLocked(); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to persist"})
	}

	return c.JSON(http.StatusOK, updated)
}

// DELETE /api/dashboard-pages/:id
func deleteDashboardPageHandler(c echo.Context) error {
	id := c.Param("id")

	dashboardPagesMu.Lock()
	defer dashboardPagesMu.Unlock()

	if _, ok := dashboardPagesState[id]; !ok {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "page not found"})
	}

	// Cannot delete the only remaining page
	if len(dashboardPagesState) == 1 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "cannot delete the only dashboard page"})
	}

	delete(dashboardPagesState, id)
	if err := saveDashboardPagesLocked(); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to persist"})
	}

	return c.JSON(http.StatusOK, map[string]string{"status": "deleted"})
}

// GET /api/dashboard-ribbon
func getDashboardRibbonHandler(c echo.Context) error {
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()
	return c.JSON(http.StatusOK, map[string]*dashboardLampStripConfig{"ribbon": dashboardRibbonState})
}

// PUT /api/dashboard-ribbon sets or clears the one vessel-level indicator
// ribbon (ADR 0082). A null ribbon clears it; anything else is validated with
// the same rules a per-page lamps: widget uses.
func putDashboardRibbonHandler(c echo.Context) error {
	var body struct {
		Ribbon *dashboardLampStripConfig `json:"ribbon"`
	}
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}
	if body.Ribbon != nil {
		if msg := validateLampStripConfig(body.Ribbon, "ribbon"); msg != "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": msg})
		}
	}

	dashboardPagesMu.Lock()
	defer dashboardPagesMu.Unlock()

	// Publish only after the write is durable, the same stance
	// reorderDashboardPagesHandler takes on the page order: a failed write
	// must not leave memory holding a ribbon that will vanish at the next
	// restart. Starts from the snapshot for the same reason reorder does:
	// displays ride along without this handler needing to know they exist.
	snap := dashboardPagesSnapshotLocked()
	snap.Ribbon = body.Ribbon
	if err := writeDashboardPagesLocked(snap); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to persist"})
	}
	dashboardRibbonState = body.Ribbon
	return c.JSON(http.StatusOK, map[string]*dashboardLampStripConfig{"ribbon": dashboardRibbonState})
}

// validateGaugeWidget guards the second operator-configured widget. It mirrors
// validateEmbedWidget's reject-rather-than-drop stance: config the renderer
// would never read means the caller has misunderstood the model.
func validateGaugeWidget(w dashboardLayoutItem) string {
	token := strings.TrimPrefix(w.ID, gaugeWidgetIDPrefix)
	if !embedWidgetTokenPattern.MatchString(token) {
		return "invalid gauge widget id: " + w.ID
	}
	if w.Embed != nil {
		return "embed config not allowed on gauge widget: " + w.ID
	}
	if w.GaugeGroup != nil {
		return "gauge group config not allowed on gauge widget: " + w.ID
	}
	if w.Lamps != nil {
		return "lamp config not allowed on gauge widget: " + w.ID
	}
	if w.Cluster != nil {
		return "cluster config not allowed on gauge widget: " + w.ID
	}
	if w.PoiMap != nil {
		return "poi map config not allowed on gauge widget: " + w.ID
	}
	if w.Floorplan != nil {
		return "floorplan config not allowed on gauge widget: " + w.ID
	}
	if w.Gauge == nil {
		return "gauge widget requires gauge config: " + w.ID
	}
	return validateGaugeConfig(*w.Gauge, w.ID)
}

// validateGaugeConfig holds the rules for a single bound gauge, whether it is a
// standalone `gauge:` widget or one member of a plain `gauge-group:`. ctx names
// the offending widget so a rejection points somewhere useful.
func validateGaugeConfig(g dashboardGaugeConfig, ctx string) string {
	path := strings.TrimSpace(g.Path)
	if path == "" {
		return "gauge widget requires a SignalK path: " + ctx
	}
	if len(path) > gaugePathMaxLen {
		return "gauge path too long: " + ctx
	}
	if g.Suffix != "" {
		return "a gauge that reads a path takes no suffix: " + ctx
	}
	if g.SourceGroup != "" {
		return "a gauge that reads a path takes no source group: " + ctx
	}
	if msg := validateGaugeSettings(g, ctx); msg != "" {
		return msg
	}
	for i, zone := range g.Zones {
		if _, ok := alarmStateRank[zone.State]; !ok {
			return "unknown gauge zone state: " + zone.State
		}
		if zone.State == alarmStateNormal {
			continue
		}
		// A zone is the alarm (ADR 0050), so a band that cannot become a
		// threshold is rejected here rather than silently never firing.
		if _, err := gaugeZoneRule("validate", g, zone, i); err != nil {
			return fmt.Sprintf("gauge zone %d cannot raise an alarm (%v): %s", i+1, err, ctx)
		}
	}
	return ""
}

// validateGaugeSettings holds what a gauge slot has in common whether it reads
// a path or an item's suffix: its label, display, scale and ring options.
func validateGaugeSettings(g dashboardGaugeConfig, ctx string) string {
	if len(g.Label) > gaugeLabelMaxLen {
		return "gauge label too long: " + ctx
	}
	if !validGaugeDisplays[g.Display] {
		return "unknown gauge display: " + g.Display
	}
	if g.Min != nil && g.Max != nil && *g.Min >= *g.Max {
		return "gauge min must be below max: " + ctx
	}
	if !validGaugeRingStyles[g.RingStyle] {
		return "unknown gauge ring style: " + g.RingStyle
	}
	if !validGaugeReadouts[g.Readout] {
		return "unknown gauge readout: " + g.Readout
	}
	if g.LabelDivisor != nil && *g.LabelDivisor <= 0 {
		return "gauge label divisor must be positive: " + ctx
	}
	if g.Window != "" && !validTelemetryHistoryWindow(g.Window) {
		return "unknown gauge history window: " + g.Window
	}
	return ""
}

// validateSlotConfig guards one slot of a tile that shows an equipment item
// (ADR 0187). It reads a suffix of the item's source, never a path, and
// carries no zones: those come from the item's profile. A tile with no item
// picked yet may hold slots with no suffix, so it can still be moved and
// resized while it waits to be picked; once an item is set every slot names
// its reading.
func validateSlotConfig(g dashboardGaugeConfig, hasItem bool, ctx string) string {
	if strings.TrimSpace(g.Path) != "" {
		return "a slot on an equipment tile reads a suffix of the item's source, not a path: " + ctx
	}
	suffix := strings.TrimSpace(g.Suffix)
	if suffix == "" {
		if hasItem {
			return "a slot on an equipment tile needs a reading: " + ctx
		}
	} else if len(suffix) > dashboardSuffixMaxLen || !dashboardSuffixPattern.MatchString(suffix) {
		return "invalid reading name: " + ctx
	}
	if g.SourceGroup != "" && !validSourceGroup(sourceGroup(g.SourceGroup)) {
		return "unknown source group " + g.SourceGroup + ": " + ctx
	}
	if msg := validateGaugeSettings(g, ctx); msg != "" {
		return msg
	}
	// Zones a slot still holds (until a profile can) must be able to alarm.
	for i, zone := range g.Zones {
		if _, ok := alarmStateRank[zone.State]; !ok {
			return "unknown gauge zone state: " + zone.State
		}
		if zone.State == alarmStateNormal {
			continue
		}
		if _, err := gaugeZoneRule("validate", g, zone, i); err != nil {
			return fmt.Sprintf("gauge zone %d cannot raise an alarm (%v): %s", i+1, err, ctx)
		}
	}
	return ""
}

// validateTileSource checks the source a tile remembers while it has no item.
func validateTileSource(source, ctx string) string {
	if source == "" {
		return ""
	}
	if err := validateSource(source); err != nil {
		return "invalid tile source: " + ctx
	}
	return ""
}

// validateClusterWidget guards the fifth operator-configured widget.
func validateClusterWidget(w dashboardLayoutItem) string {
	token := strings.TrimPrefix(w.ID, clusterWidgetIDPrefix)
	if !embedWidgetTokenPattern.MatchString(token) {
		return "invalid cluster widget id: " + w.ID
	}
	if w.Embed != nil || w.Gauge != nil || w.GaugeGroup != nil || w.Lamps != nil || w.PoiMap != nil || w.Floorplan != nil {
		return "only cluster config is allowed on a cluster widget: " + w.ID
	}
	if w.Cluster == nil {
		return "cluster widget requires cluster config: " + w.ID
	}
	if len(w.Cluster.Title) > gaugeGroupTitleMaxLen {
		return "cluster title too long: " + w.ID
	}
	if !validClusterIcons[w.Cluster.CentreIcon] {
		return "unknown cluster icon: " + w.Cluster.CentreIcon
	}
	if len(w.Cluster.EquipmentID) > equipmentIDMaxLen {
		return "cluster equipment id too long: " + w.ID
	}
	hasItem := w.Cluster.EquipmentID != ""
	if msg := validateTileSource(w.Cluster.Source, w.ID); msg != "" {
		return msg
	}
	if msg := validateSlotConfig(w.Cluster.Ring, hasItem, w.ID+" ring"); msg != "" {
		return msg
	}
	if msg := validateSlotConfig(w.Cluster.Centre, hasItem, w.ID+" centre"); msg != "" {
		return msg
	}
	if len(w.Cluster.Corners) > clusterMaxCorners {
		return "cluster has too many corners: " + w.ID
	}
	for i, corner := range w.Cluster.Corners {
		if !validClusterIcons[corner.Icon] {
			return "unknown cluster icon: " + corner.Icon
		}
		if len(corner.Rows) == 0 {
			return fmt.Sprintf("cluster corner %d has no rows: %s", i+1, w.ID)
		}
		if len(corner.Rows) > clusterMaxCornerRows {
			return fmt.Sprintf("cluster corner %d has too many rows: %s", i+1, w.ID)
		}
		for _, row := range corner.Rows {
			if msg := validateSlotConfig(row, hasItem, w.ID); msg != "" {
				return msg
			}
		}
	}
	if len(w.Cluster.Telltales) > 0 {
		return "a cluster's telltales are now its arcs and footer: " + w.ID
	}
	if !validClusterSides[w.Cluster.Side] {
		return "unknown cluster side: " + w.Cluster.Side
	}
	for i, slot := range w.Cluster.Arcs.slots() {
		if slot == nil {
			continue
		}
		if msg := validateClusterSlot(*slot, hasItem, fmt.Sprintf("%s arc %d", w.ID, i+1)); msg != "" {
			return msg
		}
	}
	if len(w.Cluster.Footer.alternator()) > equipmentIDMaxLen {
		return "cluster alternator id too long: " + w.ID
	}
	for i, e := range w.Cluster.Footer.entries() {
		if e.slot == nil {
			continue
		}
		checked, tileHasItem := *e.slot, hasItem
		if e.alternators {
			// A stale id of the row's own is ignored in reading, but still bounded.
			if len(checked.EquipmentID) > equipmentIDMaxLen {
				return "slot equipment id too long: " + fmt.Sprintf("%s footer slot %d", w.ID, i+1)
			}
			// Read like any other slot, but as it reads: the footer's alternator
			// (possibly none), and never the tile's engine.
			checked, tileHasItem = w.Cluster.Footer.pinnedToAlternator(checked), false
		}
		if msg := validateClusterSlot(checked, tileHasItem, fmt.Sprintf("%s footer slot %d", w.ID, i+1)); msg != "" {
			return msg
		}
	}
	if msg := validateClusterFuelRail(w.Cluster.Fuel, w.ID); msg != "" {
		return msg
	}
	return ""
}

/*
validateClusterFuelRail guards the fuel rail (ADR 0061).

A bar names a tank by its equipment item (ADR 0187). Its level and capacity are
that item's source plus currentLevel and capacity, read as a ratio and a
volume, so there is no quantity or unit to get wrong and a tank path with no
meta.units can no longer read 1.2 where it should read 890.
*/
func validateClusterFuelRail(rail *dashboardClusterFuelRail, id string) string {
	if rail == nil {
		return ""
	}
	if !validClusterFuelSides[rail.Side] {
		return "unknown cluster fuel side: " + rail.Side
	}
	// An empty rail is a mistake rather than a choice: it takes the width and
	// draws nothing. Configure no rail instead.
	if len(rail.Bars) == 0 {
		return "cluster fuel rail has no bars: " + id
	}
	if len(rail.Bars) > clusterMaxFuelBars {
		return "cluster fuel rail has too many bars: " + id
	}
	for i, bar := range rail.Bars {
		ctx := fmt.Sprintf("%s fuel bar %d", id, i+1)
		if msg := validateTileSource(bar.Source, ctx); msg != "" {
			return msg
		}
		if bar.Level != nil || bar.Capacity != nil {
			return "a fuel bar names its tank, not level and capacity paths: " + ctx
		}
		if len(bar.TankID) > equipmentIDMaxLen {
			return "cluster fuel tank id too long: " + ctx
		}
		if len(bar.Label) > gaugeLabelMaxLen {
			return "cluster fuel label too long: " + ctx
		}
	}
	return ""
}

// validateLampStripWidget guards the fourth operator-configured widget.
//
// The per-config rules live in validateLampStripConfig, shared with the
// vessel-level ribbon (ADR 0082) so a strip can never accept, on one side or
// the other, something the other would have rejected. This function keeps
// only what is specific to a *widget*: its id and which sibling configs are
// disallowed on it.
func validateLampStripWidget(w dashboardLayoutItem) string {
	token := strings.TrimPrefix(w.ID, lampStripWidgetIDPrefix)
	if !embedWidgetTokenPattern.MatchString(token) {
		return "invalid lamp strip widget id: " + w.ID
	}
	if w.Embed != nil || w.Gauge != nil || w.GaugeGroup != nil || w.Cluster != nil || w.PoiMap != nil || w.Floorplan != nil {
		return "only lamp config is allowed on a lamp strip widget: " + w.ID
	}
	if w.Lamps == nil {
		return "lamp strip widget requires lamps config: " + w.ID
	}
	return validateLampStripConfig(w.Lamps, w.ID)
}

// validateLampStripConfig holds the rules for a lamp strip's contents,
// whether it is a per-page `lamps:` widget or the one vessel-level ribbon.
// where names the offending config in a rejection message.
//
// A strip with no lamps but ShowCheck set is fine — the rollup alone is a
// useful thing to pin to a page — but a strip with neither renders nothing at
// all, which is a mistake rather than a choice.
func validateLampStripConfig(cfg *dashboardLampStripConfig, where string) string {
	if cfg == nil {
		return "lamp strip requires config: " + where
	}
	if len(cfg.Title) > gaugeGroupTitleMaxLen {
		return "lamp strip title too long: " + where
	}
	if len(cfg.Lamps) == 0 && !cfg.ShowCheck {
		return "lamp strip needs at least one lamp or the check indicator: " + where
	}
	if len(cfg.Lamps) > lampStripMaxLamps {
		return "lamp strip has too many lamps: " + where
	}
	for _, lamp := range cfg.Lamps {
		path := strings.TrimSpace(lamp.Path)
		if lamp.EquipmentID != "" {
			// A lamp for a piece of equipment (ADR 0187) reads a suffix of the
			// item's source; the two forms never mix.
			suffix := strings.TrimSpace(lamp.Suffix)
			if path != "" {
				return "a lamp for equipment reads a suffix, not a path: " + where
			}
			if len(lamp.EquipmentID) > equipmentIDMaxLen {
				return "lamp equipment id too long: " + where
			}
			if len(suffix) > dashboardSuffixMaxLen || !dashboardSuffixPattern.MatchString(suffix) {
				return "lamp needs a valid reading name: " + where
			}
			if lamp.SourceGroup != "" && !validSourceGroup(sourceGroup(lamp.SourceGroup)) {
				return "unknown lamp source group " + lamp.SourceGroup + ": " + where
			}
		} else {
			if lamp.Suffix != "" {
				return "a lamp that reads a path takes no suffix: " + where
			}
			if lamp.SourceGroup != "" {
				return "a lamp that reads a path takes no source group: " + where
			}
			if path == "" {
				return "lamp requires a SignalK path: " + where
			}
			if len(path) > gaugePathMaxLen {
				return "lamp path too long: " + where
			}
		}
		if len(lamp.Label) > lampStripLabelMaxLen {
			return "lamp label too long: " + where
		}
		if len(lamp.Group) > lampStripGroupMaxLen {
			return "lamp group too long: " + where
		}
		if lamp.Icon != "" && !lampIconNames[lamp.Icon] {
			return "unknown lamp icon: " + where
		}
	}
	return ""
}

// validateGaugeGroupWidget guards the third operator-configured widget. Members
// go through validateGaugeConfig, so a group can never hold a gauge a
// standalone widget would have rejected.
//
// Duplicate paths within a group are deliberately allowed: the same value shown
// twice in two units is a legitimate thing to want.
func validateGaugeGroupWidget(w dashboardLayoutItem) string {
	token := strings.TrimPrefix(w.ID, gaugeGroupWidgetIDPrefix)
	if !embedWidgetTokenPattern.MatchString(token) {
		return "invalid gauge group widget id: " + w.ID
	}
	if w.Embed != nil {
		return "embed config not allowed on gauge group widget: " + w.ID
	}
	if w.Gauge != nil {
		return "gauge config not allowed on gauge group widget: " + w.ID
	}
	if w.Lamps != nil {
		return "lamp config not allowed on gauge group widget: " + w.ID
	}
	if w.Cluster != nil {
		return "cluster config not allowed on gauge group widget: " + w.ID
	}
	if w.PoiMap != nil {
		return "poi map config not allowed on gauge group widget: " + w.ID
	}
	if w.Floorplan != nil {
		return "floorplan config not allowed on gauge group widget: " + w.ID
	}
	if w.GaugeGroup == nil {
		return "gauge group widget requires gaugeGroup config: " + w.ID
	}
	if len(w.GaugeGroup.Title) > gaugeGroupTitleMaxLen {
		return "gauge group title too long: " + w.ID
	}
	if len(w.GaugeGroup.Gauges) == 0 {
		return "gauge group requires at least one gauge: " + w.ID
	}
	if len(w.GaugeGroup.Gauges) > gaugeGroupMaxGauges {
		return "gauge group has too many gauges: " + w.ID
	}
	if w.GaugeGroup.Columns != nil && (*w.GaugeGroup.Columns < 1 || *w.GaugeGroup.Columns > gaugeGroupMaxColumns) {
		return "gauge group columns out of range: " + w.ID
	}
	if w.GaugeGroup.Hero != nil && (*w.GaugeGroup.Hero < 0 || *w.GaugeGroup.Hero >= len(w.GaugeGroup.Gauges)) {
		return "gauge group hero out of range: " + w.ID
	}
	if msg := validateTileSource(w.GaugeGroup.Source, w.ID); msg != "" {
		return msg
	}
	kind := sourceGroup(w.GaugeGroup.EquipmentKind)
	if w.GaugeGroup.EquipmentKind == "" {
		if w.GaugeGroup.EquipmentID != "" {
			return "gauge group names an equipment item but no equipment kind: " + w.ID
		}
	} else if !validSourceGroup(kind) || kind == sourceSwitch || isExtraGroup(kind) {
		return "unknown gauge group equipment kind: " + w.GaugeGroup.EquipmentKind
	}
	if len(w.GaugeGroup.EquipmentID) > equipmentIDMaxLen {
		return "gauge group equipment id too long: " + w.ID
	}
	for _, g := range w.GaugeGroup.Gauges {
		if kind == "" {
			if msg := validateGaugeConfig(g, w.ID); msg != "" {
				return msg
			}
			continue
		}
		if msg := validateSlotConfig(g, w.GaugeGroup.EquipmentID != "", w.ID); msg != "" {
			return msg
		}
	}
	return ""
}

// validatePoiMapWidget guards the sixth operator-configured widget: a moving
// map of nearby points of interest (ADR 0091). Range and categories reuse
// GET /api/poi's own bounds (poiRadiusNmMin/Max, isValidPOICategory) exactly,
// so a config that validates here can never be rejected by the endpoint it
// goes on to call.
func validatePoiMapWidget(w dashboardLayoutItem) string {
	token := strings.TrimPrefix(w.ID, poiMapWidgetIDPrefix)
	if !embedWidgetTokenPattern.MatchString(token) {
		return "invalid poi map widget id: " + w.ID
	}
	if w.Embed != nil || w.Gauge != nil || w.GaugeGroup != nil || w.Lamps != nil || w.Cluster != nil || w.Floorplan != nil {
		return "only poi map config is allowed on a poi map widget: " + w.ID
	}
	if w.PoiMap == nil {
		return "poi map widget requires poiMap config: " + w.ID
	}
	if len(w.PoiMap.Title) > gaugeGroupTitleMaxLen {
		return "poi map title too long: " + w.ID
	}
	if w.PoiMap.RangeNm < poiRadiusNmMin || w.PoiMap.RangeNm > poiRadiusNmMax {
		return fmt.Sprintf("poi map range must be between %g and %g: %s", poiRadiusNmMin, poiRadiusNmMax, w.ID)
	}
	if len(w.PoiMap.Categories) == 0 {
		return "poi map requires at least one category: " + w.ID
	}
	for _, category := range w.PoiMap.Categories {
		if !isValidPOICategory(category) {
			return "unknown poi map category: " + category
		}
	}
	if !validPoiMapLayouts[w.PoiMap.Layout] {
		return "unknown poi map layout: " + w.PoiMap.Layout
	}
	if w.PoiMap.SummaryCycleSeconds != 0 &&
		(w.PoiMap.SummaryCycleSeconds < poiMapSummaryCycleSecondsMin || w.PoiMap.SummaryCycleSeconds > poiMapSummaryCycleSecondsMax) {
		return fmt.Sprintf("poi map summary cycle seconds must be between %d and %d: %s",
			poiMapSummaryCycleSecondsMin, poiMapSummaryCycleSecondsMax, w.ID)
	}
	return ""
}

// gaugeBoundPaths returns every SignalK path any gauge on any page is bound to,
// standalone gauges and gauge-group members alike.
// The stream uses it to push exactly those values and no more — the backend
// already owns the page config, so no subscription protocol is needed.
func gaugeBoundPaths() []string {
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()

	// Read once for the whole walk: a tile that shows an equipment item binds
	// the item's source plus a suffix (ADR 0187), so the paths move with the
	// item. A tile whose item is gone, unmapped or unpicked binds nothing and
	// shows that, rather than falling back to a path it once held.
	ix := currentEquipmentIndex()

	seen := map[string]bool{}
	var paths []string
	add := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		paths = append(paths, path)
	}
	addSlot := func(equipmentID string, slot dashboardGaugeConfig) {
		if resolved, _, ok := ix.resolveSlot(equipmentID, slot); ok {
			add(resolved.Path)
		}
	}

	for _, page := range dashboardPagesState {
		for _, r := range floorplanEquipmentReadings(page.Widgets) {
			if path, ok := ix.floorplanReadingPath(r); ok {
				add(path)
			}
		}
		for _, widget := range page.Widgets {
			// Takes floorplans.mu under dashboardPagesMu, the lock order
			// floorplans.go sets.
			if widget.Floorplan != nil {
				for _, id := range widget.Floorplan.Plans {
					for _, path := range floorplanLightPaths(id) {
						add(path)
					}
				}
			}
			if widget.Gauge != nil {
				add(widget.Gauge.Path)
			}
			// A group's members are bound paths too. Miss them and every gauge
			// in every group renders the structural dash forever, silently.
			if widget.GaugeGroup != nil {
				for _, g := range widget.GaugeGroup.Gauges {
					if widget.GaugeGroup.EquipmentKind == "" {
						add(g.Path)
					} else {
						addSlot(widget.GaugeGroup.EquipmentID, g)
					}
				}
			}
			// Every widget that binds a path must register here. This walker
			// is the single point at which a bound path becomes a pushed
			// value; omitting a widget kind leaves it permanently blank with
			// nothing in any log to say why.
			if widget.Lamps != nil {
				for _, lamp := range widget.Lamps.Lamps {
					if path, ok := ix.resolveLamp(lamp); ok {
						add(path)
					}
				}
			}
			if widget.Cluster != nil {
				id := widget.Cluster.EquipmentID
				addSlot(id, widget.Cluster.Ring)
				addSlot(id, widget.Cluster.Centre)
				for _, corner := range widget.Cluster.Corners {
					for _, row := range corner.Rows {
						addSlot(id, row)
					}
				}
				for _, slot := range widget.Cluster.Arcs.slots() {
					if slot != nil {
						addSlot(id, *slot)
					}
				}
				for _, slot := range widget.Cluster.Footer.readSlots() {
					if slot != nil {
						addSlot(id, *slot)
					}
				}
				if widget.Cluster.Fuel != nil {
					for _, bar := range widget.Cluster.Fuel.Bars {
						// The capacity too. Forgetting it is the subtler
						// failure: the bars still draw and only the litres and
						// the total are dashes, which reads as a units problem
						// rather than a missing subscription.
						if level, capacity, ok := ix.resolveTank(bar.TankID); ok {
							add(level)
							add(capacity)
						}
					}
				}
			}
		}
	}

	// The ribbon (ADR 0082) is vessel-level rather than per-page, but its
	// lamps are bound paths exactly like a page lamp strip's: miss it here
	// and every ribbon lamp renders permanently blank with nothing in any
	// log to say why, the same failure mode this walker exists to prevent.
	if dashboardRibbonState != nil {
		for _, lamp := range dashboardRibbonState.Lamps {
			if path, ok := ix.resolveLamp(lamp); ok {
				add(path)
			}
		}
	}

	sort.Strings(paths)
	return paths
}

// dashboardRoutes returns the /api routes for dashboard pages and the pinned ribbon.
// Each row carries its own auth tier (docs/adr/0177).
func dashboardRoutes() []apiRoute {
	return refuseUnreadDashboardPages([]apiRoute{
		{http.MethodGet, "/api/dashboard-pages", tierRead, listDashboardPagesHandler},
		{http.MethodGet, "/api/dashboard-pages/:id", tierRead, getDashboardPageHandler},

		// The pinned indicator ribbon (ADR 0082): one vessel-level lamp strip,
		// promoted out of the per-page widget above.
		{http.MethodGet, "/api/dashboard-ribbon", tierRead, getDashboardRibbonHandler},
		{http.MethodPost, "/api/dashboard-pages", tierWrite, createDashboardPageHandler},
		{http.MethodPut, "/api/dashboard-pages/order", tierWrite, reorderDashboardPagesHandler},
		{http.MethodPatch, "/api/dashboard-pages/:id", tierWrite, patchDashboardPageHandler},
		{http.MethodDelete, "/api/dashboard-pages/:id", tierWrite, deleteDashboardPageHandler},
		{http.MethodPut, "/api/dashboard-ribbon", tierWrite, putDashboardRibbonHandler},
	})
}
