package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/labstack/echo/v4"
)

// This file serves the onboard assistant's HTTP API (ADR 0093): readiness,
// conversation CRUD, and the SSE message endpoint that drives
// assistant_run.go's agentic loop. Every handler here reads globalAssistantStore
// and globalSecretsStore directly (the same package-level-var pattern as the
// rest of the settings/secrets handlers), so tests swap those in rather than
// constructing handlers with store arguments.

// assistantMaxMessageChars bounds one operator message. 8000 characters is
// generous for a passage-planning question and rules out an accidental
// paste of an entire document landing in the chat-completion request.
const assistantMaxMessageChars = 8000

// assistantTitleMaxRunes bounds a conversation's auto-derived title (the
// first user message, cut at a word boundary) so the conversation list
// panel's truncated row still reads as a sentence rather than a mid-word cut.
const assistantTitleMaxRunes = 60

// documentAttachmentsPerMessageCap bounds how many documents (ADR 0106) one
// message may attach. Ten is already more than a single question would
// plausibly need at once; the cap exists so a malformed or hostile client
// can't force postAssistantMessageHandler into resolving an unbounded list
// of document ids (each a database read) before it will even start a run.
const documentAttachmentsPerMessageCap = 10

// assistantScreenFieldMaxRunes bounds each field of a POST's screen context
// (panel/section/page). These are short UI identifiers, not operator text,
// so this is a defensive cap rather than a real limit any legitimate caller
// approaches - it exists so a malformed or hostile client can never grow the
// system prompt through this path.
const assistantScreenFieldMaxRunes = 80

// trimmedAssistantScreenField trims s and caps it at
// assistantScreenFieldMaxRunes runes, for one field of a POST's screen
// context (postAssistantMessageHandler).
func trimmedAssistantScreenField(s string) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > assistantScreenFieldMaxRunes {
		runes = runes[:assistantScreenFieldMaxRunes]
	}
	return string(runes)
}

// assistantScreenAlarmIDMaxRunes bounds an alarm id in the screen context. A
// collision alarm's id carries a vessel urn, longer than the other fields.
const assistantScreenAlarmIDMaxRunes = 200

// trimmedAssistantScreenAlarmID trims an alarm id and drops it when it is over
// the cap: a truncated id would name a different alarm.
func trimmedAssistantScreenAlarmID(s string) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > assistantScreenAlarmIDMaxRunes {
		return ""
	}
	return s
}

// assistantReadiness is what GET /api/assistant/status reports, and what
// postAssistantMessageHandler checks before it will start a run. Problem is
// empty exactly when the assistant is ready to answer; it never causes a
// non-2xx response for the status endpoint itself (ADR 0093: the operator
// must always be able to see why the assistant can't run).
type assistantReadiness struct {
	Enabled    bool   `json:"enabled"`
	Configured bool   `json:"configured"`
	Model      string `json:"model"`
	// DocumentModel is assistant.document_model (ADR 0106): a separate
	// setting from Model, read here (buildSettingsPayload already parsed it
	// out of the same settings read) purely so document-only callers don't
	// have to re-read settings themselves. It deliberately plays no part in
	// Problem below - Problem gates chat (assistant/status, assistant/run),
	// and a blank document model must never make chat report not-ready.
	// documentEnrichReadinessProblem (documents_enrich.go) is what actually
	// enforces it, for the document upload/reindex handlers and the
	// indexer's enrich stage only.
	DocumentModel string `json:"document_model"`
	// EmbeddingModel and EmbeddingDimensions are assistant.embedding_model/
	// embedding_dimensions (E1b): the document library's semantic-search
	// settings, read here for the same reason DocumentModel is - so a
	// document-search caller doesn't have to re-read settings on its own.
	// Like DocumentModel, they play no part in Problem below: chat must
	// stay ready regardless of whether semantic search is configured, and a
	// blank embedding model is document search's own concern to report, not
	// chat's.
	EmbeddingModel      string `json:"embedding_model"`
	EmbeddingDimensions int    `json:"embedding_dimensions"`
	// WebSearch is assistant.web_search: whether search_web is offered to
	// the model. Plays no part in Problem.
	WebSearch bool   `json:"web_search"`
	Problem   string `json:"problem,omitempty"`
}

const openRouterModelsListURL = "https://openrouter.ai/api/v1/models"

// assistantRunnerOptions is what a run is configured with beyond its tools:
// how the auto router may choose a model, and whether to log every round.
type assistantRunnerOptions struct {
	AllowedModels  []string
	ExcludedModels []string
	CostTier       string
	// VerboseRunLog is the operator's "Verbose run log" setting: one log line
	// per round of a run.
	VerboseRunLog bool
	// Unattended is a run with nobody watching (a watch or alarm review).
	Unattended bool
	// SubmitTool names the tool an unattended run files its result with. The
	// forced final answer keeps that tool and no other, so a run that ran out
	// of rounds can still file with what it has.
	SubmitTool string
	// ReasoningEffort is the Thinking setting: "", "low", "medium" or "high".
	// Blank sends no reasoning key at all.
	ReasoningEffort string
}

type assistantModelOption struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Price      float64 `json:"price"`
	CreatedAt  string  `json:"created_at"`
	Throughput float64 `json:"throughput"`
	Latency    float64 `json:"latency"`
	Popularity float64 `json:"popularity"`

	// SupportsTools and SupportsImages are what the cached catalogue is
	// filtered on per request (capability query parameter). They are not
	// part of the response.
	SupportsTools  bool `json:"-"`
	SupportsImages bool `json:"-"`
}

var assistantOpenRouterDoer openRouterDoer = openRouterHTTPClient

// checkAssistantReadiness reads settings and the OpenRouter key once and
// decides whether the assistant can run. apiKey is returned only when
// Problem is empty - a caller with a non-empty Problem should never see the
// key at all, however unusable a partial reading might otherwise seem. A
// failed settings or secrets-store read is a genuine 500 (a bug or a broken
// disk, not "not configured"), so it is returned as an error rather than
// folded into Problem (AGENTS.md's fallback policy: don't mask an upstream
// failure as a configuration problem).
func checkAssistantReadiness(settingsPath string) (assistantReadiness, string, error) {
	settings, err := readSettings(settingsPath)
	if err != nil {
		return assistantReadiness{}, "", fmt.Errorf("read settings for assistant readiness: %w", err)
	}
	payload := buildSettingsPayload(settings)

	readiness := assistantReadiness{
		Enabled:             payload.Assistant.Enabled,
		Model:               payload.Assistant.Model,
		DocumentModel:       payload.Assistant.DocumentModel,
		EmbeddingModel:      payload.Assistant.EmbeddingModel,
		EmbeddingDimensions: payload.Assistant.EmbeddingDimensions,
		WebSearch:           payload.Assistant.WebSearch,
	}

	apiKey, ok, err := globalSecretsStore.Get("OPENROUTER_API_KEY")
	if err != nil {
		return assistantReadiness{}, "", fmt.Errorf("read OpenRouter API key: %w", err)
	}
	apiKey = strings.TrimSpace(apiKey)
	readiness.Configured = ok && apiKey != ""

	switch {
	case !readiness.Enabled:
		readiness.Problem = "The assistant is switched off. Enable it in Settings → Assistant."
	case !readiness.Configured:
		readiness.Problem = "No OpenRouter API key is configured. Add one in Settings → Assistant."
	case strings.TrimSpace(readiness.Model) == "":
		readiness.Problem = "No assistant model is configured. Set one in Settings → Assistant."
	}

	if readiness.Problem != "" {
		return readiness, "", nil
	}
	return readiness, apiKey, nil
}

