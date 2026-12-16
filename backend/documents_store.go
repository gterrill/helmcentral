package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"modernc.org/sqlite"
)

// document is one row of the documents table: a file's metadata and
// indexing state. The bytes themselves live on disk, named by the lowercase
// hex of SHA256 with no extension (ADR 0106) - this struct never carries
// file content, only what describes and indexes it.
type document struct {
	ID           string     `json:"id"`
	SHA256       string     `json:"sha256"`
	FolderID     *string    `json:"folder_id,omitempty"`
	Filename     string     `json:"filename"`
	Title        string     `json:"title,omitempty"`
	Notes        string     `json:"notes,omitempty"`
	MIME         string     `json:"mime,omitempty"`
	SizeBytes    int64      `json:"size_bytes,omitempty"`
	PageCount    int        `json:"page_count,omitempty"`
	Summary      string     `json:"summary,omitempty"`
	Markdown     string     `json:"markdown,omitempty"`
	Status       string     `json:"status"`
	Stage        string     `json:"stage"`
	Enrich       bool       `json:"enrich"`
	ForceOCR     bool       `json:"force_ocr,omitempty"`
	IndexedWith  string     `json:"indexed_with,omitempty"`
	Error        string     `json:"error,omitempty"`
	IndexModel   string     `json:"index_model,omitempty"`
	IndexCostUSD float64    `json:"index_cost_usd,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	IndexedAt    *time.Time `json:"indexed_at,omitempty"`

	// ReindexSeq is a fencing token, internal only (never serialised):
	// MarkReindex bumps it every time the operator explicitly requeues this
	// document, and the indexer records the value it saw when it popped a
	// document off the queue (NextPending) so its own eventual
	// SetIndexedIfCurrent call can tell "nobody touched this while I was
	// working on it" apart from "a fresh reindex landed mid-pass" - review
	// finding at documents_handlers.go:791.
	ReindexSeq int `json:"-"`

	// OperatorTags and SuggestedTags are populated by Get/GetBySHA/List/
	// Search/ListFolder/NextPending from document_tags. As an INPUT to
	// Insert, OperatorTags seeds the document's initial operator tag set
	// (an upload's own "tags" field - documents_handlers.go) written in the
	// same transaction as the row itself; every other write comes from
	// UpdateMeta (which replaces the operator set) or SetSuggested (B4's
	// enrich step, which never overwrites an operator tag of the same
	// text).
	OperatorTags  []string `json:"operator_tags,omitempty"`
	SuggestedTags []string `json:"suggested_tags,omitempty"`

	// Kind, NoteType, NoteTypeSource, Pinned and SortIndex back the notes
	// feature (plan "Notes and the Boat's Manual", ADR 0114): a note is a
	// documents row with Kind='note' rather than a separate table, so it
	// shares folders, tags, chunks, FTS5 search and read_document with
	// every uploaded file for free. Added by applyDocumentStoreMigrations
	// below - see that function's doc comment for why they are NOT part of
	// the documents CREATE TABLE text a few lines down, even though a
	// freshly created database ends up with them either way.
	//
	// Kind is "file" or "note" - defaulted to "file" by Insert when a
	// caller (every pre-existing upload-path caller) leaves it unset, so
	// this field's zero value never has to appear in this file's dozens of
	// existing document{...} literals. NoteType is one of
	// classifyNoteType's five categories, or "" for an unclassified note
	// (and always "" for kind='file'). NoteTypeSource records who set
	// NoteType last - "operator" beats "mate" beats "auto", enforced by
	// SetNoteTypeIfNotOperator (notes_store.go), not by a database CHECK
	// (SQLite has no way to express "IN (...) only when kind='note'" via
	// ALTER TABLE ADD COLUMN - see the schema comment on kind below).
	// Pinned and SortIndex are schema-only in this phase: the columns and
	// their CHECK/DEFAULT exist so a later phase (the manual's ordered
	// tree, and a pinned note riding in Mate's prompt) doesn't need its
	// own migration, but nothing in this codebase writes Pinned yet, and
	// SortIndex's only current writer is the DEFAULT 0 every row is born
	// with.
	Kind           string `json:"kind"`
	NoteType       string `json:"note_type,omitempty"`
	NoteTypeSource string `json:"note_type_source,omitempty"`
	Pinned         bool   `json:"pinned,omitempty"`
	SortIndex      int    `json:"sort_index,omitempty"`
}

// documentFolder is one row of document_folders: a virtual folder that
// exists only in SQLite. The bytes on disk stay flat and hash-named
// regardless of how documents are filed (ADR 0106) - moving or renaming a
// folder never touches the filesystem, only these rows and the affected
// documents' meta chunks.
type documentFolder struct {
	ID        string    `json:"id"`
	ParentID  *string   `json:"parent_id,omitempty"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// documentChunk is one row of document_chunks: a span of a document's text,
// searchable through document_chunks_fts. Source is "meta" (seq 0, one per
// document, rebuilt whenever title/filename/folder/tags/summary/notes
// change), "local" (extracted text, B2) or "ocr" (Mate's transcription,
// B4). ID is the SQLite rowid, required as-is by content_rowid='id' on the
// FTS5 table below.
type documentChunk struct {
	ID         int64  `json:"id,omitempty"`
	DocumentID string `json:"document_id,omitempty"`
	Seq        int    `json:"seq"`
	Source     string `json:"source"`
	PageStart  int    `json:"page_start,omitempty"`
	PageEnd    int    `json:"page_end,omitempty"`
	Heading    string `json:"heading,omitempty"`
	Text       string `json:"text"`
}

// documentTag is one row of document_tags: a tag on a document, either
// typed by the operator (UpdateMeta) or proposed by Mate during enrichment
// (SetSuggested). The (document_id, tag) primary key is what lets
// SetSuggested's INSERT OR IGNORE leave an existing operator tag alone
// rather than silently reclassifying it as merely suggested.
type documentTag struct {
	DocumentID string `json:"document_id"`
	Tag        string `json:"tag"`
	Source     string `json:"source"`
}

// documentTagCount is one row of TagCounts' output: a tag that qualifies
// for the chip list (operator-sourced on at least one document, or carried
// by at least two documents from any source - see TagCounts) and how many
// distinct documents carry it, operator- and suggested-sourced counted
// together - the B3 API's GET /api/documents/tags chip list
// (documents_handlers.go).
type documentTagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// documentSearchResult is one row of Search's output: the best-scoring
// chunk for a matched document, not a raw document_chunks row - Search
// collapses however many chunks of a document matched down to the single
// best one before this struct is built. FolderID rides along so a caller
// that wants a folder path (assistant_tools.go's search_documents tool) can
// resolve it straight from this row - one query per distinct folder, cached
// across hits - rather than running its own Get per hit just to learn which
// folder it was already sitting in (a review finding: that used to be an
// N+1 Get+FolderPath per result, silently swallowing whatever it errored
// on).
type documentSearchResult struct {
	DocumentID string  `json:"document_id"`
	Filename   string  `json:"filename"`
	Title      string  `json:"title,omitempty"`
	Status     string  `json:"status"`
	FolderID   *string `json:"folder_id,omitempty"`
	Mime       string  `json:"-"` // rides along for search_documents, so it needs no per-hit lookup
	PageStart  int     `json:"page,omitempty"`
	Heading    string  `json:"heading,omitempty"`
	Snippet    string  `json:"snippet"`
	Score      float64 `json:"-"`
}

// documentEmbeddingCounts is EmbeddingCounts' return value: a one-call
// snapshot of how much of the chunk library is embedded under a given
// model, and how much backfill work (and rough OpenRouter spend, via
// CharsPending) is left. ChunksPending/CharsPending apply the same
// blank-text skip as PendingEmbedChunks, so this summary and the actual
// backfill queue never disagree about what counts as pending.
type documentEmbeddingCounts struct {
	ChunksTotal    int `json:"chunks_total"`
	ChunksEmbedded int `json:"chunks_embedded"`
	ChunksStale    int `json:"chunks_stale"`
	ChunksPending  int `json:"chunks_pending"`
	// ChunksPendingAuto is the automatic pass's own queue: pending chunks
	// belonging to documents that already consented (enrich=1). ChunksPending
	// above is library-wide, and a library holding anything uploaded while
	// Mate was off has a non-zero one that no background work will ever
	// reduce - only an explicit backfill will. A caller watching for
	// background progress has to watch this one, which does fall to zero.
	ChunksPendingAuto int `json:"chunks_pending_auto"`
	CharsPending      int `json:"chars_pending"`
}

// documentSweepResult is sweepDocumentsDir's report: how many abandoned
// upload temp files it removed, and how many mismatches between disk and
// database it merely logged. Returned (rather than only logged) so the boot
// sweep's behavior is directly assertable in tests without scraping log
// output.
type documentSweepResult struct {
	RemovedTemp  int
	OrphanFiles  int
	MissingFiles int
}

// Sentinel errors, checked with errors.Is by callers (B3's handlers) that
// need to distinguish these specific, expected conditions from every other
// database failure - AGENTS.md's fallback policy: fail fast and surface
// explicitly rather than mask.
var (
	// errDocumentNotFound is returned by every method that operates on a
	// specific document id that does not exist.
	errDocumentNotFound = errors.New("document not found")

	// errDocumentDuplicate is returned by Insert when a document with the
	// same sha256 already exists. The document returned alongside it is the
	// existing row, not the input - callers use its ID rather than issuing a
	// second OCR charge for bytes already on file.
	errDocumentDuplicate = errors.New("document already exists")

	// errFolderNotFound is returned whenever a folder id referenced by a
	// call - as the target itself, or as a parent/destination - does not
	// exist in document_folders.
	errFolderNotFound = errors.New("folder not found")

	// errFolderCycle is returned by MoveFolder when the requested parent is
	// the folder itself or one of its own descendants.
	errFolderCycle = errors.New("folder move would create a cycle")

	// errFolderNotEmpty is returned by DeleteFolder when the folder still
	// has subfolders or documents. There is no recursive delete.
	errFolderNotEmpty = errors.New("folder is not empty")

	// errFolderNameTaken is returned by CreateFolder/RenameFolder/MoveFolder
	// when another folder with the same name (case-insensitively) already
	// exists under the same parent (root included).
	errFolderNameTaken = errors.New("folder name already exists")

	// errFolderNameInvalid is returned when a folder name, after trimming,
	// is empty, over 120 characters, or contains "/".
	errFolderNameInvalid = errors.New("invalid folder name")
)

// globalDocumentStore is the process-wide document store (ADR 0106), opened
// once in main() and shared by the upload/search/folder handlers (B3) and
// the background indexer (B4). nil until initialised in main(), mirroring
// globalAssistantStore (assistant_store.go).
var globalDocumentStore *documentStore

// requireDocumentStore is globalDocumentStore for a caller that cannot go on
// without it. A missing store is a boot ordering bug, so it is reported, named
// for what asked, rather than worked around.
func requireDocumentStore(what string) (*documentStore, error) {
	if globalDocumentStore == nil {
		return nil, fmt.Errorf("%s: the record store is not open", what)
	}
	return globalDocumentStore, nil
}

func documentsDirPath() string {
	return cacheFilePath("DOCUMENTS_DIR", "data/documents")
}

// documentStore is the SQLite-backed store behind the document library:
// metadata, virtual folders, tags, chunks and FTS5 search. Modelled on
// assistantStore (assistant_store.go): a single-connection pool (modernc/
// sqlite surfaces concurrent writes as "database is locked" rather than
// queueing them itself), a mutex serializing every method since the pool
// is one connection wide, and an injectable now so tests can control
// timestamps without a real sleep. Every transaction it opens goes through
// RunTx (store_tx.go, ADR 0184).
type documentStore struct {
	mu  sync.Mutex
	db  *sql.DB
	now func() time.Time
	// path is the database file this store was opened on, so a caller that
	// needs two stores on one file (a changeset apply) can check they are.
	path string
	// lockWaitHook is a test seam: nil in production (store_tx.go).
	lockWaitHook func()
	// firstSuggestionsPrunedOn is the day the old first suggestions were last
	// cleared, so a request does not clear them again (plans_firstsuggest.go).
	firstSuggestionsPrunedOn string
}

// createDocumentsSchema creates every documents-store table, index and FTS5
// trigger (documentStoreSchema below), then applies applyDocumentStoreMigrations,
// if they do not already exist. Factored out of newDocumentStore so
// migrateToHelmcentralDB's migrateWithoutDocumentsFile (helmcentral_db.go)
// can give a freshly created helmcentral.sqlite this store's tables
// directly - an install old enough to predate the document store has no
// legacy documents.sqlite to rename forward and inherit a schema from - the
// same way createAssistantSchema and friends already let
// migrateAttachedLegacyData create the other five stores' tables ahead of
// copying into them.
func createDocumentsSchema(db *sql.DB) error {
	for _, stmt := range documentStoreSchema {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("create documents schema: %w", err)
		}
	}

	if err := applyDocumentStoreMigrations(db); err != nil {
		return err
	}

	if err := rebuildEquipmentForSpares(db); err != nil {
		return err
	}

	if err := applyEquipmentSourceColumns(db); err != nil {
		return err
	}

	if err := applyEquipmentSourcesTable(db); err != nil {
		return err
	}

	if err := createImportSchema(db); err != nil {
		return err
	}

	// An equipment item's kind is read from its profile row, so the table is
	// there whichever store opens the database first.
	if err := createProfileSchema(db); err != nil {
		return err
	}

	// The Vessel is an equipment item of its own (ADR 0314).
	if err := seedVesselRow(db); err != nil {
		return err
	}

	if err := createPlansSchema(db); err != nil {
		return err
	}

	if err := createAlarmRulesSchema(db); err != nil {
		return err
	}

	if err := createAlarmReviewsSchema(db); err != nil {
		return err
	}

	if err := createWatchesSchema(db); err != nil {
		return err
	}

	if err := createMateMemorySchema(db); err != nil {
		return err
	}

	return createSavedPlacesSchema(db)
}

// newDocumentStore opens (creating if necessary) the SQLite database at
// dbPath - dbPath is helmcentralDBPath() in production, the same file
// assistantStore and nearbyContactStore also open - and ensures every
// table, index, and FTS5 trigger exists. Opened through openSQLite
// (sqlite_open.go), which is what actually sets foreign_keys(1) and WAL:
// documents.folder_id's ON DELETE RESTRICT, document_tags/document_chunks'
// ON DELETE CASCADE, and the FTS5 triggers' correctness after a cascade all
// depend on foreign_keys actually being enforced, which is why that opener
// reads it back and verifies it rather than trusting modernc's own _pragma
// DSN parameters. Before ADR 0141 this store deliberately ran with no WAL,
// on the reasoning that the backup unit was exactly one db file plus one
// folder of hash-named files (ADR 0106) and a WAL sidecar would break that;
// the operator chose one shared, WAL-mode file instead, so a safe backup
// now takes the form ADR 0141 describes (`.backup`/`VACUUM INTO`, or the
// service stopped) rather than a plain copy of the file.
func newDocumentStore(dbPath string) (*documentStore, error) {
	ds, err := openDocumentStore(dbPath)
	if err != nil {
		return nil, err
	}
	// Refuse to start on a schedule the job model cannot read (ADR 0148), and
	// only then add the index that such rows could violate.
	if err := checkForUnconvertedMaintenanceRules(ds.db); err != nil {
		ds.db.Close()
		return nil, err
	}
	if err := createMaintenanceJobIndex(ds.db); err != nil {
		ds.db.Close()
		return nil, err
	}
	return ds, nil
}

// openDocumentStore is newDocumentStore without the maintenance job checks:
// what convert-profile-rules opens, since it is the command that repairs a
// database those checks refuse.
func openDocumentStore(dbPath string) (*documentStore, error) {
	db, err := openSQLite("documents", dbPath, sqliteProfileBusiness)
	if err != nil {
		return nil, err
	}

	if err := createDocumentsSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	resolved, err := resolvedDBPath(dbPath)
	if err != nil {
		db.Close()
		return nil, err
	}

	return &documentStore{db: db, path: resolved, now: func() time.Time { return time.Now().UTC() }}, nil
}