// assistantRunnerFace is what assistant_run.go's *assistantRunner
// implements. postAssistantMessageHandler depends on this interface, not
// the concrete type, so tests can substitute a whole-run fake
// (fakeAssistantRunner, assistant_handlers_test.go) instead of scripting an
// OpenRouter doer for every handler-level test. systemStable/systemLive are
// assistant_prompt.go's assistantSystemPromptParts split, kept separate all
// the way to here so assistant_run.go's assistantSystemMessage can mark an
// Anthropic model's cache_control breakpoint at the boundary between them.
type assistantRunnerFace interface {
	run(ctx context.Context, systemStable, systemLive string, history []openRouterMessage) (assistantReply, error)
}

// assistantConversationTitle derives a conversation's title from its first
// user message: the first assistantTitleMaxRunes runes, trimmed back to the
// last space so the title never ends mid-word. Falling back to a hard cut
// when no space is found (e.g. one very long token) is preferable to
// returning nothing.
func assistantConversationTitle(content string) string {
	runes := []rune(content)
	if len(runes) <= assistantTitleMaxRunes {
		return content
	}
	truncated := runes[:assistantTitleMaxRunes]
	for i := len(truncated) - 1; i > 0; i-- {
		if truncated[i] == ' ' {
			return string(truncated[:i])
		}
	}
	return string(truncated)
}

func assistantSummaryTitle(content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return ""
	}

	lines := strings.Split(trimmed, "\n")
	start := -1
	for i, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), "## Spoken summary") {
			start = i + 1
			break
		}
	}
	if start == -1 {
		return ""
	}

	var section []string
	for i := start; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			if len(section) > 0 {
				section = append(section, "")
			}
			continue
		}
		if strings.HasPrefix(line, "## ") {
			break
		}
		section = append(section, line)
	}

	text := strings.Join(section, " ")
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}

	// Strip common markdown emphasis and links, then collapse whitespace so the
	// title is readable as a short label in the list column.
	re := regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	text = re.ReplaceAllString(text, "$1")
	text = strings.NewReplacer("`", "", "**", "", "__", "", "*", "", "_", "").Replace(text)
	text = strings.Join(strings.Fields(text), " ")
	text = strings.Trim(text, "-:;,. ")
	if text == "" {
		return ""
	}
	return assistantConversationTitle(text)
}

// assistantSettingsPath resolves settings.yaml the same way every other
// handler in this package does (signalk.go's handlers each inline this
// getEnv call rather than sharing a helper).
func assistantSettingsPath() string {
	return getEnv("SETTINGS_FILE", "../settings.yaml")
}

// GET /api/assistant/status
func assistantStatusHandler(c echo.Context) error {
	readiness, _, err := checkAssistantReadiness(assistantSettingsPath())
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, readiness)
}

// GET /api/assistant/models
// assistantModelsCacheTTL bounds how long a parsed OpenRouter model
// catalogue is reused. Every debounced keystroke in Settings > Assistant's
// model search, every page turn and every sort change used to refetch
// OpenRouter's whole /models catalogue, read the whole body and reparse it
// from scratch; the catalogue itself changes on the order of days, so 15
// minutes keeps this off the request path for the overwhelming majority of
// that traffic while still picking up a newly listed or removed model the
// same day.
const assistantModelsCacheTTL = 15 * time.Minute

// assistantModelsFetchTimeout bounds one upstream catalogue fetch.
// assistantModelsCache.get holds its mutex across the whole fetch (see
// below), so an unbounded request here would hang every other caller
// queued behind it forever, not just this one.
const assistantModelsFetchTimeout = 30 * time.Second

// assistantModelsCache holds the last parsed OpenRouter model catalogue.
// This is not keyed by the OpenRouter API key: fetchAssistantModelsFromOpenRouter
// sends no Authorization header at all (checked - the /models list is
// fetched anonymously with no filter query), so every caller gets the same
// catalogue and one shared cache entry is correct. It holds every model the
// upstream lists; the tools or images capability filter is applied per
// request.
//
// get's mutex is held across the whole upstream fetch, not just the
// read/write of the cached fields, so concurrent callers who all miss the
// cache at once (a keystroke and a page change landing together) queue on
// each other rather than each firing their own upstream request - only the
// first actually calls OpenRouter, the rest see the freshly-populated cache
// once they get the lock.
type assistantModelsCache struct {
	mu        sync.Mutex
	models    []assistantModelOption
	fetchedAt time.Time
}

var globalAssistantModelsCache = &assistantModelsCache{}

// get returns the cached catalogue when it is still within
// assistantModelsCacheTTL of fetchedAt, otherwise calls fetch, caches
// whatever it returns, and returns that. A fetch error is never masked by
// serving a stale catalogue past its TTL (AGENTS.md's fallback policy) - it
// is returned as-is and nothing is cached, so the very next caller retries
// cleanly rather than being stuck behind a cached error.
func (c *assistantModelsCache) get(now time.Time, fetch func() ([]assistantModelOption, error)) ([]assistantModelOption, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.models != nil && now.Before(c.fetchedAt.Add(assistantModelsCacheTTL)) {
		return c.models, nil
	}

	models, err := fetch()
	if err != nil {
		return nil, err
	}
	c.models = models
	c.fetchedAt = now
	return c.models, nil
}

// fetchAssistantModelsFromOpenRouter fetches and parses OpenRouter's whole
// model catalogue, tagged with what each model supports (tools, image input):
// one upstream call, no search/sort/paging
// applied - those happen afterward, in memory, over whatever this returns
// (assistantModelsHandler). Called through assistantModelsCache.get, never
// directly by the handler.
//
// This uses a background context bounded by assistantModelsFetchTimeout
// rather than any one HTTP request's context: the fetch may be serving
// several callers at once (assistantModelsCache merges concurrent misses
// into the one in flight), and a browser tab closing mid-fetch must not
// cancel the request the other callers are waiting on.
func fetchAssistantModelsFromOpenRouter() ([]assistantModelOption, error) {
	ctx, cancel := context.WithTimeout(context.Background(), assistantModelsFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, openRouterModelsListURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build openrouter models request: %w", err)
	}

	resp, err := assistantOpenRouterDoer.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openrouter models request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read openrouter models response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openrouter models endpoint returned non-2xx (status %d)", resp.StatusCode)
	}

	var parsed struct {
		Data []struct {
			ID                  string   `json:"id"`
			Name                string   `json:"name"`
			SupportedParameters []string `json:"supported_parameters"`
			Architecture        struct {
				InputModalities []string `json:"input_modalities"`
			} `json:"architecture"`
			Created   int64  `json:"created"`
			CreatedAt string `json:"created_at"`
			Pricing   struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
			} `json:"pricing"`
			TopProvider struct {
				Throughput float64 `json:"throughput"`
				Latency    float64 `json:"latency"`
			} `json:"top_provider"`
			Throughput float64 `json:"throughput"`
			Latency    float64 `json:"latency"`
			Popularity float64 `json:"popularity"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("parse openrouter models response: %w", err)
	}

	models := make([]assistantModelOption, 0, len(parsed.Data))
	for _, model := range parsed.Data {
		name := strings.TrimSpace(model.Name)
		if name == "" {
			name = model.ID
		}
		throughput := model.TopProvider.Throughput
		if throughput == 0 {
			throughput = model.Throughput
		}
		latency := model.TopProvider.Latency
		if latency == 0 {
			latency = model.Latency
		}
		createdAt := strings.TrimSpace(model.CreatedAt)
		if createdAt == "" && model.Created > 0 {
			createdAt = time.Unix(model.Created, 0).UTC().Format(time.RFC3339)
		}
		models = append(models, assistantModelOption{
			ID:         model.ID,
			Name:       name,
			Price:      assistantModelPrice(model.Pricing.Prompt, model.Pricing.Completion),
			CreatedAt:  createdAt,
			Throughput: throughput,
			Latency:    latency,
			Popularity: model.Popularity,

			SupportsTools:  containsString(model.SupportedParameters, "tools"),
			SupportsImages: containsString(model.Architecture.InputModalities, "image"),
		})
	}
	return models, nil
}

// GET /api/assistant/models
//
// capability=tools (default) lists models that can call tools, the Mate
// chat requirement; capability=images lists models that accept image input,
// the document indexing requirement; capability=all applies no filter, for
// the web search model, which is called with no tools and no image input.
// Anything else is a 400.
func assistantModelsHandler(c echo.Context) error {
	capability := strings.TrimSpace(c.QueryParam("capability"))
	if capability == "" {
		capability = "tools"
	}
	if capability != "tools" && capability != "images" && capability != "all" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "capability must be tools, images or all"})
	}
	sortBy, sortDesc := assistantModelSortQuery(c.QueryParam("sort"), c.QueryParam("order"))
	searchQuery := c.QueryParam("q")
	page := intQueryParamWithDefault(c.QueryParam("page"), 1)
	pageSize := intQueryParamWithDefault(c.QueryParam("page_size"), 20)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	// The catalogue itself (every model OpenRouter lists) is cached; search, sort and paging below are applied in memory to a copy
	// of it on every request, so a debounced keystroke never refetches
	// OpenRouter (see assistantModelsCache).
	cached, err := globalAssistantModelsCache.get(time.Now(), fetchAssistantModelsFromOpenRouter)
	if err != nil {
		return c.JSON(http.StatusBadGateway, map[string]string{"error": err.Error()})
	}

	// A defensive copy: cached is the cache's own backing slice, and the
	// sort below mutates in place - sorting it directly would silently
	// reorder every other caller's cached catalogue too, and race with a
	// concurrent reader.
	models := make([]assistantModelOption, 0, len(cached))
	for _, model := range cached {
		if capability == "all" || (capability == "tools" && model.SupportsTools) || (capability == "images" && model.SupportsImages) {
			models = append(models, model)
		}
	}
	if strings.TrimSpace(searchQuery) != "" {
		filtered := make([]assistantModelOption, 0, len(models))
		for _, model := range models {
			if assistantModelMatchesQuery(model, searchQuery) {
				filtered = append(filtered, model)
			}
		}
		models = filtered
	}
	sort.SliceStable(models, func(i, j int) bool {
		return assistantModelLess(models[i], models[j], sortBy, sortDesc)
	})

	total := len(models)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	paged := models[start:end]

	return c.JSON(http.StatusOK, map[string]any{
		"models": paged,
		"page": map[string]any{
			"index":        page,
			"size":         pageSize,
			"total_models": total,
			"total_pages":  maxInt(1, int(math.Ceil(float64(total)/float64(pageSize)))),
		},
		"sort": map[string]any{
			"by":    sortBy,
			"order": ternaryOrder(sortDesc),
		},
	})
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), needle) {
			return true
		}
	}
	return false
}

func normalizeAssistantSearchText(value string) string {
	lower := strings.ToLower(value)
	return strings.Join(strings.FieldsFunc(lower, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r))
	}), " ")
}

func assistantModelMatchesQuery(model assistantModelOption, query string) bool {
	trimmedQuery := strings.TrimSpace(strings.ToLower(query))
	if trimmedQuery == "" {
		return true
	}
	idLower := strings.ToLower(model.ID)
	nameLower := strings.ToLower(model.Name)
	if strings.Contains(idLower, trimmedQuery) || strings.Contains(nameLower, trimmedQuery) {
		return true
	}

	normalizedHaystack := normalizeAssistantSearchText(model.ID + " " + model.Name)
	tokens := strings.Fields(normalizeAssistantSearchText(trimmedQuery))
	if len(tokens) == 0 {
		return false
	}
	for _, token := range tokens {
		if !strings.Contains(normalizedHaystack, token) {
			return false
		}
	}
	return true
}

func assistantModelPrice(prompt, completion string) float64 {
	promptPrice, _ := strconv.ParseFloat(strings.TrimSpace(prompt), 64)
	completionPrice, _ := strconv.ParseFloat(strings.TrimSpace(completion), 64)
	if promptPrice <= 0 && completionPrice <= 0 {
		return 0
	}
	if promptPrice <= 0 {
		return completionPrice
	}
	if completionPrice <= 0 {
		return promptPrice
	}
	return (promptPrice + completionPrice) / 2.0
}

func assistantModelSortQuery(sortByRaw, orderRaw string) (string, bool) {
	sortBy := strings.TrimSpace(strings.ToLower(sortByRaw))
	order := strings.TrimSpace(strings.ToLower(orderRaw))
	desc := order == "desc"
	switch sortBy {
	case "price":
		if order == "" {
			desc = false
		}
		return "price", desc
	case "throughput":
		if order == "" {
			desc = true
		}
		return "throughput", desc
	case "latency":
		if order == "" {
			desc = false
		}
		return "latency", desc
	case "popular":
		if order == "" {
			desc = true
		}
		return "popular", desc
	case "newest":
		if order == "" {
			desc = true
		}
		return "newest", desc
	default:
		return "popular", true
	}
}

func assistantModelLess(a, b assistantModelOption, sortBy string, desc bool) bool {
	cmp := 0
	switch sortBy {
	case "price":
		cmp = compareFloat(a.Price, b.Price)
	case "throughput":
		cmp = compareFloat(a.Throughput, b.Throughput)
	case "latency":
		cmp = compareFloat(a.Latency, b.Latency)
	case "newest":
		cmp = compareString(a.CreatedAt, b.CreatedAt)
	default:
		cmp = compareFloat(a.Popularity, b.Popularity)
	}
	if cmp == 0 {
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	}
	if desc {
		return cmp > 0
	}
	return cmp < 0
}

func compareFloat(a, b float64) int {
	if a == b {
		return 0
	}
	if a > b {
		return 1
	}
	return -1
}

func compareString(a, b string) int {
	if a == b {
		return 0
	}
	if a > b {
		return 1
	}
	return -1
}

func intQueryParamWithDefault(value string, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func ternaryOrder(desc bool) string {
	if desc {
		return "desc"
	}
	return "asc"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// GET /api/assistant/conversations
func listAssistantConversationsHandler(c echo.Context) error {
	conversations, err := globalAssistantStore.ListConversations()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	if conversations == nil {
		conversations = []assistantConversation{}
	}
	return c.JSON(http.StatusOK, map[string]any{"conversations": conversations})
}

// assistantConversationSearchResult is one row of the conversation search
// response: the list panel's fields plus a short snippet of the best matching
// message, absent when only the title matched.
type assistantConversationSearchResult struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updated_at"`
	Snippet   string    `json:"snippet,omitempty"`
}