// documentStoreSchema is applied in order by newDocumentStore. Every
// statement is idempotent (IF NOT EXISTS / CREATE TRIGGER IF NOT EXISTS) so
// a fresh path and a pre-existing one open the same way, matching every
// other store's CREATE TABLE IF NOT EXISTS convention in this codebase.
var documentStoreSchema = []string{
	`CREATE TABLE IF NOT EXISTS document_folders (
		id         TEXT PRIMARY KEY,
		parent_id  TEXT REFERENCES document_folders(id),
		name       TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	// A UNIQUE constraint ignores NULLs, so two root-level folders (both
	// parent_id NULL) would never collide under a plain
	// UNIQUE(parent_id, name) constraint. Indexing COALESCE(parent_id,'')
	// instead makes root a normal, collidable "parent" like any other.
	`CREATE UNIQUE INDEX IF NOT EXISTS document_folders_parent_name
		ON document_folders (COALESCE(parent_id, ''), lower(name))`,

	`CREATE TABLE IF NOT EXISTS documents (
		id             TEXT PRIMARY KEY,
		sha256         TEXT NOT NULL UNIQUE,
		folder_id      TEXT REFERENCES document_folders(id) ON DELETE RESTRICT,
		filename       TEXT NOT NULL,
		title          TEXT NOT NULL DEFAULT '',
		notes          TEXT NOT NULL DEFAULT '',
		mime           TEXT NOT NULL DEFAULT '',
		size_bytes     INTEGER NOT NULL DEFAULT 0,
		page_count     INTEGER NOT NULL DEFAULT 0,
		summary        TEXT NOT NULL DEFAULT '',
		markdown       TEXT NOT NULL DEFAULT '',
		status         TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','indexed','failed')),
		stage          TEXT NOT NULL DEFAULT 'extract' CHECK (stage IN ('extract','enrich','done')),
		enrich         INTEGER NOT NULL DEFAULT 0 CHECK (enrich IN (0,1)),
		force_ocr      INTEGER NOT NULL DEFAULT 0 CHECK (force_ocr IN (0,1)),
		indexed_with   TEXT NOT NULL DEFAULT '' CHECK (indexed_with IN ('','local','mate')),
		error          TEXT NOT NULL DEFAULT '',
		index_model    TEXT NOT NULL DEFAULT '',
		index_cost_usd REAL NOT NULL DEFAULT 0,
		reindex_seq    INTEGER NOT NULL DEFAULT 0,
		created_at     INTEGER NOT NULL,
		updated_at     INTEGER NOT NULL,
		indexed_at     INTEGER
	)`,
	// kind/note_type/note_type_source/pinned/sort_index (documents) and
	// sort_index/role (document_folders) - the notes feature's columns
	// (ADR 0114) - are deliberately NOT listed in either CREATE TABLE
	// above, even though every database ends up with them from its very
	// first open. applyDocumentStoreMigrations (below newDocumentStore)
	// adds them, unconditionally, on every open: CREATE TABLE IF NOT
	// EXISTS is a complete no-op against a table that already exists on
	// disk (SQLite never diffs an existing table's columns against new
	// CREATE TABLE text), so on a database that predates this feature -
	// every boat's actual database file - listing the columns here
	// would do nothing at all; only ALTER TABLE reaches an
	// already-materialised table. Keeping them out of the CREATE TABLE
	// text entirely (rather than listing them here ALSO, redundantly, for
	// a fresh database) means there is exactly one place that defines
	// these columns, matching the idiom this migration itself follows
	// (alarm_log_store.go's notification_queue.rule_id).
	//
	// SQLite also cannot express a table-level CHECK coupling kind and
	// note_type (e.g. "note_type only non-empty when kind='note'") - ALTER
	// TABLE ADD COLUMN cannot add table-level CHECKs at all, only a
	// per-column one, so that pairing is enforced in Go (InsertNote/
	// SetNoteTypeIfNotOperator, notes_store.go) instead.
	`CREATE INDEX IF NOT EXISTS documents_folder_id ON documents (folder_id)`,
	// NextPending's oldest-pending-first scan.
	`CREATE INDEX IF NOT EXISTS documents_status_created_at ON documents (status, created_at)`,

	`CREATE TABLE IF NOT EXISTS document_tags (
		document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		tag         TEXT NOT NULL,
		source      TEXT NOT NULL CHECK (source IN ('operator','suggested')),
		PRIMARY KEY (document_id, tag)
	)`,
	`CREATE INDEX IF NOT EXISTS document_tags_tag ON document_tags (tag)`,

	`CREATE TABLE IF NOT EXISTS document_chunks (
		id          INTEGER PRIMARY KEY,
		document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		seq         INTEGER NOT NULL,
		source      TEXT NOT NULL CHECK (source IN ('meta','local','ocr')),
		page_start  INTEGER NOT NULL DEFAULT 0,
		page_end    INTEGER NOT NULL DEFAULT 0,
		heading     TEXT NOT NULL DEFAULT '',
		text        TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX IF NOT EXISTS document_chunks_document_id ON document_chunks (document_id)`,

	// External-content FTS5 table: the indexed text lives only in
	// document_chunks, never duplicated into the FTS b-tree itself, kept in
	// sync by the three triggers below. Metadata (the meta chunk) and body
	// text share this one table and one bm25 ranking - see the meta chunk
	// comment on rebuildMetaChunkTx.
	`CREATE VIRTUAL TABLE IF NOT EXISTS document_chunks_fts USING fts5(
		text, heading,
		content='document_chunks', content_rowid='id',
		tokenize='porter unicode61 remove_diacritics 2'
	)`,
	`CREATE TRIGGER IF NOT EXISTS document_chunks_ai AFTER INSERT ON document_chunks BEGIN
		INSERT INTO document_chunks_fts(rowid, text, heading) VALUES (new.id, new.text, new.heading);
	END`,
	`CREATE TRIGGER IF NOT EXISTS document_chunks_ad AFTER DELETE ON document_chunks BEGIN
		INSERT INTO document_chunks_fts(document_chunks_fts, rowid, text, heading) VALUES('delete', old.id, old.text, old.heading);
	END`,
	`CREATE TRIGGER IF NOT EXISTS document_chunks_au AFTER UPDATE ON document_chunks BEGIN
		INSERT INTO document_chunks_fts(document_chunks_fts, rowid, text, heading) VALUES('delete', old.id, old.text, old.heading);
		INSERT INTO document_chunks_fts(rowid, text, heading) VALUES (new.id, new.text, new.heading);
	END`,

	// document_chunk_embeddings holds one vector per chunk - PRIMARY KEY
	// chunk_id, not (chunk_id, model), so a model change replaces the row
	// rather than accumulating a second vector under every model the
	// operator has ever configured. That single foreign key, chunk_id
	// REFERENCES document_chunks(id) ON DELETE CASCADE, is the entire
	// invalidation story: every path that changes a chunk's text -
	// ReplaceChunks (a re-extract or a fresh OCR pass) and rebuildMetaChunkTx
	// (a title/tags/folder/summary/notes edit) - is a DELETE followed by an
	// INSERT of the document_chunks row itself, never an UPDATE. Deleting the
	// old chunk id cascades to delete its embedding with it, so a stale
	// vector can never outlive the text it was computed from; there is no
	// separate "is this embedding still valid" check anywhere because there
	// is nothing for it to check - an embedding that exists at all describes
	// the chunk id it's attached to, or it wouldn't still be there.
	`CREATE TABLE IF NOT EXISTS document_chunk_embeddings (
		chunk_id   INTEGER PRIMARY KEY REFERENCES document_chunks(id) ON DELETE CASCADE,
		model      TEXT NOT NULL,
		dims       INTEGER NOT NULL,
		vector     BLOB NOT NULL,
		created_at INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS document_chunk_embeddings_model ON document_chunk_embeddings (model)`,

	// Checklist runs (plan "Notes and the Boat's Manual" §3, ADR 0118): a
	// run stores WHICH items are ticked, never the item list itself - the
	// current note body is always the item list (parseChecklistItems,
	// notes_format.go). Added straight into this schema (not
	// applyDocumentStoreMigrations below) because both tables are brand
	// new - CREATE TABLE IF NOT EXISTS is already the correct idiom for a
	// table that has never existed on any boat's database file, unlike
	// the notes/manuals columns below, which had to be ALTER TABLE'd onto
	// an ALREADY-EXISTING documents table.
	`CREATE TABLE IF NOT EXISTS note_checklist_runs (
		id            TEXT PRIMARY KEY,
		document_id   TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		source_sha256 TEXT NOT NULL,
		started_at    INTEGER NOT NULL,
		completed_at  INTEGER,
		abandoned_at  INTEGER
	)`,
	`CREATE INDEX IF NOT EXISTS note_checklist_runs_document
		ON note_checklist_runs (document_id, started_at DESC)`,
	// The whole "resume, don't duplicate" story: at most one row per
	// document_id where both completed_at and abandoned_at are still NULL.
	// StartOrResumeChecklistRun (checklist_runs_store.go) reads FOR this
	// row before ever inserting, but the index is what makes that read
	// authoritative rather than merely conventional.
	`CREATE UNIQUE INDEX IF NOT EXISTS note_checklist_runs_active
		ON note_checklist_runs (document_id) WHERE completed_at IS NULL AND abandoned_at IS NULL`,

	// One row per ticked item, keyed to the item's own normalised TEXT
	// (item_key = sha256 hex of normalizeChecklistItemText's output,
	// notes_format.go) plus occurrence (which same-key line within the
	// body this is - duplicate identical lines stay distinct). Deliberately
	// NOT keyed to position: reordering the body, or editing a line that
	// isn't this one, must never touch this row. text is a second copy of
	// what was ticked, kept here (not re-derived) purely so a tick whose
	// key later vanishes from the body can still show the operator what it
	// used to say - the "edited since you ticked it - re-check" surface,
	// which is the entire reason this column exists rather than the run
	// storing bare keys.
	`CREATE TABLE IF NOT EXISTS note_checklist_run_ticks (
		run_id     TEXT NOT NULL REFERENCES note_checklist_runs(id) ON DELETE CASCADE,
		item_key   TEXT NOT NULL,
		occurrence INTEGER NOT NULL DEFAULT 0,
		text       TEXT NOT NULL,
		checked_at INTEGER NOT NULL,
		PRIMARY KEY (run_id, item_key, occurrence)
	)`,

	// Inventory (plan "Inventory: the equipment registry and locations"): the
	// equipment registry's own tables, living in the same database file rather than
	// a file of their own - the one-store-one-file convention (ADR 0024 §3,
	// followed again by ADR 0065) is per LIFECYCLE, not per feature, and
	// equipment references documents on every read (equipment_documents
	// below), so a foreign key plus a join is worth more here than file
	// independence. All four tables are brand new - CREATE TABLE IF NOT
	// EXISTS is already the correct idiom for a table that has never existed
	// on any boat's database file, unlike the notes/manuals columns above,
	// which had to be ALTER TABLE'd onto an already-existing documents table
	// (applyDocumentStoreMigrations' own doc comment explains why those two
	// idioms can't be mixed within a single table).
	//
	// A zone is an area (salon, engine room, lazarette); a bin is a numbered,
	// printable-coded container filed inside exactly one zone (ADR 0065 §4).
	// inventory_bins.zone_id is NOT NULL - a bin with no zone isn't a
	// location, it's a floating label - and ON DELETE RESTRICT so a zone
	// still holding bins can't vanish out from under them; inventory_store.go's
	// DeleteZone pre-checks with COUNT(*) before ever attempting the DELETE,
	// rather than letting SQLite's own constraint violation (which carries no
	// usable count) reach the operator as-is.
	`CREATE TABLE IF NOT EXISTS inventory_zones (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL,
		sort_index INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS inventory_zones_name ON inventory_zones (lower(name))`,

	// ADR 0156: a deck is a plan image zones are outlined on. Created before
	// the ALTERs in applyDocumentStoreMigrations that point
	// inventory_zones.deck_id at it. The plan is an ordinary document; if the
	// operator deletes it from Documents the deck simply has no plan.
	`CREATE TABLE IF NOT EXISTS inventory_decks (
		id               TEXT PRIMARY KEY,
		name             TEXT NOT NULL,
		sort_index       INTEGER NOT NULL DEFAULT 0,
		plan_document_id TEXT REFERENCES documents(id) ON DELETE SET NULL,
		created_at       INTEGER NOT NULL,
		updated_at       INTEGER NOT NULL
	)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS inventory_decks_name ON inventory_decks (lower(name))`,

	`CREATE TABLE IF NOT EXISTS inventory_bins (
		id         TEXT PRIMARY KEY,
		zone_id    TEXT NOT NULL REFERENCES inventory_zones(id) ON DELETE RESTRICT,
		code       TEXT NOT NULL,
		name       TEXT NOT NULL DEFAULT '',
		sort_index INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	)`,
	// A bin's printable code (e.g. "SAL-04") is unique boat-wide, not just
	// within its own zone - it is what gets written on a label and read back
	// without knowing which zone it belongs to, so two bins sharing a code
	// anywhere aboard would make the label ambiguous.
	`CREATE UNIQUE INDEX IF NOT EXISTS inventory_bins_code ON inventory_bins (lower(code))`,
	`CREATE INDEX IF NOT EXISTS inventory_bins_zone_id ON inventory_bins (zone_id)`,

	// equipment is the registry's own record: one row per system aboard,
	// mechanical (hour-metered, hour_meter_path non-blank) or general.
	// zone_id/bin_id are both nullable and both ON DELETE RESTRICT - a
	// location is optional (an item can be "aboard, location unknown"), but
	// once set, the zone or bin it names can't be deleted out from under it;
	// again pre-checked with COUNT(*) in DeleteZone/DeleteBin rather than
	// surfaced as a raw constraint error. bin_id does NOT imply zone_id at
	// the schema level - SQLite can't express "bin_id set implies zone_id
	// equals that bin's own zone_id" as a CHECK across two columns referencing
	// two different tables - so that invariant is enforced in Go, by
	// validateEquipmentLocation (inventory_store.go), on every write.
	// aliases_json is a JSON array text column, read whole and matched in Go
	// (ListEquipment's own doc comment) rather than normalised into a second
	// table - this cycle has no need to query "which equipment has alias X"
	// independently of already having the equipment row in hand.
	`CREATE TABLE IF NOT EXISTS equipment ` + equipmentTableBody,
	equipmentIndexes[0],
	equipmentIndexes[1],
	equipmentIndexes[2],
	equipmentIndexes[3],

	// equipment_documents links an equipment record to the documents that
	// describe it (a manual, an invoice, a photo - document_tags already say
	// which), with no "role" column: plan's own decision is that a document's
	// existing tags already carry that distinction, so a role here would be
	// a second, competing way to say the same thing. source is
	// 'operator'|'suggested', mirroring document_tags.source, for the later
	// enrichment cycle this schema is deliberately sized to receive without
	// churn - nothing writes 'suggested' yet (AddEquipmentPhoto and
	// PatchEquipmentDocuments always write 'operator', plan's "links edited
	// from the equipment side this cycle" decision). ON DELETE CASCADE on
	// BOTH foreign keys, not RESTRICT:
	// a link is metadata ABOUT the equipment-document relationship, not a
	// thing either side of it must protect the other's existence for -
	// deleting either the equipment record or the document itself should
	// simply make the link vanish with it, never block the delete.
	// sort_index (ADR 0127) orders a link within ITS OWN equipment's photo
	// strip - meaningless for a non-photo link (left at its default 0), read
	// only through the photo-tag join in photoIDsForEquipmentIDs
	// (inventory_store.go). Added to the CREATE TABLE here for a database
	// that has never seen this table before; applyDocumentStoreMigrations
	// below ALTER TABLEs it onto the equipment_documents table ADR 0123
	// already shipped, the same two-idiom split as documents.kind/note_type
	// (that function's own doc comment explains why the two can't be
	// merged).
	`CREATE TABLE IF NOT EXISTS equipment_documents (
		equipment_id TEXT NOT NULL REFERENCES equipment(id) ON DELETE CASCADE,
		document_id  TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		source       TEXT NOT NULL CHECK (source IN ('operator','suggested')),
		sort_index   INTEGER NOT NULL DEFAULT 0,
		created_at   INTEGER NOT NULL,
		PRIMARY KEY (equipment_id, document_id)
	)`,
	`CREATE INDEX IF NOT EXISTS equipment_documents_document_id ON equipment_documents (document_id)`,

	// Maintenance (ADR 0138): service rules and the log they're completed
	// into, plus a small hour-meter-replacement history. All new tables -
	// CREATE TABLE IF NOT EXISTS is the correct idiom, the same reasoning
	// the inventory tables above give.
	//
	// equipment_id is nullable (unlike equipment_documents' own, which is
	// always set): a rule can belong to no item at all - a calendar-only
	// certificate/expiry rule (flares, EPIRB battery, insurance) that has
	// nothing to hang an hour meter or a zone off. ON DELETE CASCADE: a
	// rule's whole reason to exist is the item it services, so deleting the
	// item takes its rules with it (ADR 0138's own consequences section -
	// this is NOT the equipment_documents convention of unlinking a shared,
	// independently-meaningful resource; a rule has no meaning detached
	// from the item it was written for).
	//
	// interval_hours/interval_months/due_soon_hours/due_soon_months are all
	// nullable: "at least one of interval_hours/interval_months" is a
	// cross-field rule SQLite can't express as a CHECK (same reasoning
	// equipment.zone_id/bin_id's pairing invariant gives, inventory_store.go),
	// enforced in Go instead (validateMaintenanceRuleInput,
	// maintenance_handlers.go) - except for a profile job's row
	// (id job:<equipment_id>:<service_id>, ADR 0148), whose interval columns
	// hold a value only when overridden and are otherwise NULL, which is
	// exactly why this can't be a NOT NULL CHECK either.
	//
	// fixed_due_date is the calendar-only alternative to interval_months
	// (spec §7) - a hard expiry with no recurring baseline.
	// procedure_note_id -> documents(id) ON DELETE SET NULL: deleting the
	// linked note un-links it from the rule rather than taking the rule
	// down with it - the note is an independent document like any other
	// link in this codebase, matching equipment_documents' own "a link
	// never blocks the thing it points at from being deleted" convention.
	// ack_at is NULL for an unacknowledged rule; its own timestamp doubles
	// as the "is this rule acknowledged" flag, so a boolean column carrying
	// the same information twice was not worth adding.
	`CREATE TABLE IF NOT EXISTS maintenance_rules (
		id                 TEXT PRIMARY KEY,
		equipment_id       TEXT REFERENCES equipment(id) ON DELETE CASCADE,
		description        TEXT NOT NULL,
		interval_hours     REAL,
		interval_months    INTEGER,
		due_soon_hours     REAL,
		due_soon_months    INTEGER,
		fixed_due_date     TEXT NOT NULL DEFAULT '',
		last_done_at       TEXT NOT NULL DEFAULT '',
		last_done_hours    REAL,
		profile_service_id TEXT NOT NULL DEFAULT '',
		procedure_note_id  TEXT REFERENCES documents(id) ON DELETE SET NULL,
		ack_reason         TEXT NOT NULL DEFAULT '',
		ack_at             INTEGER,
		created_at         INTEGER NOT NULL,
		updated_at         INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS maintenance_rules_equipment_id ON maintenance_rules (equipment_id)`,

	// maintenance_log_entries is the service log: one row per completed
	// task or standalone repair/improvement. equipment_id follows the same
	// CASCADE reasoning as maintenance_rules.equipment_id just above - a log
	// entry's own data (what was done, to what, for how much) has no
	// meaning detached from the item it was performed on, which is exactly
	// why this differs from a document link. rule_id is ON DELETE SET NULL,
	// not CASCADE: deleting a rule must never erase the history of it
	// actually being done (spec's own "log entries keep history if a rule
	// is deleted") - the entry survives as a standalone log row.
	`CREATE TABLE IF NOT EXISTS maintenance_log_entries (
		id           TEXT PRIMARY KEY,
		equipment_id TEXT REFERENCES equipment(id) ON DELETE CASCADE,
		rule_id      TEXT REFERENCES maintenance_rules(id) ON DELETE SET NULL,
		performed_at TEXT NOT NULL,
		hours        REAL,
		kind         TEXT NOT NULL CHECK (kind IN ('maintenance','repair','improvement')),
		description  TEXT NOT NULL DEFAULT '',
		who          TEXT NOT NULL DEFAULT '',
		cost         REAL,
		currency     TEXT NOT NULL DEFAULT '',
		created_at   INTEGER NOT NULL,
		updated_at   INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS maintenance_log_entries_equipment_id ON maintenance_log_entries (equipment_id, performed_at DESC)`,
	`CREATE INDEX IF NOT EXISTS maintenance_log_entries_rule_id ON maintenance_log_entries (rule_id)`,

	// maintenance_log_parts: which existing equipment (spares/parts) were
	// used on a log entry, and how many - no stock decrement this cycle
	// (spec's own "out of scope"), just a record.
	//
	// 2026-09-27 amendment (code-review finding): equipment_id used to
	// CASCADE, same as the log entry side - but a part-used row is a fact
	// about HISTORY ("this row's own name and quantity, logged that day"),
	// not a live reference the way a document link is; deleting a spare
	// part item (its own equipment record reaching end of life, being
	// consolidated, or simply mis-entered) silently erased it from every
	// past log entry and the CSV export. equipment_id is now nullable and
	// ON DELETE SET NULL - the row survives, only its live link is cleared -
	// and part_name snapshots the item's name AT THE TIME IT WAS LOGGED
	// (insertMaintenanceLogPartsTx, maintenance_store.go), so the log view
	// and the CSV always have something to show even once the equipment_id
	// side is gone. The primary key is now the row's own id: the old
	// (log_entry_id, equipment_id) composite key cannot represent two rows
	// that have both since lost the same equipment_id (both would collide
	// on (log_entry_id, NULL) if SQLite treated NULL as ordinary key data);
	// the OWN uniqueness rule - the same part cannot be listed twice on one
	// log entry - is instead a partial UNIQUE index below, in force only
	// while equipment_id is still linked.
	`CREATE TABLE IF NOT EXISTS maintenance_log_parts (
		id           TEXT PRIMARY KEY,
		log_entry_id TEXT NOT NULL REFERENCES maintenance_log_entries(id) ON DELETE CASCADE,
		equipment_id TEXT REFERENCES equipment(id) ON DELETE SET NULL,
		part_name    TEXT NOT NULL DEFAULT '',
		quantity     REAL NOT NULL DEFAULT 1
	)`,
	`CREATE INDEX IF NOT EXISTS maintenance_log_parts_log_entry_id ON maintenance_log_parts (log_entry_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS maintenance_log_parts_entry_equipment ON maintenance_log_parts (log_entry_id, equipment_id) WHERE equipment_id IS NOT NULL`,

	// maintenance_log_photos mirrors equipment_documents' own shape for a
	// log entry's photos (spec §6: "reuse the shared upload intake; photos
	// are ordinary documents tagged photo") - sort_index for strip order,
	// CASCADE on both sides for the same "a link is metadata, not a thing
	// either side must protect the other's existence for" reasoning
	// equipment_documents itself already gives.
	`CREATE TABLE IF NOT EXISTS maintenance_log_photos (
		log_entry_id TEXT NOT NULL REFERENCES maintenance_log_entries(id) ON DELETE CASCADE,
		document_id  TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		sort_index   INTEGER NOT NULL DEFAULT 0,
		created_at   INTEGER NOT NULL,
		PRIMARY KEY (log_entry_id, document_id)
	)`,
	`CREATE INDEX IF NOT EXISTS maintenance_log_photos_document_id ON maintenance_log_photos (document_id)`,

	// open_jobs (ADR 0269): a known problem that is not fixed yet. Not a
	// maintenance rule (those repeat) and not an alarm (nothing is raised);
	// a one-off record with a done column. equipment_id CASCADEs like
	// maintenance_rules: a job about an item has no meaning once the item is
	// gone. log_entry_id is the service log line Done wrote, SET NULL so
	// deleting that line does not delete the job's history. source_link is an
	// in-app path (validated to start with a single "/").
	`CREATE TABLE IF NOT EXISTS open_jobs (
		id           TEXT PRIMARY KEY,
		equipment_id TEXT REFERENCES equipment(id) ON DELETE CASCADE,
		title        TEXT NOT NULL,
		notes        TEXT NOT NULL DEFAULT '',
		opened_on    TEXT NOT NULL,
		before_on    TEXT NOT NULL DEFAULT '',
		status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','done','dropped')),
		closed_on    TEXT NOT NULL DEFAULT '',
		drop_reason  TEXT NOT NULL DEFAULT '',
		log_entry_id TEXT REFERENCES maintenance_log_entries(id) ON DELETE SET NULL,
		source       TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual','mate','watch_finding','alarm','checklist_line')),
		source_link  TEXT NOT NULL DEFAULT '',
		source_label TEXT NOT NULL DEFAULT '',
		created_at   INTEGER NOT NULL,
		updated_at   INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS open_jobs_equipment_id ON open_jobs (equipment_id)`,
	`CREATE INDEX IF NOT EXISTS open_jobs_status ON open_jobs (status, opened_on)`,

	// open_job_photos mirrors maintenance_log_photos for a job's photos.
	`CREATE TABLE IF NOT EXISTS open_job_photos (
		job_id      TEXT NOT NULL REFERENCES open_jobs(id) ON DELETE CASCADE,
		document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
		sort_index  INTEGER NOT NULL DEFAULT 0,
		created_at  INTEGER NOT NULL,
		PRIMARY KEY (job_id, document_id)
	)`,
	`CREATE INDEX IF NOT EXISTS open_job_photos_document_id ON open_job_photos (document_id)`,

	// hour_meter_resets: one row per meter replacement an operator records
	// (spec §2 - old reading, new reading, date), CASCADE with the item
	// since an offset history has no meaning once the item it corrects for
	// is gone.
	`CREATE TABLE IF NOT EXISTS hour_meter_resets (
		id           TEXT PRIMARY KEY,
		equipment_id TEXT NOT NULL REFERENCES equipment(id) ON DELETE CASCADE,
		old_reading  REAL NOT NULL,
		new_reading  REAL NOT NULL,
		changed_at   TEXT NOT NULL,
		created_at   INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS hour_meter_resets_equipment_id ON hour_meter_resets (equipment_id, created_at DESC)`,

	// hand_hour_readings: a gauge figure the operator read by hand for an item
	// with no SignalK hour meter (ADR 0268). gauge is what was typed; hours is
	// the same figure as true hours, converted with the meter-reset offset in
	// force on read_on.
	`CREATE TABLE IF NOT EXISTS hand_hour_readings (
		id           TEXT PRIMARY KEY,
		equipment_id TEXT NOT NULL REFERENCES equipment(id) ON DELETE CASCADE,
		read_on      TEXT NOT NULL,
		gauge        REAL NOT NULL,
		hours        REAL NOT NULL,
		note         TEXT NOT NULL DEFAULT '',
		created_at   INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS hand_hour_readings_equipment_id ON hand_hour_readings (equipment_id, read_on DESC)`,
}

// applyDocumentStoreMigrations adds columns that arrived after this store's
// tables first shipped, to a database that predates them - the exact ALTER
// TABLE idiom in alarm_log_store.go's createAlarmLogSchema (the
// notification_queue.rule_id column): tolerate ONLY an error containing
// "duplicate column name" (a
// previous run of this same function already added it - every database
// this codebase opens, fresh or not, runs this on every startup), and
// return every other error, since anything else is a real, unexplained
// failure to open the store with.
//
// Called by newDocumentStore AFTER the documentStoreSchema loop above, on
// every open - cheap (each ALTER is a single fast metadata change on
// modern SQLite, and the tolerated-duplicate path doesn't even do that
// much work) and the only place any database file, new or years old,
// ever gets these columns.
//
// The three CREATE INDEX statements at the end are deliberately not part
// of documentStoreSchema even though they are indexes IF NOT EXISTS just
// like every other one there: they index kind/pinned/role, columns this
// very function is what adds to an existing database. Running them in
// documentStoreSchema (which executes BEFORE this function, by the calling
// order newDocumentStore uses) would work on a brand new database, where
// CREATE TABLE just created those columns - but fail with "no such
// column" against a real, already-existing database file, where
// CREATE TABLE IF NOT EXISTS is a no-op and only the ALTER statements
// below actually add them. Keeping the indexes here, after the ALTERs
// that guarantee their columns exist either way, is correct on both a
// fresh database and an upgraded one.
func applyDocumentStoreMigrations(db *sql.DB) error {
	stmts := []string{
		`ALTER TABLE documents ADD COLUMN kind TEXT NOT NULL DEFAULT 'file' CHECK (kind IN ('file','note'))`,
		`ALTER TABLE documents ADD COLUMN note_type TEXT NOT NULL DEFAULT '' CHECK (note_type IN ('','contact','quirk','spec','procedure','recipe','note'))`,
		`ALTER TABLE documents ADD COLUMN note_type_source TEXT NOT NULL DEFAULT '' CHECK (note_type_source IN ('','auto','operator','mate'))`,
		`ALTER TABLE documents ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0,1))`,
		`ALTER TABLE documents ADD COLUMN sort_index INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE document_folders ADD COLUMN sort_index INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE document_folders ADD COLUMN role TEXT NOT NULL DEFAULT '' CHECK (role IN ('','manual'))`,
		// ADR 0127: equipment_documents predates this column (ADR 0123 shipped
		// the table first) - single operator, no installed base, so a plain
		// guarded ADD COLUMN is the whole of the migration story (AGENTS.md).
		`ALTER TABLE equipment_documents ADD COLUMN sort_index INTEGER NOT NULL DEFAULT 0`,
		// ADR 0148: a profile job's per-item state lives in a maintenance_rules
		// row keyed job:<equipment_id>:<service_id>. overridden_fields is a
		// comma list (description, interval_hours, interval_months,
		// not_applicable) naming what this item overrides; the interval columns
		// of a job row hold a value only for an overridden field.
		`ALTER TABLE maintenance_rules ADD COLUMN overridden_fields TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE maintenance_rules ADD COLUMN not_applicable INTEGER NOT NULL DEFAULT 0 CHECK (not_applicable IN (0,1))`,
		// ADR 0156: deck plans. deck_id and polygon are set together or not at
		// all; pin_x and pin_y likewise. Coordinates are fractions (0..1) of
		// the plan image.
		`ALTER TABLE inventory_zones ADD COLUMN deck_id TEXT REFERENCES inventory_decks(id)`,
		`ALTER TABLE inventory_zones ADD COLUMN polygon TEXT`,
		`ALTER TABLE inventory_bins ADD COLUMN pin_x REAL`,
		`ALTER TABLE inventory_bins ADD COLUMN pin_y REAL`,
		// ADR 0276: the date a repair's fault first showed, null when not said.
		`ALTER TABLE maintenance_log_entries ADD COLUMN started_at TEXT`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			return fmt.Errorf("apply document store migrations: %w", err)
		}
	}

	// Partial (WHERE pinned = 1 / WHERE role <> '') because both columns
	// are overwhelmingly their own default on every row - a plain index
	// over pinned or role would spend most of its space indexing rows no
	// query for "the pinned ones" or "the manual folders" will ever match.
	indexStmts := []string{
		`CREATE INDEX IF NOT EXISTS documents_kind_folder ON documents (kind, folder_id)`,
		`CREATE INDEX IF NOT EXISTS documents_pinned ON documents (pinned) WHERE pinned = 1`,
		`CREATE INDEX IF NOT EXISTS document_folders_role ON document_folders (role) WHERE role <> ''`,
		`CREATE INDEX IF NOT EXISTS inventory_zones_deck_id ON inventory_zones (deck_id)`,
	}
	for _, stmt := range indexStmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("apply document store migrations: create index: %w", err)
		}
	}
	return nil
}

// applyEquipmentSourceColumns adds the ADR 0187 columns to equipment: the
// SignalK source an item owns and a battery item's bank figures. It runs after
// rebuildEquipmentForSpares, which builds a new table from equipmentTableBody
// and would drop columns added before it. hour_meter_path stays in the table
// as a dead column; the vessel conversion reads it once.
func applyEquipmentSourceColumns(db *sql.DB) error {
	stmts := []string{
		`ALTER TABLE equipment ADD COLUMN signalk_source TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE equipment ADD COLUMN capacity_ah REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE equipment ADD COLUMN cells INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE equipment ADD COLUMN warn_voltage REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE equipment ADD COLUMN high_voltage REAL NOT NULL DEFAULT 0`,
		// A tank's own alarm levels (ADR 0214). Zero is blank: use the kind's default.
		`ALTER TABLE equipment ADD COLUMN tank_warn_percent REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE equipment ADD COLUMN tank_alarm_percent REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE equipment ADD COLUMN tank_alarms_off INTEGER NOT NULL DEFAULT 0`,
		// The one larger item this sits inside (ADR 0314). Deleting the larger
		// item unlinks its parts; the Vessel is part of nothing, and an item may
		// be part of the Vessel. Loops are refused by validatePartOfTx, which the
		// table cannot express.
		`ALTER TABLE equipment ADD COLUMN part_of TEXT REFERENCES equipment(id) ON DELETE SET NULL CHECK (part_of IS NULL OR (part_of <> id AND id <> 'vessel'))`,
		// A pump's own time limit in seconds. Zero is blank: the default of 120.
		`ALTER TABLE equipment ADD COLUMN pump_limit_s INTEGER NOT NULL DEFAULT 0`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			return fmt.Errorf("apply equipment source columns: %w", err)
		}
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS equipment_part_of ON equipment(part_of)`); err != nil {
		return fmt.Errorf("apply equipment source columns: index part_of: %w", err)
	}
	return nil
}

// applyEquipmentSourcesTable moves each item's SignalK source into
// equipment_sources (ADR 0314, PR 4a), once. When the table does not exist yet,
// one transaction creates it, copies every non-empty equipment.signalk_source
// into it with the source's group, and drops the old partial unique index. On
// every later start the table exists and nothing is copied, so a source the
// operator clears stays cleared.
//
// The old column is left as it was at upgrade and never written again, so a
// build rolled back to the one before this still finds its sources. It is a
// dead column, as hour_meter_path is.
//
// This is an operator-approved exception to "nothing converts": the hot water
// heater's switch cannot be picked again by hand. A stored value that does not
// parse, two items holding one source, or a source on the Vessel stops startup
// with an error naming the items.
func applyEquipmentSourcesTable(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("apply equipment sources table: %w", err)
	}
	defer tx.Rollback()
	var existing int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'equipment_sources'`).Scan(&existing); err != nil {
		return fmt.Errorf("apply equipment sources table: look for table: %w", err)
	}
	if existing > 0 {
		return nil
	}
	if _, err := tx.Exec(`CREATE TABLE equipment_sources (
		item_id TEXT NOT NULL REFERENCES equipment(id) ON DELETE CASCADE,
		source_group TEXT NOT NULL,
		source TEXT NOT NULL UNIQUE,
		PRIMARY KEY (item_id, source_group),
		CHECK (item_id <> 'vessel'))`); err != nil {
		return fmt.Errorf("apply equipment sources table: create: %w", err)
	}
	rows, err := tx.Query(`SELECT id, name, signalk_source FROM equipment WHERE signalk_source <> '' ORDER BY name, id`)
	if err != nil {
		return fmt.Errorf("apply equipment sources table: read: %w", err)
	}
	type held struct{ id, name, source string }
	var all []held
	for rows.Next() {
		var h held
		if err := rows.Scan(&h.id, &h.name, &h.source); err != nil {
			rows.Close()
			return fmt.Errorf("apply equipment sources table: read: %w", err)
		}
		all = append(all, h)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("apply equipment sources table: read: %w", err)
	}
	rows.Close()

	owner := map[string]held{}
	for _, h := range all {
		if h.id == alarmVesselItemID {
			return fmt.Errorf("apply equipment sources table: the Vessel (%s) holds %q, but the Vessel owns no source; clear equipment.signalk_source on it and restart", h.id, h.source)
		}
		group, _, ok := parseSource(h.source)
		if !ok {
			return fmt.Errorf("apply equipment sources table: %q (%s) holds %q, which is not a source an item can own; fix or clear it in equipment.signalk_source and restart", h.name, h.id, h.source)
		}
		if first, dup := owner[h.source]; dup {
			return fmt.Errorf("apply equipment sources table: %q (%s) and %q (%s) both hold %s; clear one in equipment.signalk_source and restart", first.name, first.id, h.name, h.id, h.source)
		}
		owner[h.source] = h
		if _, err := tx.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, ?, ?)`, h.id, string(group), h.source); err != nil {
			return fmt.Errorf("apply equipment sources table: copy %s from %q (%s): %w", h.source, h.name, h.id, err)
		}
	}
	if _, err := tx.Exec(`DROP INDEX IF EXISTS equipment_signalk_source`); err != nil {
		return fmt.Errorf("apply equipment sources table: drop index: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("apply equipment sources table: commit: %w", err)
	}
	if len(all) > 0 {
		log.Printf("equipment sources: copied %d item sources into equipment_sources", len(all))
	}
	return nil
}

func (s *documentStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// documentColumns is every documents column in the exact order scanDocument
// expects, shared by every query that reads a full document row so the two
// never drift apart. kind/note_type/note_type_source/pinned/sort_index
// (applyDocumentStoreMigrations) are listed last, after every column that
// predates the notes feature, purely so a diff against the pre-notes
// version of this constant reads as a pure addition.
const documentColumns = `id, sha256, folder_id, filename, title, notes, mime, size_bytes, page_count,
	summary, markdown, status, stage, enrich, force_ocr, indexed_with, error,
	index_model, index_cost_usd, reindex_seq, created_at, updated_at, indexed_at,
	kind, note_type, note_type_source, pinned, sort_index`

// rowScanner is satisfied by both *sql.Row and *sql.Rows, letting
// scanDocument read either a single QueryRow result or one row of a Query
// loop with the same code.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanDocument(row rowScanner) (document, error) {
	var d document
	var folderID sql.NullString
	var indexedAt sql.NullInt64
	var createdAt, updatedAt int64
	var enrich, forceOCR, pinned int

	if err := row.Scan(
		&d.ID, &d.SHA256, &folderID, &d.Filename, &d.Title, &d.Notes, &d.MIME, &d.SizeBytes, &d.PageCount,
		&d.Summary, &d.Markdown, &d.Status, &d.Stage, &enrich, &forceOCR, &d.IndexedWith, &d.Error,
		&d.IndexModel, &d.IndexCostUSD, &d.ReindexSeq, &createdAt, &updatedAt, &indexedAt,
		&d.Kind, &d.NoteType, &d.NoteTypeSource, &pinned, &d.SortIndex,
	); err != nil {
		return document{}, err
	}

	if folderID.Valid {
		v := folderID.String
		d.FolderID = &v
	}
	d.Enrich = enrich != 0
	d.ForceOCR = forceOCR != 0
	d.Pinned = pinned != 0
	d.CreatedAt = time.Unix(createdAt, 0).UTC()
	d.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	if indexedAt.Valid {
		t := time.Unix(indexedAt.Int64, 0).UTC()
		d.IndexedAt = &t
	}
	return d, nil
}

// sqlQueryer is satisfied by both *sql.DB and *sql.Tx, letting the read
// helpers below (folderPath, folderSubtreeIDs, folderNameTaken, rowExists,
// documentTagsOf, queryDocuments) run identically whether called at the top
// of a public method or from inside another method's transaction.
type sqlQueryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// rowExists reports whether query (expected to SELECT a single sentinel
// column such as "1") returns any row.
func rowExists(q sqlQueryer, query string, args ...any) (bool, error) {
	var x int
	err := q.QueryRow(query, args...).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func checkRowsAffected(res sql.Result, notFoundErr error) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return notFoundErr
	}
	return nil
}

func nullableString(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// validateFolderName trims name and enforces the 1-120 character, no-"/"
// rule shared by CreateFolder and RenameFolder.
func validateFolderName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > 120 || strings.Contains(trimmed, "/") {
		return "", errFolderNameInvalid
	}
	return trimmed, nil
}

// folderSiblingMatch is the one place the sibling rule lives: a folder under
// the parent (root is the empty key) with this name, case-insensitively. Its
// two placeholders take the parent key, then the name.
const folderSiblingMatch = `COALESCE(parent_id,'') = ? AND lower(name) = lower(?)`

// folderNameTaken reports whether another folder (any id other than
// excludeID) already has name (case-insensitively) under parentID.
// excludeID is "" for a brand new folder (CreateFolder), where nothing
// should be excluded.
func folderNameTaken(q sqlQueryer, parentID *string, name, excludeID string) (bool, error) {
	var parentKey string
	if parentID != nil {
		parentKey = *parentID
	}
	return rowExists(q,
		`SELECT 1 FROM document_folders WHERE `+folderSiblingMatch+` AND id != ? LIMIT 1`,
		parentKey, name, excludeID)
}

// folderPath returns id's ancestor chain root-first, id itself last, via a
// recursive CTE that walks parent_id upward. errFolderNotFound if id does
// not exist.
func folderPath(q sqlQueryer, id string) ([]documentFolder, error) {
	rows, err := q.Query(`
		WITH RECURSIVE path(id, parent_id, name, created_at, updated_at, depth) AS (
			SELECT id, parent_id, name, created_at, updated_at, 0 FROM document_folders WHERE id = ?
			UNION ALL
			SELECT f.id, f.parent_id, f.name, f.created_at, f.updated_at, path.depth + 1
			FROM document_folders f JOIN path ON f.id = path.parent_id
		)
		SELECT id, parent_id, name, created_at, updated_at FROM path ORDER BY depth DESC`, id)
	if err != nil {
		return nil, fmt.Errorf("folder path: %w", err)
	}
	defer rows.Close()

	var out []documentFolder
	for rows.Next() {
		var f documentFolder
		var parentID sql.NullString
		var created, updated int64
		if err := rows.Scan(&f.ID, &parentID, &f.Name, &created, &updated); err != nil {
			return nil, fmt.Errorf("folder path: scan: %w", err)
		}
		if parentID.Valid {
			v := parentID.String
			f.ParentID = &v
		}
		f.CreatedAt = time.Unix(created, 0).UTC()
		f.UpdatedAt = time.Unix(updated, 0).UTC()
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("folder path: %w", err)
	}
	if len(out) == 0 {
		return nil, errFolderNotFound
	}
	return out, nil
}

// folderSubtreeIDs returns rootID plus every descendant folder id, via a
// recursive CTE walking parent_id downward. errFolderNotFound if rootID
// does not exist - a bogus folder id filters to "nothing" only by way of an
// explicit error, never silently.
func folderSubtreeIDs(q sqlQueryer, rootID string) ([]string, error) {
	ok, err := rowExists(q, `SELECT 1 FROM document_folders WHERE id = ?`, rootID)
	if err != nil {
		return nil, fmt.Errorf("folder subtree: check root: %w", err)
	}
	if !ok {
		return nil, errFolderNotFound
	}

	rows, err := q.Query(`
		WITH RECURSIVE sub(id) AS (
			SELECT id FROM document_folders WHERE id = ?
			UNION ALL
			SELECT f.id FROM document_folders f JOIN sub ON f.parent_id = sub.id
		)
		SELECT id FROM sub`, rootID)
	if err != nil {
		return nil, fmt.Errorf("folder subtree: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("folder subtree: scan: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// documentTagsOf returns docID's tags split by source.
func documentTagsOf(q sqlQueryer, docID string) (operator, suggested []string, err error) {
	rows, err := q.Query(`SELECT tag, source FROM document_tags WHERE document_id = ? ORDER BY tag`, docID)
	if err != nil {
		return nil, nil, fmt.Errorf("document tags: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var tag, source string
		if err := rows.Scan(&tag, &source); err != nil {
			return nil, nil, fmt.Errorf("document tags: scan: %w", err)
		}
		if source == "operator" {
			operator = append(operator, tag)
		} else {
			suggested = append(suggested, tag)
		}
	}
	return operator, suggested, rows.Err()
}

// TagCounts returns the tags that earn a place in the B3 API's GET
// /api/documents/tags chip list (documents_handlers.go), alphabetically,
// with how many distinct documents carry each one (operator- and
// suggested-sourced alike, counted together, as now). A tag qualifies if at
// least one document carries it as an operator tag, or if at least two
// distinct documents carry it from any source. Mate's enrichment
// (SetSuggested) proposes several suggested tags per document, almost all
// used once; those are excluded here so the chip row doesn't drown in
// singletons, but a tag this excludes is untouched everywhere else - it
// stays on its document, stays searchable, and stays filterable by ?tag=
// (List/Search's own document_tags queries, not this one).
func (s *documentStore) TagCounts() ([]documentTagCount, error) {
	defer lockDocumentsTagCounts.held(&s.mu).release()

	rows, err := s.db.Query(`
		SELECT tag, COUNT(DISTINCT document_id) FROM document_tags
		GROUP BY tag
		HAVING SUM(CASE WHEN source = 'operator' THEN 1 ELSE 0 END) > 0
		    OR COUNT(DISTINCT document_id) >= 2
		ORDER BY tag`)
	if err != nil {
		return nil, fmt.Errorf("tag counts: %w", err)
	}
	defer rows.Close()

	var out []documentTagCount
	for rows.Next() {
		var tc documentTagCount
		if err := rows.Scan(&tc.Tag, &tc.Count); err != nil {
			return nil, fmt.Errorf("tag counts: scan: %w", err)
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}

// attachTags fills doc.OperatorTags/SuggestedTags from document_tags.
func (s *documentStore) attachTags(q sqlQueryer, doc *document) error {
	operator, suggested, err := documentTagsOf(q, doc.ID)
	if err != nil {
		return err
	}
	doc.OperatorTags = operator
	doc.SuggestedTags = suggested
	return nil
}

// rebuildMetaChunkTx rewrites docID's meta chunk (seq 0, source 'meta'):
// title, filename, folder path, tags (operator plus suggested), summary
// and notes, all in one chunk so metadata and body text share the same
// bm25 ranking (ADR 0106). Called - always inside the caller's own
// transaction - by Insert, UpdateMeta, SetSuggested and MoveDocuments for
// the document itself, and by rebuildMetaChunksUnderFolderTx for every
// document under a renamed or moved folder.
func rebuildMetaChunkTx(tx *sql.Tx, docID string) error {
	var title, filename, notes, summary string
	var folderID sql.NullString
	err := tx.QueryRow(`SELECT title, filename, notes, summary, folder_id FROM documents WHERE id = ?`, docID).
		Scan(&title, &filename, &notes, &summary, &folderID)
	if errors.Is(err, sql.ErrNoRows) {
		return errDocumentNotFound
	}
	if err != nil {
		return fmt.Errorf("rebuild meta chunk: read document: %w", err)
	}

	var folderPathText string
	if folderID.Valid {
		path, err := folderPath(tx, folderID.String)
		if err != nil {
			return fmt.Errorf("rebuild meta chunk: folder path: %w", err)
		}
		names := make([]string, len(path))
		for i, f := range path {
			names[i] = f.Name
		}
		folderPathText = strings.Join(names, "/")
	}

	operatorTags, suggestedTags, err := documentTagsOf(tx, docID)
	if err != nil {
		return fmt.Errorf("rebuild meta chunk: tags: %w", err)
	}
	allTags := append(append([]string{}, operatorTags...), suggestedTags...)

	var text strings.Builder
	text.WriteString(title)
	text.WriteByte('\n')
	text.WriteString(filename)
	if folderPathText != "" {
		text.WriteByte('\n')
		text.WriteString(folderPathText)
	}
	if len(allTags) > 0 {
		text.WriteByte('\n')
		text.WriteString(strings.Join(allTags, " "))
	}
	if summary != "" {
		text.WriteByte('\n')
		text.WriteString(summary)
	}
	if notes != "" {
		text.WriteByte('\n')
		text.WriteString(notes)
	}

	if _, err := tx.Exec(`DELETE FROM document_chunks WHERE document_id = ? AND seq = 0 AND source = 'meta'`, docID); err != nil {
		return fmt.Errorf("rebuild meta chunk: delete: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO document_chunks (document_id, seq, source, page_start, page_end, heading, text) VALUES (?, 0, 'meta', 0, 0, ?, ?)`,
		docID, title, text.String(),
	); err != nil {
		return fmt.Errorf("rebuild meta chunk: insert: %w", err)
	}
	return nil
}

// rebuildMetaChunksUnderFolderTx rebuilds the meta chunk of every document
// in folderID's subtree (folderID included), so a rename or move of the
// folder itself is reflected in every affected document's searchable
// folder-path text.
func (s *documentStore) rebuildMetaChunksUnderFolderTx(tx *sql.Tx, folderID string) error {
	ids, err := folderSubtreeIDs(tx, folderID)
	if err != nil {
		return fmt.Errorf("rebuild meta chunks under folder: %w", err)
	}

	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}

	rows, err := tx.Query(`SELECT id FROM documents WHERE folder_id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return fmt.Errorf("rebuild meta chunks under folder: list documents: %w", err)
	}
	var docIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("rebuild meta chunks under folder: scan: %w", err)
		}
		docIDs = append(docIDs, id)
	}
	scanErr := rows.Err()
	rows.Close()
	if scanErr != nil {
		return fmt.Errorf("rebuild meta chunks under folder: %w", scanErr)
	}

	for _, id := range docIDs {
		if err := rebuildMetaChunkTx(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// ── documents ────────────────────────────────────────────────────────────

// Insert adds a new document row: pending/extract, with the caller's
// SHA256/Filename/MIME/SizeBytes/FolderID/Enrich/Title/Notes and every
// other field at its zero value, plus doc.OperatorTags (if any) written as
// its initial operator tag set in the same transaction - not a separate
// UpdateMeta call after the fact, which a caller retrying a failed upload
// would silently skip on the resulting duplicate response. On a duplicate
// sha256, Insert instead returns the EXISTING document (not the input's
// fields) wrapped in errDocumentDuplicate -
// callers check errors.Is(err, errDocumentDuplicate) and use the returned
// document's id rather than paying for a second OCR pass over identical
// bytes.
//
// doc.ID and doc.CreatedAt, if the caller already set them, are used as-is
// instead of being generated here - the one difference from every field
// above, and needed only by InsertNote (notes_store.go). A note's
// frontmatter bakes in its own id and created timestamp BEFORE the row
// exists (they're part of what gets hashed into the note's content-
// addressed sha256 - plan §1), so InsertNote has to hand Insert the exact
// id/timestamp it already rendered, not receive a fresh pair back that
// would no longer match the bytes on disk. Every pre-existing caller
// leaves both fields at their zero value (ID: "", CreatedAt: time.Time{}),
// so this is purely additive: doc.ID == "" still means "assign a new
// uuid", and doc.CreatedAt.IsZero() still means "stamp it now", exactly as
// before.
func (s *documentStore) Insert(doc document) (document, error) {
	h := lockDocumentsInsert.held(&s.mu)
	defer h.release()

	existing, err := scanDocument(s.db.QueryRow(`SELECT `+documentColumns+` FROM documents WHERE sha256 = ?`, doc.SHA256))
	if err == nil {
		if tagErr := s.attachTags(s.db, &existing); tagErr != nil {
			return document{}, tagErr
		}
		return existing, fmt.Errorf("document with sha256 %s already exists as %s: %w", doc.SHA256, existing.ID, errDocumentDuplicate)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return document{}, fmt.Errorf("insert document: check duplicate: %w", err)
	}

	if doc.FolderID != nil {
		ok, err := rowExists(s.db, `SELECT 1 FROM document_folders WHERE id = ?`, *doc.FolderID)
		if err != nil {
			return document{}, fmt.Errorf("insert document: check folder: %w", err)
		}
		if !ok {
			return document{}, errFolderNotFound
		}
	}

	if doc.ID == "" {
		doc.ID = uuid.NewString()
	}
	if doc.Kind == "" {
		// Every caller before the notes feature (uploadDocumentHandler, and
		// every test fixture in this package) never sets Kind at all -
		// defaulting it here, rather than requiring each of them to spell
		// out Kind: "file", is what keeps this change purely additive. Only
		// InsertNote (notes_store.go) ever sets it explicitly, to "note".
		doc.Kind = "file"
	}
	doc.Status = "pending"
	doc.Stage = "extract"
	doc.IndexedWith = ""
	doc.Error = ""
	doc.IndexedAt = nil
	initialTags := doc.OperatorTags

	err = s.runTxLocked(h, func(tx *sql.Tx, now time.Time) error {
		if doc.CreatedAt.IsZero() {
			doc.CreatedAt = now
		}
		doc.UpdatedAt = now
		if _, err := tx.Exec(
			`INSERT INTO documents (id, sha256, folder_id, filename, title, notes, mime, size_bytes, page_count, summary, markdown, status, stage, enrich, force_ocr, indexed_with, error, index_model, index_cost_usd, created_at, updated_at, indexed_at, kind, note_type, note_type_source, pinned, sort_index)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			doc.ID, doc.SHA256, nullableString(doc.FolderID), doc.Filename, doc.Title, doc.Notes, doc.MIME, doc.SizeBytes, doc.PageCount,
			doc.Summary, doc.Markdown, doc.Status, doc.Stage, boolToInt(doc.Enrich), boolToInt(doc.ForceOCR), doc.IndexedWith, doc.Error,
			doc.IndexModel, doc.IndexCostUSD, doc.CreatedAt.Unix(), now.Unix(), nil,
			doc.Kind, doc.NoteType, doc.NoteTypeSource, boolToInt(doc.Pinned), doc.SortIndex,
		); err != nil {
			return fmt.Errorf("insert document: %w", err)
		}

		if err := insertOperatorTagsTx(tx, doc.ID, initialTags); err != nil {
			return fmt.Errorf("insert document: tags: %w", err)
		}

		if err := rebuildMetaChunkTx(tx, doc.ID); err != nil {
			return err
		}

		if err := s.attachTags(tx, &doc); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return document{}, err
	}
	return doc, nil
}

// Get looks up a single document by id, tags included.
// errDocumentNotFound if id does not exist.
func (s *documentStore) Get(id string) (document, error) {
	defer lockDocumentsGet.held(&s.mu).release()

	doc, err := scanDocument(s.db.QueryRow(`SELECT `+documentColumns+` FROM documents WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return document{}, errDocumentNotFound
	}
	if err != nil {
		return document{}, fmt.Errorf("get document: %w", err)
	}
	if err := s.attachTags(s.db, &doc); err != nil {
		return document{}, err
	}
	return doc, nil
}

// HasSHA says whether a document with this content hash exists.
func (s *documentStore) HasSHA(sha256 string) (bool, error) {
	defer lockDocumentsHasSHA.held(&s.mu).release()
	ok, err := rowExists(s.db, `SELECT 1 FROM documents WHERE sha256 = ? LIMIT 1`, sha256)
	if err != nil {
		return false, fmt.Errorf("check document by sha256: %w", err)
	}
	return ok, nil
}

// GetBySHA looks up a single document by its sha256. ok is false, with a
// nil error, when no document has that hash - the normal "no such upload
// yet" case a duplicate check makes on every upload, not a database
// failure.
func (s *documentStore) GetBySHA(sha256 string) (document, bool, error) {
	defer lockDocumentsGetBySHA.held(&s.mu).release()

	doc, err := scanDocument(s.db.QueryRow(`SELECT `+documentColumns+` FROM documents WHERE sha256 = ?`, sha256))
	if errors.Is(err, sql.ErrNoRows) {
		return document{}, false, nil
	}
	if err != nil {
		return document{}, false, fmt.Errorf("get document by sha256: %w", err)
	}
	if err := s.attachTags(s.db, &doc); err != nil {
		return document{}, false, err
	}
	return doc, true, nil
}

// documentsRootFolderSentinel is the folderID value queryDocuments and
// Search treat as "the root level" rather than a real folder id - the B3
// HTTP API's "folder=root" query value (documents_handlers.go) resolves to
// a pointer to this. It has to be a sentinel distinct from nil (queryDocuments'
// own doc comment: nil already means "no filter, every document
// everywhere") and distinct from any real folder id, which CreateFolder
// guarantees by always assigning a uuid - "" can never collide with one.
const documentsRootFolderSentinel = ""

// queryDocuments builds and runs the shared filtered-listing query behind
// List: folderID nil means no folder filter at all (every document,
// anywhere); a non-nil folderID scopes to that folder, its full subtree
// too when recursive is true; folderID pointing at documentsRootFolderSentinel
// scopes to documents with no folder at all (or, recursively, to the whole
// tree - root's subtree is everything). This is a distinct contract from
// ListFolder's parentID, where nil means "the root folder" specifically
// rather than "no filter" - the two methods answer different questions (a
// flat/searchable listing vs. one level of folder browsing) and are kept as
// separate query paths rather than forced to share one nil convention.
func queryDocuments(q sqlQueryer, folderID *string, recursive bool, tag string, limit, offset int) ([]document, error) {
	query := `SELECT ` + documentColumns + ` FROM documents d WHERE 1=1`
	var args []any

	if folderID != nil {
		if *folderID == documentsRootFolderSentinel {
			// The root sentinel (see its doc comment): a non-recursive
			// listing is exactly the documents with no folder at all; a
			// recursive one is the whole tree, i.e. no filter, since root's
			// subtree is every folder there is.
			if !recursive {
				query += ` AND d.folder_id IS NULL`
			}
		} else if recursive {
			ids, err := folderSubtreeIDs(q, *folderID)
			if err != nil {
				return nil, err
			}
			placeholders := make([]string, len(ids))
			for i, fid := range ids {
				placeholders[i] = "?"
				args = append(args, fid)
			}
			query += ` AND d.folder_id IN (` + strings.Join(placeholders, ",") + `)`
		} else {
			ok, err := rowExists(q, `SELECT 1 FROM document_folders WHERE id = ?`, *folderID)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, errFolderNotFound
			}
			query += ` AND d.folder_id = ?`
			args = append(args, *folderID)
		}
	}
	if tag != "" {
		query += ` AND EXISTS (SELECT 1 FROM document_tags t WHERE t.document_id = d.id AND t.tag = ?)`
		args = append(args, tag)
	}
	// created_at is whole seconds, so several documents inserted in the same
	// second would otherwise sort in no fixed order between calls (SQLite
	// makes no promise about ties) - unstable across pages of the same
	// listing. d.id as a tiebreaker fixes the order the same way
	// NextPending's own ORDER BY already does.
	query += ` ORDER BY d.created_at DESC, d.id DESC`
	if limit > 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, limit, offset)
	}

	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}
	defer rows.Close()

	var out []document
	for rows.Next() {
		doc, err := scanDocument(rows)
		if err != nil {
			return nil, fmt.Errorf("list documents: scan: %w", err)
		}
		out = append(out, doc)
	}
	return out, rows.Err()
}

// List returns documents matching the given filters, newest first. limit<=0
// means no LIMIT/OFFSET at all (every matching row). See queryDocuments for
// the folderID/recursive contract.
func (s *documentStore) List(folderID *string, recursive bool, tag string, limit, offset int) ([]document, error) {
	defer lockDocumentsList.held(&s.mu).release()

	docs, err := queryDocuments(s.db, folderID, recursive, tag, limit, offset)
	if err != nil {
		return nil, err
	}
	for i := range docs {
		if err := s.attachTags(s.db, &docs[i]); err != nil {
			return nil, err
		}
	}
	return docs, nil
}

// Count returns the total number of documents - a single SELECT count(*),
// for a caller (collectAssistantPromptContext, assistant_prompt.go) that
// only ever wanted how many there are, not List(nil, false, "", 0, 0)'s
// full rows (every column including markdown, plus one tag query per row)
// just to take len() of the result.
func (s *documentStore) Count() (int, error) {
	defer lockDocumentsCount.held(&s.mu).release()

	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM documents`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count documents: %w", err)
	}
	return n, nil
}

// Search runs an already-sanitised FTS5 MATCH string (B2's ftsMatchQuery
// sanitises operator input into this form) against document_chunks_fts,
// weighting a heading hit (the meta chunk's title lives in heading) above a
// body hit via bm25(fts,1.0,2.0), and returning a two-marker-delimited
// snippet per SQLite's snippet(). Every matching chunk is read in score
// order (rows.Close, deferred below, makes stopping partway through cheap)
// and collapsed to the single best chunk per document; the first offset
// distinct documents are skipped, and reading stops once limit documents
// have been collected past that point. There is no separate cap on how
// many raw chunk hits are scanned first - an earlier LIMIT 200 there made a
// document unreachable whenever 200 other documents' chunks all outranked
// its own single hit. An empty (post-sanitising) query is "no hits", not an
// error - FTS5 rejects an empty MATCH string outright, so this is checked
// before ever reaching SQL.
func (s *documentStore) Search(query string, folderID *string, recursive bool, tag string, limit, offset int) ([]documentSearchResult, error) {
	defer lockDocumentsSearch.held(&s.mu).release()

	if strings.TrimSpace(query) == "" || limit <= 0 {
		return nil, nil
	}

	sqlQuery := `
		SELECT d.id, d.filename, d.title, d.status, d.folder_id, d.mime, c.page_start, c.heading,
		       snippet(document_chunks_fts, 0, char(2), char(3), '…', 16) AS snippet,
		       bm25(document_chunks_fts, 1.0, 2.0) AS score
		FROM document_chunks_fts
		JOIN document_chunks c ON c.id = document_chunks_fts.rowid
		JOIN documents d ON d.id = c.document_id
		WHERE document_chunks_fts MATCH ?`
	args := []any{query}

	if folderID != nil {
		if *folderID == documentsRootFolderSentinel {
			// See queryDocuments' identical branch and the sentinel's doc
			// comment: non-recursive root means "no folder at all";
			// recursive root means "no filter", since root's subtree is
			// every folder there is.
			if !recursive {
				sqlQuery += ` AND d.folder_id IS NULL`
			}
		} else if recursive {
			ids, err := folderSubtreeIDs(s.db, *folderID)
			if err != nil {
				return nil, err
			}
			placeholders := make([]string, len(ids))
			for i, fid := range ids {
				placeholders[i] = "?"
				args = append(args, fid)
			}
			sqlQuery += ` AND d.folder_id IN (` + strings.Join(placeholders, ",") + `)`
		} else {
			ok, err := rowExists(s.db, `SELECT 1 FROM document_folders WHERE id = ?`, *folderID)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, errFolderNotFound
			}
			sqlQuery += ` AND d.folder_id = ?`
			args = append(args, *folderID)
		}
	}
	if tag != "" {
		sqlQuery += ` AND EXISTS (SELECT 1 FROM document_tags t WHERE t.document_id = d.id AND t.tag = ?)`
		args = append(args, tag)
	}
	sqlQuery += ` ORDER BY score`

	rows, err := s.db.Query(sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("search documents: %w", err)
	}
	defer rows.Close()

	seen := map[string]bool{}
	skipped := 0
	var out []documentSearchResult
	for rows.Next() {
		var r documentSearchResult
		var folderID sql.NullString
		if err := rows.Scan(&r.DocumentID, &r.Filename, &r.Title, &r.Status, &folderID, &r.Mime, &r.PageStart, &r.Heading, &r.Snippet, &r.Score); err != nil {
			return nil, fmt.Errorf("scan search result: %w", err)
		}
		if folderID.Valid {
			v := folderID.String
			r.FolderID = &v
		}
		if seen[r.DocumentID] {
			continue
		}
		seen[r.DocumentID] = true
		if skipped < offset {
			skipped++
			continue
		}
		out = append(out, r)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// taggedDocument is the little of a document the marina link needs.
type taggedDocument struct {
	ID       string
	Title    string
	Filename string
}

// DocumentsTaggedWith returns up to limit documents carrying an operator tag
// equal to name, newest first. The match is the whole tag, ignoring case and
// the spaces round either side, so "Coral Sea Marina" never finds a document
// tagged "Coral Sea Marina Resort". Suggested tags do not count: a receipt
// whose text names the marina is not the marina's map. Case is folded here
// rather than in SQL, whose lower() leaves accented letters alone. A blank
// name matches nothing.
func (s *documentStore) DocumentsTaggedWith(name string, limit int) ([]taggedDocument, error) {
	if limit <= 0 {
		return nil, nil
	}
	return s.taggedDocuments(lockDocumentsDocumentsTaggedWith, name, limit)
}

// taggedDocuments is DocumentsTaggedWith with limit <= 0 meaning no limit. op
// is the caller's, so each caller records under its own name.
func (s *documentStore) taggedDocuments(op *lockOp, name string, limit int) ([]taggedDocument, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	defer op.held(&s.mu).release()

	rows, err := s.db.Query(`SELECT id, title, filename, tag FROM documents
		JOIN document_tags ON document_id = id
		WHERE source = 'operator'
		ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("documents tagged with %q: %w", name, err)
	}
	defer rows.Close()
	var out []taggedDocument
	seen := map[string]bool{}
	for (limit <= 0 || len(out) < limit) && rows.Next() {
		var d taggedDocument
		var tag string
		if err := rows.Scan(&d.ID, &d.Title, &d.Filename, &tag); err != nil {
			return nil, fmt.Errorf("documents tagged with %q: scan: %w", name, err)
		}
		if seen[d.ID] || !strings.EqualFold(strings.TrimSpace(tag), name) {
			continue
		}
		seen[d.ID] = true
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("documents tagged with %q: %w", name, err)
	}
	return out, nil
}

// documentsWithOperatorTag returns every document the marina link would find
// for tag, in full, for the record listing.
func (s *documentStore) documentsWithOperatorTag(tag string) ([]document, error) {
	found, err := s.taggedDocuments(lockDocumentsDocumentsWithOperatorTag, tag, 0)
	if err != nil {
		return nil, err
	}
	out := make([]document, 0, len(found))
	for _, f := range found {
		d, err := s.Get(f.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// insertOperatorTagsTx inserts tags (trimmed, empty entries skipped - the
// same rule an operator retyping the field with stray commas gets) as
// docID's operator tags inside tx, promoting a tag already present as
// merely suggested to operator source rather than duplicating it. Shared by
// Insert (an upload's initial tag set) and updateMetaTx (an operator edit)
// so the two never drift apart on the trim/skip-empty/promote rule.
func insertOperatorTagsTx(tx *sql.Tx, docID string, tags []string) error {
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, err := tx.Exec(
			`INSERT INTO document_tags (document_id, tag, source) VALUES (?, ?, 'operator')
			 ON CONFLICT(document_id, tag) DO UPDATE SET source = 'operator'`,
			docID, tag,
		); err != nil {
			return fmt.Errorf("insert operator tag %q: %w", tag, err)
		}
	}
	return nil
}

// updateMetaTx is UpdateMeta's body, factored out so PatchDocument
// (documents_handlers.go's combined PATCH) can apply title/notes/tags in
// the same transaction as a folder move rather than two separate commits.
// It does not rebuild the meta chunk itself - PatchDocument and UpdateMeta
// each do that once, after every edit they're applying has landed.
func updateMetaTx(tx *sql.Tx, now time.Time, id string, title, notes *string, tags []string) error {
	ok, err := rowExists(tx, `SELECT 1 FROM documents WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("update meta: check document: %w", err)
	}
	if !ok {
		return errDocumentNotFound
	}

	if title != nil {
		if _, err := tx.Exec(`UPDATE documents SET title = ?, updated_at = ? WHERE id = ?`, *title, now.Unix(), id); err != nil {
			return fmt.Errorf("update meta: title: %w", err)
		}
	}
	if notes != nil {
		if _, err := tx.Exec(`UPDATE documents SET notes = ?, updated_at = ? WHERE id = ?`, *notes, now.Unix(), id); err != nil {
			return fmt.Errorf("update meta: notes: %w", err)
		}
	}
	if tags != nil {
		if _, err := tx.Exec(`DELETE FROM document_tags WHERE document_id = ? AND source = 'operator'`, id); err != nil {
			return fmt.Errorf("update meta: clear tags: %w", err)
		}
		if err := insertOperatorTagsTx(tx, id, tags); err != nil {
			return fmt.Errorf("update meta: %w", err)
		}
	}
	return nil
}

// UpdateMeta applies operator edits: title and notes update only when
// non-nil (PATCH semantics - omitted fields are left alone), and tags, when
// non-nil, fully REPLACES the operator-sourced tag set (an empty non-nil
// slice clears it). A tag already present as a suggested tag is promoted to
// operator source rather than duplicated. The meta chunk is rebuilt
// afterward so search reflects the edit immediately.
func (s *documentStore) UpdateMeta(id string, title, notes *string, tags []string) error {
	return s.RunTx(lockDocumentsUpdateMeta, func(tx *sql.Tx, now time.Time) error {
		if err := updateMetaTx(tx, now, id, title, notes, tags); err != nil {
			return err
		}
		return rebuildMetaChunkTx(tx, id)
	})
}

// SetSuggested records Mate's enrichment proposal (B4): summary is always
// replaced; title only fills in an empty title (an operator's own title is
// never overwritten); each tag is inserted with source 'suggested' via
// INSERT OR IGNORE, so a tag already present as an operator tag keeps that
// source rather than being duplicated or downgraded. The meta chunk is
// rebuilt afterward.
func (s *documentStore) SetSuggested(id, title, summary string, tags []string) error {
	return s.RunTx(lockDocumentsSetSuggested, func(tx *sql.Tx, now time.Time) error {
		var currentTitle string
		if err := tx.QueryRow(`SELECT title FROM documents WHERE id = ?`, id).Scan(&currentTitle); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errDocumentNotFound
			}
			return fmt.Errorf("set suggested: read document: %w", err)
		}

		newTitle := currentTitle
		if strings.TrimSpace(currentTitle) == "" {
			newTitle = title
		}
		if _, err := tx.Exec(`UPDATE documents SET title = ?, summary = ?, updated_at = ? WHERE id = ?`, newTitle, summary, now.Unix(), id); err != nil {
			return fmt.Errorf("set suggested: update: %w", err)
		}

		for _, tag := range tags {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				continue
			}
			if _, err := tx.Exec(
				`INSERT INTO document_tags (document_id, tag, source) VALUES (?, ?, 'suggested') ON CONFLICT(document_id, tag) DO NOTHING`,
				id, tag,
			); err != nil {
				return fmt.Errorf("set suggested: insert tag %q: %w", tag, err)
			}
		}

		return rebuildMetaChunkTx(tx, id)
	})
}

// ReplaceChunks atomically swaps every chunk whose source is in sources for
// the given chunks, all in one transaction: neither a partial delete nor a
// partial insert can be observed by a concurrent Search. Does not touch the
// meta chunk (source 'meta') unless the caller explicitly lists it in
// sources - callers replacing extracted or OCR'd body text pass
// []string{"local"} or []string{"local","ocr"}, never "meta".
func (s *documentStore) ReplaceChunks(id string, sources []string, chunks []documentChunk) error {
	return s.RunTx(lockDocumentsReplaceChunks, func(tx *sql.Tx, _ time.Time) error {
		ok, err := rowExists(tx, `SELECT 1 FROM documents WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("replace chunks: check document: %w", err)
		}
		if !ok {
			return errDocumentNotFound
		}

		for _, source := range sources {
			if _, err := tx.Exec(`DELETE FROM document_chunks WHERE document_id = ? AND source = ?`, id, source); err != nil {
				return fmt.Errorf("replace chunks: delete %s: %w", source, err)
			}
		}

		for _, chunk := range chunks {
			if _, err := tx.Exec(
				`INSERT INTO document_chunks (document_id, seq, source, page_start, page_end, heading, text) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				id, chunk.Seq, chunk.Source, chunk.PageStart, chunk.PageEnd, chunk.Heading, chunk.Text,
			); err != nil {
				return fmt.Errorf("replace chunks: insert: %w", err)
			}
		}
		return nil
	})
}

// ChunksFrom returns id's chunks with seq >= fromSeq, ordered by seq - the
// B3 API's paginated GET .../text endpoint (documents_handlers.go). Callers
// pass fromSeq=1 to skip the meta chunk (seq 0, metadata rather than
// document text) and start at the actual body; fromSeq=0 includes it.
// errDocumentNotFound if id does not exist - an empty result on its own
// can't distinguish "no chunks yet" (a pending document) from "no such
// document" the way this codebase's fail-fast policy requires.
func (s *documentStore) ChunksFrom(id string, fromSeq int) ([]documentChunk, error) {
	defer lockDocumentsChunksFrom.held(&s.mu).release()

	ok, err := rowExists(s.db, `SELECT 1 FROM documents WHERE id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("chunks from: check document: %w", err)
	}
	if !ok {
		return nil, errDocumentNotFound
	}

	rows, err := s.db.Query(
		`SELECT id, document_id, seq, source, page_start, page_end, heading, text
		 FROM document_chunks WHERE document_id = ? AND seq >= ? ORDER BY seq`,
		id, fromSeq,
	)
	if err != nil {
		return nil, fmt.Errorf("chunks from: %w", err)
	}
	defer rows.Close()

	var out []documentChunk
	for rows.Next() {
		var ch documentChunk
		if err := rows.Scan(&ch.ID, &ch.DocumentID, &ch.Seq, &ch.Source, &ch.PageStart, &ch.PageEnd, &ch.Heading, &ch.Text); err != nil {
			return nil, fmt.Errorf("chunks from: scan: %w", err)
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

// SetExtracted stores the extract stage's flattened Markdown and page count
// on the document row (B4's documents_indexer.go) - separate from
// ReplaceChunks(local), which stores the same text chunked for search: the
// enrich stage's text-layer-PDF and text-type branches need the whole
// markdown in one string (the first 24k characters of it) to send
// OpenRouter, not the chunk-by-chunk form, and documentNeedsOCR recomputes
// the OCR heuristic from markdown/page_count after a restart rather than
// needing its own persisted column.
func (s *documentStore) SetExtracted(id, markdown string, pageCount int) error {
	defer lockDocumentsSetExtracted.held(&s.mu).release()

	res, err := s.db.Exec(`UPDATE documents SET markdown = ?, page_count = ?, updated_at = ? WHERE id = ?`, markdown, pageCount, s.now().Unix(), id)
	if err != nil {
		return fmt.Errorf("set extracted: %w", err)
	}
	return checkRowsAffected(res, errDocumentNotFound)
}

// SetWarning stores a non-fatal message in documents.error without
// disturbing status, stage or indexed_with (B4's documents_indexer.go): a
// document whose extract stage found some but not all pages unreadable
// still reaches indexed, but the warning needs to survive SetIndexed's own
// unconditional error=” clear (SetIndexed marks a clean finish; this
// records that the finish was not entirely clean) - so the indexer calls
// SetIndexed first, then SetWarning, whenever there is one to carry
// forward.
func (s *documentStore) SetWarning(id, msg string) error {
	defer lockDocumentsSetWarning.held(&s.mu).release()

	res, err := s.db.Exec(`UPDATE documents SET error = ?, updated_at = ? WHERE id = ?`, msg, s.now().Unix(), id)
	if err != nil {
		return fmt.Errorf("set warning: %w", err)
	}
	return checkRowsAffected(res, errDocumentNotFound)
}

// AddIndexCost records which model performed an enrich-stage OpenRouter
// call and adds its usage.cost to the document's running index_cost_usd
// total (B4's documents_enrich.go) - a running total, not an overwrite,
// since a document reindexed more than once should show everything spent
// on it, not just the most recent pass.
func (s *documentStore) AddIndexCost(id, model string, cost float64) error {
	defer lockDocumentsAddIndexCost.held(&s.mu).release()

	res, err := s.db.Exec(
		`UPDATE documents SET index_model = ?, index_cost_usd = index_cost_usd + ?, updated_at = ? WHERE id = ?`,
		model, cost, s.now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("add index cost: %w", err)
	}
	return checkRowsAffected(res, errDocumentNotFound)
}

// AddEmbedCost adds cost to the document's running index_cost_usd total
// (E1c's embedding pass) WITHOUT touching index_model - the one difference
// from AddIndexCost above, and the reason this is a separate method rather
// than AddIndexCost called with a second model name. index_model records
// which model performed the enrich stage's OCR/summarise call
// (documents_enrich.go); the embedding pass is a different model entirely,
// doing a different job (turning a chunk's text into a vector, not
// reading the document), and must never overwrite that name with its own -
// there is only one index_model column, and it belongs to whichever model
// actually read the document. index_cost_usd, by contrast, is one running
// total for whatever OpenRouter spend a document has accumulated across
// both jobs, so it accumulates here exactly the way AddIndexCost's own
// does.
func (s *documentStore) AddEmbedCost(id string, cost float64) error {
	defer lockDocumentsAddEmbedCost.held(&s.mu).release()

	res, err := s.db.Exec(
		`UPDATE documents SET index_cost_usd = index_cost_usd + ?, updated_at = ? WHERE id = ?`,
		cost, s.now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("add embed cost: %w", err)
	}
	return checkRowsAffected(res, errDocumentNotFound)
}

func (s *documentStore) SetStage(id, stage string) error {
	defer lockDocumentsSetStage.held(&s.mu).release()

	res, err := s.db.Exec(`UPDATE documents SET stage = ?, updated_at = ? WHERE id = ?`, stage, s.now().Unix(), id)
	if err != nil {
		return fmt.Errorf("set stage: %w", err)
	}
	return checkRowsAffected(res, errDocumentNotFound)
}

// SetIndexed marks a document successfully indexed: status/stage go to
// indexed/done, indexedWith records how ("local" or "mate"), any previous
// error is cleared, and indexed_at is stamped. Unconditional - callers that
// need to know whether a concurrent MarkReindex superseded this document
// while it was being worked on (the indexer's own finishIndexed) want
// SetIndexedIfCurrent instead.
func (s *documentStore) SetIndexed(id, indexedWith string) error {
	defer lockDocumentsSetIndexed.held(&s.mu).release()

	now := s.now()
	res, err := s.db.Exec(
		`UPDATE documents SET status = 'indexed', stage = 'done', indexed_with = ?, error = '', indexed_at = ?, updated_at = ? WHERE id = ?`,
		indexedWith, now.Unix(), now.Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("set indexed: %w", err)
	}
	return checkRowsAffected(res, errDocumentNotFound)
}

// SetIndexedIfCurrent is SetIndexed guarded by reindex_seq: the write only
// applies if id's reindex_seq still equals expectedSeq, the value the
// indexer read (document.ReindexSeq) when it popped this document off the
// queue via NextPending. MarkReindex bumps reindex_seq on every explicit
// reindex request, so a mismatch here means the operator asked for a fresh
// pass while this one was still running - documents_handlers.go:791's
// review finding, where the in-flight pass's own SetIndexed used to
// overwrite the pending/extract row MarkReindex had just written,
// silently discarding the request. ok=false with a nil error is that race,
// not a store failure: the row is already exactly where MarkReindex left
// it (pending/extract, force_ocr set), ready for the next pass, and
// finishIndexed's own doc comment covers what the caller does with that.
// ok=false with errDocumentNotFound means id itself no longer exists.
func (s *documentStore) SetIndexedIfCurrent(id string, expectedSeq int, indexedWith string) (bool, error) {
	defer lockDocumentsSetIndexedIfCurrent.held(&s.mu).release()

	now := s.now()
	res, err := s.db.Exec(
		`UPDATE documents SET status = 'indexed', stage = 'done', indexed_with = ?, error = '', indexed_at = ?, updated_at = ? WHERE id = ? AND reindex_seq = ?`,
		indexedWith, now.Unix(), now.Unix(), id, expectedSeq,
	)
	if err != nil {
		return false, fmt.Errorf("set indexed if current: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("set indexed if current: rows affected: %w", err)
	}
	if n > 0 {
		return true, nil
	}
	exists, err := rowExists(s.db, `SELECT 1 FROM documents WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("set indexed if current: check existence: %w", err)
	}
	if !exists {
		return false, errDocumentNotFound
	}
	return false, nil
}

// SetFailed marks a document failed with errMsg, leaving stage as-is (so
// the stage it failed at, e.g. "enrich", stays visible) and indexed_at
// untouched (a document that never finished indexing has no indexed_at).
func (s *documentStore) SetFailed(id, errMsg string) error {
	defer lockDocumentsSetFailed.held(&s.mu).release()

	res, err := s.db.Exec(`UPDATE documents SET status = 'failed', error = ?, updated_at = ? WHERE id = ?`, errMsg, s.now().Unix(), id)
	if err != nil {
		return fmt.Errorf("set failed: %w", err)
	}
	return checkRowsAffected(res, errDocumentNotFound)
}

// MarkReindex resets id to pending/extract for a fresh indexing pass: the
// B3 API's explicit POST .../reindex action (documents_handlers.go), which
// ADR 0106 treats as consent the same way an upload while Mate is on is -
// so enrich is passed in fresh (readiness at the moment of the reindex
// call) rather than reusing whatever the document's enrich column already
// held from its original upload. error is cleared (a previous failure
// shouldn't linger once a fresh attempt is queued) and force_ocr is always
// set: a reindex exists specifically to retry OCR even when the original
// local text looked adequate enough not to need it automatically.
// reindex_seq is bumped every call, unconditionally - it's the fencing
// token SetIndexedIfCurrent uses to detect exactly this call landing while
// the indexer is already mid-pass on id (review finding, same function's
// doc comment).
func (s *documentStore) MarkReindex(id string, enrich bool) error {
	defer lockDocumentsMarkReindex.held(&s.mu).release()

	res, err := s.db.Exec(
		`UPDATE documents SET status = 'pending', stage = 'extract', error = '', force_ocr = 1, enrich = ?, reindex_seq = reindex_seq + 1, updated_at = ? WHERE id = ?`,
		boolToInt(enrich), s.now().Unix(), id,
	)
	if err != nil {
		return fmt.Errorf("mark reindex: %w", err)
	}
	return checkRowsAffected(res, errDocumentNotFound)
}

// NextPending returns the oldest-created pending document, ok=false if
// there is none - the indexer's queue-pop, and how pending rows resume
// after a restart (B4).
func (s *documentStore) NextPending() (document, bool, error) {
	defer lockDocumentsNextPending.held(&s.mu).release()

	doc, err := scanDocument(s.db.QueryRow(`SELECT ` + documentColumns + ` FROM documents WHERE status = 'pending' ORDER BY created_at ASC, id ASC LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return document{}, false, nil
	}
	if err != nil {
		return document{}, false, fmt.Errorf("next pending: %w", err)
	}
	if err := s.attachTags(s.db, &doc); err != nil {
		return document{}, false, err
	}
	return doc, true, nil
}

// Delete removes a document row (and, via ON DELETE CASCADE, its tags and
// chunks - which in turn removes its FTS5 rows through the document_chunks
// triggers) in one transaction, and returns its sha256 so the caller can
// os.Remove the corresponding file after the transaction commits. Delete
// itself never touches the filesystem: a failed file removal must not be
// able to leave a half-deleted database row behind.
func (s *documentStore) Delete(id string) (string, error) {
	var sha string
	err := s.RunTx(lockDocumentsDelete, func(tx *sql.Tx, _ time.Time) error {
		if err := tx.QueryRow(`SELECT sha256 FROM documents WHERE id = ?`, id).Scan(&sha); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errDocumentNotFound
			}
			return fmt.Errorf("delete document: lookup: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM documents WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete document: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return sha, nil
}

// moveDocumentsTx is MoveDocuments' body, factored out so PatchDocument can
// apply a folder move in the same transaction as a title/notes/tags edit
// rather than two separate commits - a bad folder_id must reject the whole
// patch, not land the other fields first and fail only on the move.
func (s *documentStore) moveDocumentsTx(tx *sql.Tx, now time.Time, ids []string, folderID *string) error {
	if folderID != nil {
		ok, err := rowExists(tx, `SELECT 1 FROM document_folders WHERE id = ?`, *folderID)
		if err != nil {
			return fmt.Errorf("move documents: check folder: %w", err)
		}
		if !ok {
			return errFolderNotFound
		}
	}

	for _, id := range ids {
		res, err := tx.Exec(`UPDATE documents SET folder_id = ?, updated_at = ? WHERE id = ?`, nullableString(folderID), now.Unix(), id)
		if err != nil {
			return fmt.Errorf("move documents: update %s: %w", id, err)
		}
		if err := checkRowsAffected(res, errDocumentNotFound); err != nil {
			return err
		}
		if err := rebuildMetaChunkTx(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// MoveDocuments assigns folderID (nil for root) to every listed document,
// all in one transaction, and rebuilds each moved document's meta chunk so
// its searchable folder path stays current. An unknown document id fails
// the whole call with errDocumentNotFound - a partial bulk move that
// silently skips ids it doesn't recognize would hide a caller's bug.
func (s *documentStore) MoveDocuments(ids []string, folderID *string) error {
	return s.RunTx(lockDocumentsMove, func(tx *sql.Tx, now time.Time) error {
		return s.moveDocumentsTx(tx, now, ids, folderID)
	})
}

// PatchDocument applies patchDocumentHandler's whole PATCH body in ONE
// transaction: title/notes/tags (updateMetaTx), when moveFolder is true
// folder_id (moveDocumentsTx for the single id), and, when sortIndex is
// non-nil, sort_index (plan §2 - a note's own promotion into a manual at a
// given position, patchNoteHandler's "folder_id AND sort_index together" PATCH,
// plus general enough that a plain document could be repositioned the same
// way later). A bad folder_id therefore rejects the whole request - it can
// never leave title/notes/tags/sort_index committed on their own.
// Document-not-found is checked before any write regardless of which
// fields are present, so it always takes precedence over a bad folder_id.
// The meta chunk is rebuilt once: by moveDocumentsTx when a move happened
// (it always rebuilds the ids it touches), or explicitly here otherwise.
// sort_index never feeds the meta chunk (it isn't searchable text), so a
// sort_index-only patch needs no rebuild of its own.
func (s *documentStore) PatchDocument(id string, title, notes *string, tags []string, folderID *string, moveFolder bool, sortIndex *int) (document, error) {
	var doc document
	err := s.RunTx(lockDocumentsPatch, func(tx *sql.Tx, now time.Time) error {
		metaChanged := title != nil || notes != nil || tags != nil

		if metaChanged {
			if err := updateMetaTx(tx, now, id, title, notes, tags); err != nil {
				return err
			}
		} else if !moveFolder && sortIndex == nil {
			// Nothing else below performs its own existence check in this
			// combination (no move, no sort_index) - this is the only place
			// that would otherwise happen, e.g. a PATCH body that only carried
			// fields this handler doesn't recognise.
			ok, err := rowExists(tx, `SELECT 1 FROM documents WHERE id = ?`, id)
			if err != nil {
				return fmt.Errorf("patch document: check document: %w", err)
			}
			if !ok {
				return errDocumentNotFound
			}
		}

		if moveFolder {
			if err := s.moveDocumentsTx(tx, now, []string{id}, folderID); err != nil {
				return err
			}
		} else if metaChanged {
			if err := rebuildMetaChunkTx(tx, id); err != nil {
				return err
			}
		}

		if sortIndex != nil {
			res, err := tx.Exec(`UPDATE documents SET sort_index = ?, updated_at = ? WHERE id = ?`, *sortIndex, now.Unix(), id)
			if err != nil {
				return fmt.Errorf("patch document: sort index: %w", err)
			}
			if err := checkRowsAffected(res, errDocumentNotFound); err != nil {
				return err
			}
		}

		var err error
		doc, err = scanDocument(tx.QueryRow(`SELECT `+documentColumns+` FROM documents WHERE id = ?`, id))
		if err != nil {
			return fmt.Errorf("patch document: read back: %w", err)
		}
		if err := s.attachTags(tx, &doc); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return document{}, err
	}
	return doc, nil
}

// ── embeddings ───────────────────────────────────────────────────────────

// chunksMissingEmbeddingWhere is the "no usable document_chunk_embeddings row
// for this chunk yet" condition shared by PendingEmbedChunks and
// EmbeddingCounts - kept as one string, with placeholders for the model and
// the dimensions in that order, so the two queries can never quietly drift
// apart about what counts as pending. The same reasoning as documentColumns
// for scanDocument.
//
// Usable means matching on BOTH model and dims, not the model alone. A
// vector's length matters as much as which model produced it: SearchVector
// skips any row whose dims differ from the query vector's, so a row left at
// an old length after the operator raised assistant.embedding_dimensions is
// dead weight. Judging staleness on the model alone would leave that row
// counting as embedded, and semantic search would go on reporting hybrid mode
// while matching nothing at all, with a pending count of zero and no way for
// the automatic pass or a backfill to ever put it right.
const chunksMissingEmbeddingWhere = `NOT EXISTS (
	SELECT 1 FROM document_chunk_embeddings e WHERE e.chunk_id = c.id AND e.model = ? AND e.dims = ?
)`

// PendingEmbedChunks returns up to limit chunks that still need an
// embedding under model, oldest document first and then by seq within a
// document - the same tie-break NextPending itself uses. "Still need one"
// means no document_chunk_embeddings row exists for that chunk at this model
// AND this vector length; a row under a different model, or at a different
// length, doesn't count. That is what makes a change to
// assistant.embedding_model or assistant.embedding_dimensions self-correcting
// rather than something the operator has to clean up by hand (see the schema
// comment on document_chunk_embeddings, and chunksMissingEmbeddingWhere's own
// on why the length has to be part of it). enrichedOnly restricts the scan to documents
// with enrich=1 - the automatic embed pass only ever touches documents that
// already consented to leaving the boat for OCR/enrichment; an explicit
// backfill call passes enrichedOnly=false, and making that call at all is
// itself the consent, the same way ADR 0106 already treats an explicit
// Reindex. A chunk whose text is empty or whitespace-only is skipped
// outright - there is nothing to embed, and paying OpenRouter for a blank
// string is waste. limit<=0 returns no rows.
func (s *documentStore) PendingEmbedChunks(model string, dims, limit int, enrichedOnly bool) ([]documentChunk, error) {
	defer lockDocumentsPendingEmbedChunks.held(&s.mu).release()

	if limit <= 0 {
		return nil, nil
	}

	query := `
		SELECT c.id, c.document_id, c.seq, c.source, c.page_start, c.page_end, c.heading, c.text
		FROM document_chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE ` + chunksMissingEmbeddingWhere
	args := []any{model, dims}
	if enrichedOnly {
		query += ` AND d.enrich = 1`
	}
	query += ` ORDER BY d.created_at ASC, d.id ASC, c.seq ASC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("pending embed chunks: %w", err)
	}
	defer rows.Close()

	var out []documentChunk
	for rows.Next() {
		var ch documentChunk
		if err := rows.Scan(&ch.ID, &ch.DocumentID, &ch.Seq, &ch.Source, &ch.PageStart, &ch.PageEnd, &ch.Heading, &ch.Text); err != nil {
			return nil, fmt.Errorf("pending embed chunks: scan: %w", err)
		}
		if strings.TrimSpace(ch.Text) == "" {
			continue
		}
		out = append(out, ch)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// sqliteForeignKeyConstraintCode is SQLITE_CONSTRAINT_FOREIGNKEY, duplicated
// here as a bare constant (rather than importing modernc.org/sqlite/lib for
// one number) so isForeignKeyConstraintErr can tell a foreign key violation
// apart from any other write failure.
const sqliteForeignKeyConstraintCode = 787

// isForeignKeyConstraintErr reports whether err is modernc/sqlite's foreign
// key violation - SetChunkEmbeddings' only way to tell "this chunk_id
// doesn't exist" apart from any other INSERT failure, since chunk_id's own
// existence is enforced by the foreign key rather than a separate check
// before the write (a second query would just be a slower way to learn the
// same thing the write is about to tell us anyway).
func isForeignKeyConstraintErr(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqliteForeignKeyConstraintCode
}

// chunkEmbeddingsBatchSize bounds how many chunk vectors SetChunkEmbeddings
// commits per transaction. Six stores share one SQLite file under BEGIN
// IMMEDIATE (openSQLite), so a long transaction here would hold the
// write lock against the alarm log, the push queue and the sighting log too.
// Splitting is safe: ON CONFLICT(chunk_id) DO UPDATE makes each row's write
// independent and idempotent, so a committed batch is a valid partial result
// and a caller that retries the whole call just rewrites those rows. A var,
// not a const, so tests can shrink it to force a split.
var chunkEmbeddingsBatchSize = 200

// SetChunkEmbeddings writes vectors (chunk id -> raw embedding, as returned
// by the embeddings call - not yet normalised) as model/dims rows, in
// batches of at most chunkEmbeddingsBatchSize committed one transaction at a
// time (see that var's own doc comment for why). Chunk ids are sorted first
// so which ids land in which batch is deterministic rather than following
// Go's randomised map iteration order. Every vector's length is checked
// against dims before any write - rejected outright, not silently skipped,
// so a caller can't end up with a partially-embedded batch and no
// indication which entries didn't take. ON CONFLICT(chunk_id) DO UPDATE
// means re-embedding a chunk (a changed model, or PendingEmbedChunks
// handing the same chunk back after an earlier partial failure) replaces
// the old vector in place rather than erroring on the existing row -
// document_chunk_embeddings' PRIMARY KEY is chunk_id alone, by design (see
// the table's schema comment). A chunk_id that doesn't exist trips the
// foreign key; isForeignKeyConstraintErr turns that into a message naming
// the id rather than surfacing modernc/sqlite's bare "FOREIGN KEY
// constraint failed".
func (s *documentStore) SetChunkEmbeddings(model string, dims int, vectors map[int64][]float32) error {
	h := lockDocumentsSetChunkEmbeddings.held(&s.mu)
	defer h.release()

	ids := make([]int64, 0, len(vectors))
	for id := range vectors {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	units := make(map[int64][]float32, len(ids))
	for _, chunkID := range ids {
		vec := vectors[chunkID]
		if len(vec) != dims {
			return fmt.Errorf("set chunk embeddings: chunk %d: vector has %d dimensions, want %d", chunkID, len(vec), dims)
		}
		unit, err := normaliseEmbedding(vec)
		if err != nil {
			return fmt.Errorf("set chunk embeddings: chunk %d: %w", chunkID, err)
		}
		units[chunkID] = unit
	}

	for start := 0; start < len(ids); start += chunkEmbeddingsBatchSize {
		end := start + chunkEmbeddingsBatchSize
		if end > len(ids) {
			end = len(ids)
		}
		if err := s.setChunkEmbeddingsBatchTx(h, model, dims, units, ids[start:end]); err != nil {
			return err
		}
	}
	return nil
}

// setChunkEmbeddingsBatchTx commits one batch of SetChunkEmbeddings'
// already-validated, normalised vectors in its own transaction. Callers
// already hold s.mu, hence runTxLocked; each batch is stamped with its own
// transaction's now.
func (s *documentStore) setChunkEmbeddingsBatchTx(h *heldLock, model string, dims int, units map[int64][]float32, ids []int64) error {
	return s.runTxLocked(h, func(tx *sql.Tx, now time.Time) error {
		for _, chunkID := range ids {
			if _, err := tx.Exec(
				`INSERT INTO document_chunk_embeddings (chunk_id, model, dims, vector, created_at) VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT(chunk_id) DO UPDATE SET model = excluded.model, dims = excluded.dims, vector = excluded.vector, created_at = excluded.created_at`,
				chunkID, model, dims, encodeEmbedding(units[chunkID]), now.Unix(),
			); err != nil {
				if isForeignKeyConstraintErr(err) {
					return fmt.Errorf("set chunk embeddings: chunk %d does not exist: %w", chunkID, err)
				}
				return fmt.Errorf("set chunk embeddings: chunk %d: %w", chunkID, err)
			}
		}
		return nil
	})
}

// EmbeddingCounts reports how much of the chunk library is embedded under
// model, and how much backfill work is left - the settings page's "N of M
// chunks embedded, ~X characters to go" readout (a later phase).
// ChunksPending/CharsPending use exactly chunksMissingEmbeddingWhere plus
// PendingEmbedChunks' own blank-text skip, so this summary can never disagree
// with what a backfill pass would actually process. Unlike PendingEmbedChunks
// there is no enrichedOnly split here: this is a whole-library summary, not
// the automatic pass's own narrower queue.
func (s *documentStore) EmbeddingCounts(model string, dims int) (documentEmbeddingCounts, error) {
	defer lockDocumentsEmbeddingCounts.held(&s.mu).release()

	var counts documentEmbeddingCounts
	if err := s.db.QueryRow(`SELECT count(*) FROM document_chunks`).Scan(&counts.ChunksTotal); err != nil {
		return documentEmbeddingCounts{}, fmt.Errorf("embedding counts: total: %w", err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM document_chunk_embeddings WHERE model = ? AND dims = ?`, model, dims).Scan(&counts.ChunksEmbedded); err != nil {
		return documentEmbeddingCounts{}, fmt.Errorf("embedding counts: embedded: %w", err)
	}
	// Stale is every vector that exists but cannot be searched at the current
	// setting: the wrong model, or the right model at the wrong length.
	if err := s.db.QueryRow(`SELECT count(*) FROM document_chunk_embeddings WHERE model != ? OR dims != ?`, model, dims).Scan(&counts.ChunksStale); err != nil {
		return documentEmbeddingCounts{}, fmt.Errorf("embedding counts: stale: %w", err)
	}

	rows, err := s.db.Query(`
		SELECT c.text, d.enrich FROM document_chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE `+chunksMissingEmbeddingWhere, model, dims)
	if err != nil {
		return documentEmbeddingCounts{}, fmt.Errorf("embedding counts: pending: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		var enrich bool
		if err := rows.Scan(&text, &enrich); err != nil {
			return documentEmbeddingCounts{}, fmt.Errorf("embedding counts: pending: scan: %w", err)
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		counts.ChunksPending++
		counts.CharsPending += utf8.RuneCountInString(text)
		if enrich {
			// The same enrich=1 restriction PendingEmbedChunks applies for
			// the automatic pass, so the two agree on what that queue holds.
			counts.ChunksPendingAuto++
		}
	}
	if err := rows.Err(); err != nil {
		return documentEmbeddingCounts{}, fmt.Errorf("embedding counts: pending: %w", err)
	}

	return counts, nil
}

// truncateSnippet returns the first n runes of text - SearchVector's
// snippet is a plain excerpt of whichever chunk scored best, not an FTS
// snippet(); there's no matched term to mark with \x02/\x03 the way
// Search's is. Cutting on []rune rather than raw bytes keeps a multi-byte
// UTF-8 character from being split mid-sequence.
func truncateSnippet(text string, n int) string {
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	return string(r[:n])
}

// SearchVector is Search's semantic counterpart: given a raw (not yet
// normalised) query embedding, it scores every chunk embedded under model
// by cosine similarity and returns the top limit documents, best chunk per
// document, highest score first - the same per-document collapsing rule
// Search itself applies. queryVec is normalised here the same way a stored
// vector is normalised on write (SetChunkEmbeddings), so dotProduct's
// unit-vector assumption holds on both sides; a zero or non-finite query
// vector is therefore a fail-fast error here too, not a silently-empty
// result. limit<=0 returns no rows, matching Search.
//
// The folder/tag filtering matches Search's own branches exactly - the same
// documentsRootFolderSentinel handling, the same recursive-subtree
// resolution, the same errFolderNotFound - so a caller offering both a
// keyword and a semantic search sees identical folder/tag scoping either
// way.
//
// This has to be a full scan of document_chunk_embeddings for model: cosine
// similarity has no index to narrow it, every candidate has to be scored.
// But only the current row's vector is ever decoded at a time, and the
// result container never holds more than limit rows at once - the whole
// point, since an armv7 box with a large library must not allocate the
// entire index into memory just to answer one query. A row whose stored
// dims don't match len(queryVec) is silently skipped, not an error: that is
// a chunk embedded before the operator changed
// assistant.embedding_dimensions, and the backfill triggered by that change
// is what corrects it - not this call. A row whose vector BLOB fails to
// decode is a different matter entirely, corruption rather than a stale
// setting, and is returned as an error rather than skipped.
func (s *documentStore) SearchVector(queryVec []float32, model string, folderID *string, recursive bool, tag string, limit int) ([]documentSearchResult, error) {
	defer lockDocumentsSearchVector.held(&s.mu).release()

	if limit <= 0 {
		return nil, nil
	}

	unitQuery, err := normaliseEmbedding(queryVec)
	if err != nil {
		return nil, fmt.Errorf("search vector: query embedding: %w", err)
	}

	sqlQuery := `
		SELECT c.id, e.vector, e.dims, d.id, d.filename, d.title, d.status, d.folder_id, d.mime, c.page_start, c.heading, c.text
		FROM document_chunk_embeddings e
		JOIN document_chunks c ON c.id = e.chunk_id
		JOIN documents d ON d.id = c.document_id
		WHERE e.model = ?`
	args := []any{model}

	if folderID != nil {
		if *folderID == documentsRootFolderSentinel {
			// See Search's identical branch and the sentinel's own doc
			// comment: non-recursive root means "no folder at all";
			// recursive root means "no filter", since root's subtree is
			// every folder there is.
			if !recursive {
				sqlQuery += ` AND d.folder_id IS NULL`
			}
		} else if recursive {
			ids, err := folderSubtreeIDs(s.db, *folderID)
			if err != nil {
				return nil, err
			}
			placeholders := make([]string, len(ids))
			for i, fid := range ids {
				placeholders[i] = "?"
				args = append(args, fid)
			}
			sqlQuery += ` AND d.folder_id IN (` + strings.Join(placeholders, ",") + `)`
		} else {
			ok, err := rowExists(s.db, `SELECT 1 FROM document_folders WHERE id = ?`, *folderID)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, errFolderNotFound
			}
			sqlQuery += ` AND d.folder_id = ?`
			args = append(args, *folderID)
		}
	}
	if tag != "" {
		sqlQuery += ` AND EXISTS (SELECT 1 FROM document_tags t WHERE t.document_id = d.id AND t.tag = ?)`
		args = append(args, tag)
	}

	rows, err := s.db.Query(sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("search vector: %w", err)
	}
	defer rows.Close()

	// best is the bounded container: it never holds more than limit entries
	// once an iteration finishes, so memory is bounded by limit rather than
	// by how many chunks (or documents) exist. Every new row either updates
	// its own document's existing entry (only if it scores higher - a
	// document's best score only ever climbs as more of its chunks are
	// seen), fills a still-open slot, or - once the container is full -
	// evicts the current lowest-scoring entry if it scores higher, else is
	// simply dropped.
	best := map[string]documentSearchResult{}
	for rows.Next() {
		var chunkID int64
		var vecBlob []byte
		var dims int
		var docID, filename, title, status, mime, text string
		var rowFolderID sql.NullString
		var pageStart int
		var heading string
		if err := rows.Scan(&chunkID, &vecBlob, &dims, &docID, &filename, &title, &status, &rowFolderID, &mime, &pageStart, &heading, &text); err != nil {
			return nil, fmt.Errorf("search vector: scan: %w", err)
		}
		if dims != len(unitQuery) {
			continue
		}
		vec, err := decodeEmbedding(vecBlob)
		if err != nil {
			return nil, fmt.Errorf("search vector: decode chunk %d: %w", chunkID, err)
		}
		// The dims check above compares the column, which is only what the
		// write claimed. A blob that decodes cleanly but holds a different
		// number of floats than its own row says is corruption, the same as
		// one that doesn't decode at all - and it would otherwise reach
		// dotProduct, which indexes the stored vector by the query's length
		// and panics mid-search on a short one.
		if len(vec) != dims {
			return nil, fmt.Errorf("search vector: chunk %d: vector holds %d dimensions, row says %d", chunkID, len(vec), dims)
		}
		score := float64(dotProduct(unitQuery, vec))

		if existing, ok := best[docID]; ok {
			if score <= existing.Score {
				continue
			}
		} else if len(best) >= limit {
			minID, minScore := "", 0.0
			first := true
			for id, r := range best {
				if first || r.Score < minScore {
					minID, minScore = id, r.Score
					first = false
				}
			}
			if score <= minScore {
				continue
			}
			delete(best, minID)
		}

		result := documentSearchResult{
			DocumentID: docID,
			Filename:   filename,
			Title:      title,
			Status:     status,
			Mime:       mime,
			PageStart:  pageStart,
			Heading:    heading,
			Snippet:    truncateSnippet(text, 200),
			Score:      score,
		}
		if rowFolderID.Valid {
			v := rowFolderID.String
			result.FolderID = &v
		}
		best[docID] = result
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search vector: %w", err)
	}

	out := make([]documentSearchResult, 0, len(best))
	for _, r := range best {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].DocumentID < out[j].DocumentID
	})
	return out, nil
}

// ── folders ──────────────────────────────────────────────────────────────

// CreateFolder validates name, checks parentID exists (when given) and that
// no sibling already has the same name case-insensitively, then inserts the
// new folder.
func (s *documentStore) CreateFolder(name string, parentID *string) (documentFolder, error) {
	h := lockDocumentsCreateFolder.held(&s.mu)
	defer h.release()

	trimmed, err := validateFolderName(name)
	if err != nil {
		return documentFolder{}, err
	}

	var folder documentFolder
	err = s.runTxLocked(h, func(tx *sql.Tx, now time.Time) error {
		if parentID != nil {
			ok, err := rowExists(tx, `SELECT 1 FROM document_folders WHERE id = ?`, *parentID)
			if err != nil {
				return fmt.Errorf("create folder: check parent: %w", err)
			}
			if !ok {
				return errFolderNotFound
			}
		}

		taken, err := folderNameTaken(tx, parentID, trimmed, "")
		if err != nil {
			return fmt.Errorf("create folder: check name: %w", err)
		}
		if taken {
			return errFolderNameTaken
		}

		folder = documentFolder{ID: uuid.NewString(), ParentID: parentID, Name: trimmed, CreatedAt: now, UpdatedAt: now}
		if _, err := tx.Exec(
			`INSERT INTO document_folders (id, parent_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			folder.ID, nullableString(parentID), folder.Name, now.Unix(), now.Unix(),
		); err != nil {
			return fmt.Errorf("create folder: insert: %w", err)
		}

		return nil
	})
	if err != nil {
		return documentFolder{}, err
	}
	return folder, nil
}

// FindOrCreateRootFolder returns the root folder called name, matched the way
// CreateFolder matches siblings (case-insensitively), or makes it. The find and
// the insert share one lock and transaction, so two callers cannot both make it.
func (s *documentStore) FindOrCreateRootFolder(name string) (documentFolder, error) {
	h := lockDocumentsFindOrCreateRootFolder.held(&s.mu)
	defer h.release()

	trimmed, err := validateFolderName(name)
	if err != nil {
		return documentFolder{}, err
	}
	var folder documentFolder
	err = s.runTxLocked(h, func(tx *sql.Tx, now time.Time) error {
		var created, updated int64
		row := tx.QueryRow(
			`SELECT id, name, created_at, updated_at FROM document_folders WHERE `+folderSiblingMatch+` LIMIT 1`,
			"", trimmed)
		switch err := row.Scan(&folder.ID, &folder.Name, &created, &updated); {
		case err == nil:
			folder.CreatedAt, folder.UpdatedAt = time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("find root folder: %w", err)
		}
		folder = documentFolder{ID: uuid.NewString(), Name: trimmed, CreatedAt: now, UpdatedAt: now}
		if _, err := tx.Exec(
			`INSERT INTO document_folders (id, parent_id, name, created_at, updated_at) VALUES (?, NULL, ?, ?, ?)`,
			folder.ID, folder.Name, now.Unix(), now.Unix(),
		); err != nil {
			return fmt.Errorf("create root folder: insert: %w", err)
		}
		return nil
	})
	if err != nil {
		return documentFolder{}, err
	}
	return folder, nil
}

// PatchFolder applies patchDocumentFolderHandler's whole PATCH body in ONE
// transaction, mirroring PatchDocument: a rename (name non-nil) and/or a
// move (moveParent true, parentID the new parent or nil for root) commit
// together. Before this method existed, the handler called RenameFolder and
// MoveFolder as two separate transactions, so a rejected move (a cycle, a
// name collision, or a missing parent) could return 409/404 with the rename
// already committed. name is validated and, when moveParent is set, a
// self-parent is rejected before the transaction opens (matching
// RenameFolder/MoveFolder's own prior behaviour); everything that needs the
// row's current state - existence, the name-collision check under the
// eventual parent, the cycle check - runs inside it, so any failure leaves
// neither field changed. The meta chunk of every document in id's subtree
// is rebuilt exactly once, since either a new name or a new parent changes
// the folder-path text they all carry.
func (s *documentStore) PatchFolder(id string, name *string, parentID *string, moveParent bool) error {
	h := lockDocumentsPatchFolder.held(&s.mu)
	defer h.release()

	var trimmedName string
	if name != nil {
		var err error
		trimmedName, err = validateFolderName(*name)
		if err != nil {
			return err
		}
	}

	if moveParent && parentID != nil && *parentID == id {
		return errFolderCycle
	}

	return s.runTxLocked(h, func(tx *sql.Tx, now time.Time) error {
		var currentName string
		var currentParent sql.NullString
		if err := tx.QueryRow(`SELECT name, parent_id FROM document_folders WHERE id = ?`, id).Scan(&currentName, &currentParent); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errFolderNotFound
			}
			return fmt.Errorf("patch folder: read: %w", err)
		}

		if name == nil && !moveParent {
			return nil
		}

		newName := currentName
		if name != nil {
			newName = trimmedName
		}

		targetParent := parentID
		if !moveParent {
			targetParent = nil
			if currentParent.Valid {
				v := currentParent.String
				targetParent = &v
			}
		}

		if moveParent && targetParent != nil {
			ok, err := rowExists(tx, `SELECT 1 FROM document_folders WHERE id = ?`, *targetParent)
			if err != nil {
				return fmt.Errorf("patch folder: check parent: %w", err)
			}
			if !ok {
				return errFolderNotFound
			}

			cyclic, err := rowExists(tx, `
				WITH RECURSIVE anc(fid) AS (
					SELECT parent_id FROM document_folders WHERE id = ?
					UNION ALL
					SELECT f.parent_id FROM document_folders f JOIN anc ON f.id = anc.fid WHERE f.parent_id IS NOT NULL
				)
				SELECT 1 FROM anc WHERE fid = ? LIMIT 1`, *targetParent, id)
			if err != nil {
				return fmt.Errorf("patch folder: check cycle: %w", err)
			}
			if cyclic {
				return errFolderCycle
			}
		}

		taken, err := folderNameTaken(tx, targetParent, newName, id)
		if err != nil {
			return fmt.Errorf("patch folder: check name: %w", err)
		}
		if taken {
			return errFolderNameTaken
		}

		if _, err := tx.Exec(`UPDATE document_folders SET name = ?, parent_id = ?, updated_at = ? WHERE id = ?`,
			newName, nullableString(targetParent), now.Unix(), id); err != nil {
			return fmt.Errorf("patch folder: update: %w", err)
		}

		if err := s.rebuildMetaChunksUnderFolderTx(tx, id); err != nil {
			return err
		}

		return nil
	})
}

// RenameFolder is a thin wrapper over PatchFolder for callers that only
// ever rename (documents_store_test.go exercises it directly).
func (s *documentStore) RenameFolder(id, name string) error {
	return s.PatchFolder(id, &name, nil, false)
}

// MoveFolder is a thin wrapper over PatchFolder for callers that only ever
// reparent (documents_store_test.go exercises it directly).
func (s *documentStore) MoveFolder(id string, parentID *string) error {
	return s.PatchFolder(id, nil, parentID, true)
}

// DeleteFolder removes an empty folder. errFolderNotEmpty if it still has
// subfolders or documents - there is no recursive delete, by design (ADR
// 0106): an operator emptying a folder is a deliberate, visible act, not a
// side effect of deleting its parent.
func (s *documentStore) DeleteFolder(id string) error {
	return s.RunTx(lockDocumentsDeleteFolder, func(tx *sql.Tx, now time.Time) error {
		ok, err := rowExists(tx, `SELECT 1 FROM document_folders WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("delete folder: check exists: %w", err)
		}
		if !ok {
			return errFolderNotFound
		}

		hasSub, err := rowExists(tx, `SELECT 1 FROM document_folders WHERE parent_id = ? LIMIT 1`, id)
		if err != nil {
			return fmt.Errorf("delete folder: check subfolders: %w", err)
		}
		hasDocs, err := rowExists(tx, `SELECT 1 FROM documents WHERE folder_id = ? LIMIT 1`, id)
		if err != nil {
			return fmt.Errorf("delete folder: check documents: %w", err)
		}
		if hasSub || hasDocs {
			return errFolderNotEmpty
		}

		if _, err := tx.Exec(`DELETE FROM document_folders WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete folder: %w", err)
		}
		return nil
	})
}

// ListFolder returns parentID's immediate subfolders and the documents
// filed directly in it (neither recursive), each ordered case-
// insensitively by name. parentID nil means root (folder_id/parent_id
// NULL) - unlike List's folderID, which nil instead treats as "no filter at
// all"; see queryDocuments' doc comment for why these differ.
// errFolderNotFound if parentID is non-nil and does not exist.
func (s *documentStore) ListFolder(parentID *string) ([]documentFolder, []document, error) {
	defer lockDocumentsListFolder.held(&s.mu).release()

	var parentKey string
	if parentID != nil {
		ok, err := rowExists(s.db, `SELECT 1 FROM document_folders WHERE id = ?`, *parentID)
		if err != nil {
			return nil, nil, fmt.Errorf("list folder: check parent: %w", err)
		}
		if !ok {
			return nil, nil, errFolderNotFound
		}
		parentKey = *parentID
	}

	// ORDER BY sort_index first, name second (plan §2): sort_index is 0 on
	// every row until an operator actually reorders a manual's tree
	// (ReorderManualChildren, manuals_store.go), so this is purely additive -
	// a library that predates the manuals feature, where every sibling ties
	// at 0, still lists exactly as it always did, alphabetically
	// (TestDocumentStore_ListFolderOrdersByNameWhenEverySortIndexIsZero).
	folderRows, err := s.db.Query(
		`SELECT id, parent_id, name, created_at, updated_at FROM document_folders WHERE COALESCE(parent_id,'') = ? ORDER BY sort_index, lower(name)`,
		parentKey,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("list folder: subfolders: %w", err)
	}
	var folders []documentFolder
	for folderRows.Next() {
		var f documentFolder
		var pid sql.NullString
		var created, updated int64
		if err := folderRows.Scan(&f.ID, &pid, &f.Name, &created, &updated); err != nil {
			folderRows.Close()
			return nil, nil, fmt.Errorf("list folder: scan subfolder: %w", err)
		}
		if pid.Valid {
			v := pid.String
			f.ParentID = &v
		}
		f.CreatedAt = time.Unix(created, 0).UTC()
		f.UpdatedAt = time.Unix(updated, 0).UTC()
		folders = append(folders, f)
	}
	scanErr := folderRows.Err()
	folderRows.Close()
	if scanErr != nil {
		return nil, nil, fmt.Errorf("list folder: %w", scanErr)
	}

	// Same sort_index-then-name ordering as the subfolder query above - a
	// manual's children are a mix of subfolders and directly-filed documents
	// (a photographed data plate is a legitimate section, plan §2), and both
	// halves of ListFolder's result have to agree on what "position 3" means.
	docRows, err := s.db.Query(`SELECT `+documentColumns+` FROM documents WHERE COALESCE(folder_id,'') = ? ORDER BY sort_index, lower(filename)`, parentKey)
	if err != nil {
		return nil, nil, fmt.Errorf("list folder: documents: %w", err)
	}
	var docs []document
	for docRows.Next() {
		doc, err := scanDocument(docRows)
		if err != nil {
			docRows.Close()
			return nil, nil, fmt.Errorf("list folder: scan document: %w", err)
		}
		docs = append(docs, doc)
	}
	scanErr = docRows.Err()
	docRows.Close()
	if scanErr != nil {
		return nil, nil, fmt.Errorf("list folder: %w", scanErr)
	}

	for i := range docs {
		if err := s.attachTags(s.db, &docs[i]); err != nil {
			return nil, nil, err
		}
	}

	return folders, docs, nil
}

// documentFolderTreeNode is one folder in the whole-library tree the
// Documents page's folder pane draws: enough to render the hierarchy, tell
// manuals from plain folders, and show a count, without a request per level.
type documentFolderTreeNode struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	ParentID      *string `json:"parent_id"`
	IsManual      bool    `json:"is_manual"`
	DocumentCount int     `json:"document_count"`
	// SubtreeDocumentCount is DocumentCount plus every document in the
	// folder's descendants. The pane shows it for a manual, which it draws
	// as a leaf.
	SubtreeDocumentCount int `json:"subtree_document_count"`
}

// FolderTree returns every folder, flat, in sibling order (sort_index then
// name), with the number of documents filed directly in each.
func (s *documentStore) FolderTree() ([]documentFolderTreeNode, error) {
	defer lockDocumentsFolderTree.held(&s.mu).release()

	rows, err := s.db.Query(`SELECT f.id, f.parent_id, f.name, f.role = 'manual',
		(SELECT COUNT(*) FROM documents d WHERE d.folder_id = f.id)
		FROM document_folders f ORDER BY f.sort_index, lower(f.name)`)
	if err != nil {
		return nil, fmt.Errorf("folder tree: %w", err)
	}
	defer rows.Close()
	out := []documentFolderTreeNode{}
	for rows.Next() {
		var n documentFolderTreeNode
		var pid sql.NullString
		if err := rows.Scan(&n.ID, &pid, &n.Name, &n.IsManual, &n.DocumentCount); err != nil {
			return nil, fmt.Errorf("folder tree: scan: %w", err)
		}
		if pid.Valid {
			v := pid.String
			n.ParentID = &v
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("folder tree: %w", err)
	}
	parentOf := make(map[string]*string, len(out))
	for i := range out {
		out[i].SubtreeDocumentCount = out[i].DocumentCount
		parentOf[out[i].ID] = out[i].ParentID
	}
	byID := make(map[string]int, len(out))
	for i := range out {
		byID[out[i].ID] = i
	}
	for i := range out {
		// Add this folder's own count to every ancestor.
		for p := out[i].ParentID; p != nil; p = parentOf[*p] {
			out[byID[*p]].SubtreeDocumentCount += out[i].DocumentCount
		}
	}
	return out, nil
}

// FolderPath returns id's ancestor chain root-first, id last.
// errFolderNotFound if id does not exist.
func (s *documentStore) FolderPath(id string) ([]documentFolder, error) {
	defer lockDocumentsFolderPath.held(&s.mu).release()
	return folderPath(s.db, id)
}

// ResolveFolderPath resolves a "/"-separated path such as "Receipts/2026"
// (the search_documents tool's own folder argument, assistant_tools.go) to
// a folder id, walking down from the root and matching each segment's name
// case-insensitively - the same case-insensitive rule folderNameTaken
// already enforces on create/rename, so a path an operator would actually
// type always resolves regardless of how the folder's name was cased when
// it was made. Leading/trailing/doubled slashes and blank segments (e.g. a
// trailing "/") are skipped rather than rejected. errFolderNotFound if any
// segment along the way does not exist, or if path resolves to no segments
// at all (empty, or all-blank).
func (s *documentStore) ResolveFolderPath(path string) (string, error) {
	defer lockDocumentsResolveFolderPath.held(&s.mu).release()

	var parentKey string
	id := ""
	for _, segment := range strings.Split(path, "/") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		row := s.db.QueryRow(
			`SELECT id FROM document_folders WHERE COALESCE(parent_id,'') = ? AND lower(name) = lower(?)`,
			parentKey, segment)
		if err := row.Scan(&id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", errFolderNotFound
			}
			return "", fmt.Errorf("resolve folder path: %w", err)
		}
		parentKey = id
	}
	if id == "" {
		return "", errFolderNotFound
	}
	return id, nil
}

// TopLevelFolderNames returns the names of every folder directly under the
// root, alphabetically (the same order ListFolder's own subfolder query
// already returns them in) - shared by the document library's live
// system-prompt line (assistant_prompt.go) and the search_documents tool's
// "unknown folder" error (assistant_tools.go), so both name what's actually
// there from the one query rather than drifting apart.
//
// This used to be ListFolder(nil), which - besides the folder names this
// wants - also loads every root-filed document's whole row (markdown
// column included) plus a tag query per row, on every Mate question
// (collectAssistantPromptContext runs this on each call), the exact cost
// Count() above was added to avoid. A single query over document_folders,
// scoped the same way ListFolder's own subfolder query is, replaces it.
func (s *documentStore) TopLevelFolderNames() ([]string, error) {
	defer lockDocumentsTopLevelFolderNames.held(&s.mu).release()

	rows, err := s.db.Query(`SELECT name FROM document_folders WHERE COALESCE(parent_id,'') = '' ORDER BY lower(name)`)
	if err != nil {
		return nil, fmt.Errorf("top-level folder names: %w", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("top-level folder names: scan: %w", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("top-level folder names: %w", err)
	}
	return names, nil
}

// ── boot sweep ───────────────────────────────────────────────────────────

// allSHAs returns every document's sha256, for sweepDocumentsDir to compare
// against what's actually on disk.
func (s *documentStore) allSHAs() (map[string]bool, error) {
	defer lockDocumentsAllSHAs.held(&s.mu).release()

	rows, err := s.db.Query(`SELECT sha256 FROM documents`)
	if err != nil {
		return nil, fmt.Errorf("list sha256 hashes: %w", err)
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var sha string
		if err := rows.Scan(&sha); err != nil {
			return nil, fmt.Errorf("scan sha256: %w", err)
		}
		out[sha] = true
	}
	return out, rows.Err()
}

// sweepDocumentsDir runs once at boot (main.go): it deletes abandoned
// upload-*.tmp files (a crash mid-upload, before the sha256 rename), and
// separately reports - by logging, never deleting - any file on disk with
// no matching document row and any document row whose file is missing.
// Both mismatches are left alone rather than "fixed": AGENTS.md's fallback
// policy is to surface a data/source problem explicitly, and guessing
// which side (disk or database) is wrong would risk destroying real
// evidence of an operator's own out-of-band mistake. Counts are returned,
// not just logged, so this is directly assertable in tests.
func sweepDocumentsDir(dir string, store *documentStore) (documentSweepResult, error) {
	var result documentSweepResult

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return result, nil
		}
		return result, fmt.Errorf("sweep documents dir: %w", err)
	}

	shas, err := store.allSHAs()
	if err != nil {
		return result, fmt.Errorf("sweep documents dir: %w", err)
	}

	onDisk := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "upload-") && strings.HasSuffix(name, ".tmp") {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return result, fmt.Errorf("sweep documents dir: remove %s: %w", name, err)
			}
			result.RemovedTemp++
			continue
		}
		onDisk[name] = true
		if !shas[name] {
			log.Printf("documents: orphan file %s has no matching document row", name)
			result.OrphanFiles++
		}
	}

	for sha := range shas {
		if !onDisk[sha] {
			log.Printf("documents: document row references missing file %s", sha)
			result.MissingFiles++
		}
	}

	return result, nil
}