// GET /api/assistant/conversations/search?q=...
// Matches words in the title or in any user or assistant message. An empty
// query is a 400: the list endpoint is the way to ask for everything.
func searchAssistantConversationsHandler(c echo.Context) error {
	q := strings.TrimSpace(c.QueryParam("q"))
	if q == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "q is required"})
	}
	hits, err := globalAssistantStore.SearchConversations(q, assistantConversationSearchOptions{Limit: 30})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	results := make([]assistantConversationSearchResult, 0, len(hits))
	for _, h := range hits {
		r := assistantConversationSearchResult{ID: h.ID, Title: h.Title, UpdatedAt: h.UpdatedAt}
		if len(h.Excerpts) > 0 {
			r.Snippet = h.Excerpts[0].Text
		}
		results = append(results, r)
	}
	return c.JSON(http.StatusOK, map[string]any{"results": results})
}

// POST /api/assistant/conversations
func createAssistantConversationHandler(c echo.Context) error {
	var body struct {
		Title string `json:"title"`
		// WatchRunID links a chat opened with "Ask Mate about this run" to that
		// run, so the next review of the watch reads the skipper's replies.
		WatchRunID string `json:"watch_run_id"`
	}
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}

	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = "New conversation"
	}
	runID := strings.TrimSpace(body.WatchRunID)
	if len([]rune(runID)) > assistantScreenAlarmIDMaxRunes {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "watch_run_id is too long"})
	}

	conv, err := globalAssistantStore.CreateConversationForWatchRun(title, runID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusCreated, conv)
}

// GET /api/assistant/conversations/:id
func getAssistantConversationHandler(c echo.Context) error {
	id := c.Param("id")

	conv, ok, err := globalAssistantStore.GetConversation(id)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	if !ok {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "conversation not found"})
	}

	// A summary note the operator has since deleted reads as no note (ADR
	// 0162); that is state, not a masked error.
	liveNote, err := liveAssistantSummaryNoteID(conv)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	conv.SummaryNoteID = nil
	if liveNote != "" {
		conv.SummaryNoteID = &liveNote
	}

	messages, err := globalAssistantStore.ListMessages(id)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	if messages == nil {
		messages = []assistantMessage{}
	}

	// The thread needs the runs that gave no answer, in full, to show them in
	// their place, and for the rest only which answer each belongs to, so the
	// answer can offer its Run details (ADR 0240).
	runs, err := globalAssistantStore.ListRuns(id)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	listed := make([]any, 0, len(runs))
	for _, run := range runs {
		if run.AnswerMessageID == nil {
			listed = append(listed, run)
		} else {
			listed = append(listed, assistantRunRef{ID: run.ID, AnswerMessageID: *run.AnswerMessageID, ThoughtMs: run.ThoughtMs, Lookups: run.LookupCount, ReasoningKind: run.ReasoningKind})
		}
	}

	return c.JSON(http.StatusOK, map[string]any{"conversation": conv, "messages": messages, "runs": listed})
}

// assistantRunRef is how the conversation lists a run that gave an answer:
// which answer it belongs to, and what the answer's footer needs without
// loading the trace. ThoughtMs is null and ReasoningKind empty for a run stored
// before they were recorded.
type assistantRunRef struct {
	ID              string `json:"id"`
	AnswerMessageID string `json:"answer_message_id"`
	ThoughtMs       *int64 `json:"thought_ms"`
	Lookups         int    `json:"lookups"`
	ReasoningKind   string `json:"reasoning_kind"`
}

// GET /api/assistant/runs/:id
//
// One run's full trace: its rounds, timings and tool calls (ADR 0240).
func getAssistantRunTraceHandler(c echo.Context) error {
	run, ok, err := globalAssistantStore.GetRun(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	if !ok {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "run not found"})
	}
	return c.JSON(http.StatusOK, run)
}

// DELETE /api/assistant/conversations/:id
func deleteAssistantConversationHandler(c echo.Context) error {
	id := c.Param("id")

	if err := globalAssistantStore.DeleteConversation(id); err != nil {
		if errors.Is(err, errAssistantConversationNotFound) {
			return c.JSON(http.StatusNotFound, map[string]string{"error": "conversation not found"})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	// A watch (ADR 0160) has nowhere to report once its conversation is gone.
	globalAssistantWatches.cancel(id)
	return c.NoContent(http.StatusNoContent)
}

// assistantAttachmentError marks a failure in
// resolveAssistantMessageAttachments as the operator's mistake - too many
// ids, a duplicate, or one that doesn't name a document in
// globalDocumentStore - so postAssistantMessageHandler can answer 400
// rather than the 500 a genuine store failure gets.
type assistantAttachmentError struct {
	msg string
}

func (e *assistantAttachmentError) Error() string { return e.msg }

// resolveAssistantMessageAttachments validates a POST's attachment id list
// (ADR 0106) - at most documentAttachmentsPerMessageCap ids, none repeated,
// each naming a document that still exists in globalDocumentStore - and
// resolves it to the assistantAttachment rows AppendMessage stores,
// filename copied from the live document exactly once, at attach time
// (assistant_store.go's own doc comment on why: a later-deleted document
// must not lose its name from history already written). Called with an
// empty ids slice, this never touches globalDocumentStore at all - every
// existing attachment-free call site keeps working with no document store
// configured.
func resolveAssistantMessageAttachments(ids []string) ([]assistantAttachment, error) {
	if len(ids) > documentAttachmentsPerMessageCap {
		return nil, &assistantAttachmentError{msg: fmt.Sprintf("at most %d attachments are allowed", documentAttachmentsPerMessageCap)}
	}

	seen := make(map[string]bool, len(ids))
	out := make([]assistantAttachment, 0, len(ids))
	for _, raw := range ids {
		docID := strings.TrimSpace(raw)
		if seen[docID] {
			return nil, &assistantAttachmentError{msg: fmt.Sprintf("duplicate attachment %s", docID)}
		}
		seen[docID] = true

		if globalDocumentStore == nil {
			return nil, fmt.Errorf("the document store is not available")
		}
		doc, err := globalDocumentStore.Get(docID)
		if err != nil {
			if errors.Is(err, errDocumentNotFound) {
				return nil, &assistantAttachmentError{msg: fmt.Sprintf("unknown document %s", docID)}
			}
			return nil, err
		}
		out = append(out, assistantAttachment{DocumentID: doc.ID, Filename: doc.Filename})
	}
	return out, nil
}

// assistantDocumentLookup is assistantHistoryMessages' getDocument
// dependency, reading globalDocumentStore fresh on every call - so a
// summary that lands after an earlier turn still appears in the preamble
// built for this one (assistant_run.go). Guarded against a nil store
// (no upload has ever touched this process, or a test never called
// withTestDocumentStore) rather than left to panic on s.mu.Lock() through a
// nil receiver: every existing attachment-free call path must keep working
// with no document store configured at all.
func assistantDocumentLookup(id string) (document, error) {
	if globalDocumentStore == nil {
		return document{}, fmt.Errorf("the document store is not available")
	}
	return globalDocumentStore.Get(id)
}

// newAssistantRunner builds the production assistantRunnerFace: the shared
// OpenRouter HTTP client, the live tool dependencies, and emit wired
// straight through. A package-level var (not a plain function) so tests can
// substitute a fake whole-run implementation without touching
// postAssistantMessageHandler.
var newAssistantRunner = func(apiKey, model string, tools assistantToolDeps, options assistantRunnerOptions, emit assistantEmitter) assistantRunnerFace {
	return &assistantRunner{
		doer:    openRouterHTTPClient,
		apiKey:  apiKey,
		model:   model,
		options: options,
		tools:   tools,
		emit:    emit,
	}
}

// assistantTurnToolDeps is the tool dependencies for one turn. webSearch (the
// operator's setting) wires search_web's function, which is what makes the
// tool available: the offered tool list, the prompt and dispatch all read that
// one fact from these deps (ADR 0172).
func assistantTurnToolDeps(apiKey, settingsPath string, webSearch bool, today time.Time) assistantToolDeps {
	tools := assistantProductionToolDeps(settingsPath)
	tools.today = today
	tools.searchUsage = &assistantUsageSink{}
	if webSearch {
		// The model is read fresh on every call so a Settings change applies
		// to the very next search; a blank or unreadable model is an error,
		// never a substituted default.
		tools = tools.withWebSearch(openRouterHTTPClient, apiKey, func() (string, error) {
			settings, err := readSettings(settingsPath)
			if err != nil {
				return "", fmt.Errorf("web search failed: read settings: %w", err)
			}
			return buildSettingsPayload(settings).Assistant.WebSearchModel, nil
		})
	}
	return tools
}

// POST /api/assistant/conversations/:id/messages
//
// Order matters here (ADR 0093): validate the request body before touching
// any store or the network; check readiness before the conversation lookup,
// so an operator who hasn't configured the assistant yet gets that answer
// even for a conversation id that doesn't exist; check the conversation
// before the in-flight guard, so a stale tab polling a deleted conversation
// gets 404 rather than racing the guard; and only once all of that has
// passed does this write the SSE response headers. Once those headers are
// written, every remaining failure is reported as an SSE "error" event and
// this always returns nil - the response has already started, so there is
// no HTTP status left to change (mirrors telemetryStream's "a write error
// is an ordinary end to the request" reasoning).
//
// ADR 0105 ("the answer outlives the page"): everything above this point
// happens synchronously, exactly as before. From here on, the actual
// agentic run happens in a goroutine driven by a context derived from
// context.Background(), not this request's - see
// assistantRunRegistry.start's own doc comment. This handler's only job
// after starting that goroutine is to subscribe to the run's event log from
// the beginning and stream it to this particular client
// (streamAssistantRun); if that client disconnects, only this call
// returns - the run keeps going, and GET .../run is how a page (this tab
// reopened, or a different one) rejoins it.
func postAssistantMessageHandler(c echo.Context) error {
	id := c.Param("id")

	var body struct {
		Content string `json:"content"`
		// Spoken and Screen are both optional and turn-scoped (mate-voice-
		// assistant plan): an absent body field leaves assistantPromptContext's
		// Spoken/Screen at their zero value, which buildAssistantSystemPrompt
		// already renders as "say nothing about this" - a plain text-composer
		// question must produce byte-for-byte the same prompt it did before
		// these fields existed.
		Spoken bool                    `json:"spoken"`
		Screen *assistantScreenContext `json:"screen"`
		// Attachments is a list of document ids (ADR 0106), at most
		// documentAttachmentsPerMessageCap, resolved against
		// globalDocumentStore below before readiness is even checked - see
		// resolveAssistantMessageAttachments.
		Attachments []string `json:"attachments"`
	}
	if err := c.Bind(&body); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}
	content := strings.TrimSpace(body.Content)
	if len([]rune(content)) > assistantMaxMessageChars {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("content must be %d characters or fewer", assistantMaxMessageChars)})
	}

	// Attachments are validated before readiness and before a run starts
	// (ADR 0106): an unknown or duplicated document id is the operator's
	// mistake, not something worth an OpenRouter round trip or an in-flight
	// run to discover.
	attachments, attachErr := resolveAssistantMessageAttachments(body.Attachments)
	if attachErr != nil {
		if ase, ok := attachErr.(*assistantAttachmentError); ok {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": ase.Error()})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": attachErr.Error()})
	}

	if content == "" && len(attachments) == 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "content is required"})
	}

	settingsPath := assistantSettingsPath()
	readiness, apiKey, err := checkAssistantReadiness(settingsPath)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	if readiness.Problem != "" {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{"error": readiness.Problem})
	}
	params, err := assistantTurnParamsFromSettings(settingsPath, readiness, apiKey)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	// The boat's day is the server's to work out (ADR 0230). With no position
	// yet it stays zero, and a tool that needs it refuses with the reason.
	params.today, params.todayErr = boatToday()
	params.spoken = body.Spoken
	if body.Screen != nil {
		params.screen = &assistantScreenContext{
			Panel:   trimmedAssistantScreenField(body.Screen.Panel),
			Section: trimmedAssistantScreenField(body.Screen.Section),
			Page:    trimmedAssistantScreenField(body.Screen.Page),
			// Same 80-rune cap as the other fields; an id is 36 runes.
			DocumentID:    trimmedAssistantScreenField(body.Screen.DocumentID),
			DocumentTitle: trimmedAssistantScreenField(body.Screen.DocumentTitle),
			AlarmID:       trimmedAssistantScreenAlarmID(body.Screen.AlarmID),
			AlarmTitle:    trimmedAssistantScreenField(body.Screen.AlarmTitle),
			// A run id is a uuid; an over-long one is dropped, not cut.
			WatchRunID: trimmedAssistantScreenAlarmID(body.Screen.WatchRunID),
			WatchName:  trimmedAssistantScreenField(body.Screen.WatchName),
		}
	}

	if _, ok, err := globalAssistantStore.GetConversation(id); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	} else if !ok {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "conversation not found"})
	}

	runCtx, run, started := globalAssistantRuns.start(id)
	if !started {
		return c.JSON(http.StatusConflict, map[string]string{"error": "the assistant is still answering the previous message"})
	}

	previousMessages, err := globalAssistantStore.ListMessages(id)
	if err != nil {
		globalAssistantRuns.remove(id, run)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	isFirstMessage := len(previousMessages) == 0

	userRow, err := globalAssistantStore.AppendMessage(assistantMessage{ConversationID: id, Role: "user", Content: content, Attachments: attachments})
	if err != nil {
		globalAssistantRuns.remove(id, run)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	if isFirstMessage {
		// content titles the conversation as before; an attachment-only
		// message (content == "", checked above) instead titles it from the
		// first attachment's filename, so a blank-content upload never
		// leaves the conversation list showing "New conversation".
		title := content
		if title == "" && len(attachments) > 0 {
			title = attachments[0].Filename
		}
		if err := globalAssistantStore.SetTitle(id, assistantConversationTitle(title)); err != nil {
			globalAssistantRuns.remove(id, run)
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		}
	}
	previousMessages = append(previousMessages, userRow)

	if err := beginAssistantTurn(runCtx, run, id, previousMessages, params); err != nil {
		globalAssistantRuns.remove(id, run)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	writeAssistantRunSSEHeaders(c)
	streamAssistantRun(c.Request().Context(), run, 0, c.Response())
	return nil
}

// assistantTurnParams is everything beginAssistantTurn needs beyond the
// conversation itself: readiness and routing from settings, plus the
// turn-scoped fields a posted question carries.
type assistantTurnParams struct {
	apiKey       string
	model        string
	settingsPath string
	options      assistantRunnerOptions
	webSearch    bool
	today        time.Time
	todayErr     error // why today is zero, for the tools that need it
	spoken       bool
	screen       *assistantScreenContext
}

// assistantTurnParamsFromSettings reads the routing options for a turn. A
// failed settings read is an error, never a default.
func assistantTurnParamsFromSettings(settingsPath string, readiness assistantReadiness, apiKey string) (assistantTurnParams, error) {
	settingsMap, err := readSettings(settingsPath)
	if err != nil {
		return assistantTurnParams{}, fmt.Errorf("read settings for assistant routing: %w", err)
	}
	settingsPayload := buildSettingsPayload(settingsMap)
	return assistantTurnParams{
		apiKey:       apiKey,
		model:        readiness.Model,
		settingsPath: settingsPath,
		webSearch:    readiness.WebSearch,
		options: assistantRunnerOptions{
			AllowedModels:  settingsPayload.Assistant.AllowedModels,
			ExcludedModels: settingsPayload.Assistant.ExcludedModels,
			CostTier:       settingsPayload.Assistant.CostTier,
			VerboseRunLog:  settingsPayload.Assistant.VerboseRunLog,
			// Chat and the unattended reviews both read their options here.
			ReasoningEffort: settingsPayload.Assistant.ReasoningEffort,
		},
	}, nil
}

// beginAssistantTurn builds the prompt and history for one turn over
// messages (the conversation as persisted, the turn's own triggering row
// included) and launches the detached goroutine that runs it, persists the
// reply and finishes run (ADR 0105). The caller has already registered run
// via globalAssistantRuns.start; on an error returned here nothing was
// launched and the caller removes it. postAssistantMessageHandler and the
// end-of-watch handoff (ADR 0160, assistant_watch.go) both start turns here.
func beginAssistantTurn(runCtx context.Context, run *assistantRun, id string, messages []assistantMessage, p assistantTurnParams) error {
	// The store is read once: the run goroutine outlives the request and must
	// not look the global up again as it ends.
	store := globalAssistantStore
	pc := collectAssistantPromptContext(p.settingsPath, time.Now())
	pc.Spoken = p.spoken
	// One construction of the turn's tools: the prompt, the version stamped on
	// the answer and the runner that sends them to the model all read this.
	toolDeps := assistantTurnToolDeps(p.apiKey, p.settingsPath, p.webSearch, p.today)
	toolDeps.todayErr = p.todayErr
	pc.WebSearch = mateToolAvailable(toolDeps, "search_web")
	if p.screen != nil {
		pc.Screen = *p.screen
		// The watch is read by the server, never taken from the client.
		if pc.Screen.Panel == "anchor-watch" && toolDeps.anchorWatch != nil {
			_, active, loadErr := toolDeps.anchorWatch()
			if loadErr != "" {
				log.Printf("assistant: the anchor watch could not be read for the Anchor Watch screen context: %s", loadErr)
			}
			pc.Screen.AnchorWatch = anchorWatchScreenLine(active, loadErr)
		}
	}
	// Only a watch still sampling counts: during the end-of-watch turn the
	// watch is "reporting", and Mate is reading its report, not waiting on it.
	if watch, ok := globalAssistantWatches.get(id); ok && watch.Status == assistantWatchStatusWatching {
		pc.ActiveWatch = &watch
	}
	// Helmcentral converts the skipper's own positions so the model never has to.
	pc.OperatorPositions = operatorPositionsFromMessages(messages)
	systemStable, systemLive := assistantSystemPromptParts(pc)
	toolDefs := toolDeps.definitions()
	history, err := assistantHistoryMessages(messages, assistantDocumentLookup)
	if err != nil {
		return err
	}

	runner := newAssistantRunner(p.apiKey, p.model, toolDeps, p.options, run.append)
	// The conversation rides on the run's context so start_watch (ADR 0160)
	// knows where to report back.
	runCtx = withAssistantConversationID(runCtx, id)
	// The skipper's own words that start this turn, which remember_fact reads
	// to see whether they ask for a fact to be kept and state it.
	runCtx = withSkipperMessage(runCtx, skipperMessage(messages))
	// The run's trace (ADR 0240): the runner records its rounds here and the
	// goroutine below stores it however the run ends.
	// The runner takes the run's start just before its first request to the
	// model and tells the recorder, which tells the run: the trace, the rounds'
	// timings and the stream's clock all count from that one instant.
	recorder := &assistantRunRecorder{onStart: run.setStarted}
	runCtx = withAssistantRunRecorder(runCtx, recorder)
	afterSeq := 0
	if len(messages) > 0 {
		afterSeq = messages[len(messages)-1].Seq
	}
	// saveTrace stores the run (ADR 0240). answerID is empty when it gave no
	// answer. A failure to store is logged and does not undo the answer saved.
	// It returns what the stream tells the browser about the stored run, nil
	// when none was kept; a second call returns the first call's.
	saved := false
	var savedRef *mateRunRef
	saveTrace := func(answerID, model string, runErr error) *mateRunRef {
		if saved {
			return savedRef
		}
		saved = true
		// A run that failed before its first request never took a start.
		runStarted := recorder.startOr(assistantRunClock())
		rounds, stop := recorder.result()
		if stop == "" {
			// The runner never said (a test double, or a crash before it could).
			stop = assistantStopReasonFor("", runErr, run.wasCancelled(), false)
		}
		if answerID == "" && stop == assistantStopAnswered {
			// The run answered but the answer could not be stored.
			stop = assistantStopError
		}
		trace := assistantRunTrace{
			ConversationID: id,
			AfterSeq:       afterSeq,
			Model:          cmp.Or(model, recorder.lastModel(), p.model),
			StartedAt:      runStarted.UTC(),
			DurationMs:     time.Since(runStarted).Milliseconds(),
			StopReason:     stop,
			Budget:         p.options.budget().trace(),
			Rounds:         rounds,
		}
		if answerID != "" {
			trace.AnswerMessageID = &answerID
		}
		if runErr != nil {
			trace.Error = firstErrorLine(runErr)
		}
		stored, err := store.SaveRun(trace)
		if err != nil {
			log.Printf("assistant: store the trace of the run for conversation %s: %v", id, err)
			return nil
		}
		savedRef = &mateRunRef{ID: stored.ID, ThoughtMs: stored.ThoughtMs, Lookups: stored.LookupCount}
		return savedRef
	}

	// runCtx, not c.Request().Context(): this goroutine, and the run it
	// drives, must outlive this one HTTP request (ADR 0105). Only
	// run.cancel() (POST .../run/cancel) or the run ceiling (assistantRunCeiling), applied
	// inside runner.run itself, ever ends it early.
	go func() {
		defer globalAssistantRuns.remove(id, run)
		// A panic anywhere below - runner.run, SetTitle, AppendMessage,
		// GetConversation - only trips Echo's middleware.Recover on the
		// request goroutine, not this one, and this goroutine outlives the
		// request (ADR 0105). Left unrecovered it crashes the whole process,
		// taking anchor watch and alarm evaluation down with it. finish() is
		// safe to call more than once (see its own comment) so this costs
		// nothing on the normal paths, which already call it themselves.
		defer func() {
			if r := recover(); r != nil {
				log.Printf("assistant: run for conversation %s panicked: %v\n%s", id, r, debug.Stack())
				ref := saveTrace("", "", fmt.Errorf("the assistant run crashed: %v", r))
				run.append(mateErrorFor(fmt.Sprintf("the assistant run crashed: %v", r), ref))
				run.finish()
			}
		}()

		reply, runErr := runner.run(runCtx, systemStable, systemLive, history)
		if runErr != nil {
			ref := saveTrace("", reply.Model, runErr)
			if run.wasCancelled() {
				log.Printf("assistant: run for conversation %s stopped by the operator", id)
				run.append(mateErrorFor("stopped", ref))
			} else {
				log.Printf("assistant: run failed for conversation %s: %v", id, runErr)
				run.append(mateErrorFor(firstErrorLine(runErr), ref))
			}
			run.finish()
			return
		}
		log.Printf("assistant: conversation %s answered by %s in %d tool rounds, %d prompt + %d completion tokens, $%.4f",
			id, reply.Model, reply.ToolRounds, reply.PromptTokens, reply.CompletionTokens, reply.CostUSD)

		if summaryTitle := assistantSummaryTitle(reply.Content); summaryTitle != "" {
			if err := store.SetTitle(id, summaryTitle); err != nil {
				log.Printf("assistant: update conversation summary title for %s: %v", id, err)
				ref := saveTrace("", reply.Model, err)
				run.append(mateErrorFor(firstErrorLine(err), ref))
				run.finish()
				return
			}
		}

		// The assistant row is persisted before "message" is appended, so a
		// client that finds no run in progress (GET .../run -> 204) can
		// still read the answer straight from GET the conversation.
		assistantRow, err := store.AppendMessage(assistantMessage{
			ConversationID:   id,
			Role:             "assistant",
			Content:          reply.Content,
			Model:            reply.Model,
			PromptTokens:     reply.PromptTokens,
			CompletionTokens: reply.CompletionTokens,
			CostUSD:          reply.CostUSD,
			CachedTokens:     reply.CachedTokens,
			CacheWriteTokens: reply.CacheWriteTokens,
			ToolRounds:       reply.ToolRounds,
			PromptVersion:    assistantPromptVersion(pc.WebSearch, toolDefs),
			Proposals:        reply.Proposals,
			FormDrafts:       reply.FormDrafts,
			Cards:            reply.Cards,
		})
		if err != nil {
			log.Printf("assistant: persist reply for conversation %s: %v", id, err)
			ref := saveTrace("", reply.Model, err)
			run.append(mateErrorFor(firstErrorLine(err), ref))
			run.finish()
			return
		}

		ref := saveTrace(assistantRow.ID, reply.Model, nil)

		updatedConv, ok, err := store.GetConversation(id)
		if err != nil || !ok {
			log.Printf("assistant: reload conversation %s after reply: ok=%v err=%v", id, ok, err)
			run.append(mateErrorFor("failed to reload the conversation after the reply", ref))
			run.finish()
			return
		}

		run.append(mateMessageEvent{Message: assistantRow, Conversation: updatedConv, Run: ref})
		run.finish()
	}()
	return nil
}

// GET /api/assistant/conversations/:id/run
//
// ADR 0105: lets a page rejoin whatever reply is still being written after
// it left and came back - a navigation to another panel, a reload, an
// iPad's screen lock killing the original POST's fetch outright. If a run
// is in flight, this replays its whole event log so far and then streams
// live events exactly like the POST that started it did, until the run
// finishes or this client disconnects (which, same as the POST, never
// cancels the run - it only stops this particular subscription). If no run
// is in flight - the answer already finished, or nothing was ever asked -
// this responds 204 with no body; the caller already has GET
// .../conversations/:id for the finished answer, since the assistant row is
// always persisted before the run's own "message" event is appended.
func getAssistantRunHandler(c echo.Context) error {
	id := c.Param("id")

	run, ok := globalAssistantRuns.get(id)
	if !ok {
		return c.NoContent(http.StatusNoContent)
	}

	writeAssistantRunSSEHeaders(c)
	streamAssistantRun(c.Request().Context(), run, 0, c.Response())
	return nil
}

// POST /api/assistant/conversations/:id/run/cancel
//
// ADR 0105: the operator's own Stop button, now a real cancel rather than
// just closing the local SSE stream (which used to be all "stopping" a
// question meant, and never actually told the server to stop working). If a
// run is in flight for id, its context is cancelled; the run then ends with
// no assistant row persisted, the same outcome Stop already produced before
// this change, and every subscriber (this tab, and any other GET .../run
// listener) sees an "error" event with a short "stopped" message rather
// than the run's own internal cancellation error. Responds 204 whether or
// not a run was actually running, so this is safe to call more than once -
// a double click, or a Stop that lands just as the run was already
// finishing on its own.
func postAssistantRunCancelHandler(c echo.Context) error {
	id := c.Param("id")
	if run, ok := globalAssistantRuns.get(id); ok {
		run.cancel()
		// Answer only once the conversation is free: the run can take a
		// moment to unwind its OpenRouter call, and a question sent before
		// then would be refused with 409.
		select {
		case <-run.released:
		case <-c.Request().Context().Done():
			return c.Request().Context().Err()
		}
	}
	return c.NoContent(http.StatusNoContent)
}

// assistantRoutes returns the /api routes for the Mate assistant: conversations, proposals and form drafts.
// Each row carries its own auth tier (docs/adr/0177).
func assistantRoutes() []apiRoute {
	return []apiRoute{
		// Onboard OpenRouter-backed assistant (ADR 0093). Status and reading
		// a conversation's history are read-only, same tier as the other
		// read routes.
		{http.MethodGet, "/api/assistant/status", tierRead, assistantStatusHandler},
		{http.MethodGet, "/api/assistant/conversations", tierRead, listAssistantConversationsHandler},
		{http.MethodGet, "/api/assistant/conversations/search", tierRead, searchAssistantConversationsHandler},
		{http.MethodGet, "/api/assistant/conversations/:id", tierRead, getAssistantConversationHandler},
		// One run's trace, for the Run details view. Read tier: it reports what
		// already happened.
		{http.MethodGet, "/api/assistant/runs/:id", tierRead, getAssistantRunTraceHandler},

		// Rejoining a reply still being written (ADR 0105): replay-then-live
		// SSE if a run is in flight, 204 if not - read-only, same tier as
		// the conversation read above.
		{http.MethodGet, "/api/assistant/conversations/:id/run", tierRead, getAssistantRunHandler},
		{http.MethodGet, "/api/assistant/form-drafts/:id/content", tierRead, formDraftContentHandler},

		// The running watch for the chat's chip (ADR 0160), or 204. Read
		// tier: it only reports what is already running.
		{http.MethodGet, "/api/assistant/conversations/:id/watch", tierRead, getAssistantWatchHandler},
		{http.MethodPost, "/api/assistant/conversations", tierWrite, createAssistantConversationHandler},
		{http.MethodDelete, "/api/assistant/conversations/:id", tierWrite, deleteAssistantConversationHandler},

		// Every tool the assistant can call is read-only (a maintenance
		// proposal is data until the operator applies it), but this is write
		// tier anyway: it spends the operator's OpenRouter credit and stores
		// state (a new message row), which a readonly session must not
		// trigger (ADR 0093).
		{http.MethodPost, "/api/assistant/conversations/:id/messages", tierWrite, postAssistantMessageHandler},

		// Summarise a conversation into a note (ADR 0162). The draft spends
		// the operator's OpenRouter credit, so it is write tier like sending a
		// message; the save writes a note and its links.
		{http.MethodPost, "/api/assistant/conversations/:id/summary-draft", tierWrite, postAssistantSummaryDraftHandler},
		{http.MethodPost, "/api/assistant/conversations/:id/summary-note", tierWrite, saveAssistantSummaryNoteHandler},

		// Stop, for real (ADR 0105): cancels the in-flight run itself, not
		// just this tab's local stream. Write tier: it ends a run that
		// spent the operator's OpenRouter credit, the same reasoning as
		// sending a message.
		{http.MethodPost, "/api/assistant/conversations/:id/run/cancel", tierWrite, postAssistantRunCancelHandler},

		// The watch chip's Stop (ADR 0160). Write tier, the same as Stop on a
		// reply: it ends something a write-tier question started.
		{http.MethodDelete, "/api/assistant/conversations/:id/watch", tierWrite, deleteAssistantWatchHandler},

		// The operator's Apply and Dismiss on a maintenance proposal card
		// (ADR 0146). Apply is the one place Mate's maintenance changes are
		// written, all in one transaction; write tier, since it edits the
		// schedule exactly as the Maintenance forms do.
		{http.MethodPost, "/api/assistant/proposals/:id/apply", tierWrite, applyAssistantProposalHandler},
		{http.MethodPost, "/api/assistant/proposals/:id/dismiss", tierWrite, dismissAssistantProposalHandler},
		{http.MethodPost, "/api/assistant/proposals/:id/undo", tierWrite, undoAssistantProposalHandler},
		{http.MethodPost, "/api/assistant/form-drafts/:id/save", tierWrite, saveFormDraftHandler},
		{http.MethodPost, "/api/assistant/form-drafts/:id/dismiss", tierWrite, dismissFormDraftHandler},

		// The operator's thumbs on Mate's answers, and the list of rated
		// answers with their tool calls. Writing a rating is write tier.
		{http.MethodGet, "/api/assistant/feedback", tierRead, listAssistantFeedbackHandler},
		{http.MethodPut, "/api/assistant/messages/:id/feedback", tierWrite, putAssistantFeedbackHandler},
		{http.MethodDelete, "/api/assistant/messages/:id/feedback", tierWrite, deleteAssistantFeedbackHandler},
		{http.MethodGet, "/api/assistant/models", tierAdmin, assistantModelsHandler},
	}
}
