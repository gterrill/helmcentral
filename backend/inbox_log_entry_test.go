package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"os"
	"strings"
	"testing"
)

// Filing Inbox invoices onto a service log entry (ADR 0316).

func fileToLogEntry(t *testing.T, entryID string, ids ...string) (int, []map[string]any) {
	t.Helper()
	items := make([]map[string]string, len(ids))
	for i, id := range ids {
		items[i] = map[string]string{"id": id}
	}
	raw, _ := json.Marshal(map[string]any{"log_entry_id": entryID, "items": items})
	code, body := send(t, fileInboxToLogEntryHandler, http.MethodPost, string(raw))
	return code, resultsOf(body)
}

// uploadInvoicePDF puts a PDF in the Inbox; variant makes its bytes distinct.
func uploadInvoicePDF(t *testing.T, variant string) string {
	t.Helper()
	pdf, err := os.ReadFile(testdataPath("two_page.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	pdf = append(pdf, []byte("\n% variant "+variant+"\n")...)
	code, body := inboxUpload(t, pdf, "invoice-"+variant+".pdf", nil)
	if code != http.StatusCreated {
		t.Fatal(code, body)
	}
	return body["item"].(map[string]any)["id"].(string)
}

func uploadInboxGIF(t *testing.T) string {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	code, body := inboxUpload(t, buf.Bytes(), "anim.gif", nil)
	if code != http.StatusCreated {
		t.Fatal(code, body)
	}
	return body["item"].(map[string]any)["id"].(string)
}

func mustLogEntryOn(t *testing.T, w inboxWorld) (equipmentItem, maintenanceLogEntry) {
	t.Helper()
	pump, err := w.docs.CreateEquipment(equipmentItem{Name: "Bilge pump", Category: "general"})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := w.docs.CreateMaintenanceLogEntry(maintenanceLogEntryInput{EquipmentID: &pump.ID, PerformedAt: "2026-12-01", Kind: "maintenance"})
	if err != nil {
		t.Fatal(err)
	}
	return pump, entry
}

func TestInboxFileToLogEntryLinksAPDFAndLeavesTheInbox(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	id := uploadInvoicePDF(t, "a")
	it, _ := w.inbox.Get(id)

	code, results := fileToLogEntry(t, entry.ID, id)
	if code != 200 || len(results) != 1 || results[0]["ok"] != true || results[0]["document_id"] == "" {
		t.Fatal(code, results)
	}
	got, err := w.docs.GetMaintenanceLogEntry(entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PhotoIDs) != 0 || len(got.PDFs) != 1 || got.PDFs[0].ID != results[0]["document_id"] {
		t.Fatalf("photo ids %v, pdfs %v, result %v", got.PhotoIDs, got.PDFs, results[0])
	}
	if got.PDFs[0].Name != "invoice-a.pdf" {
		t.Errorf("pdf name %q", got.PDFs[0].Name)
	}
	if n, _ := w.inbox.Count(); n != 0 {
		t.Errorf("inbox count %d", n)
	}
	doc, err := w.docs.Get(got.PDFs[0].ID)
	if err != nil {
		t.Fatalf("the PDF should be in Documents: %v", err)
	}
	if doc.FolderID != nil {
		t.Errorf("filed in a folder: %v", *doc.FolderID)
	}
	if _, err := os.Stat(inboxFilePath(it.SHA256)); !os.IsNotExist(err) {
		t.Errorf("inbox file still there: %v", err)
	}
}

func TestInboxFileToLogEntryTakesPhotosAndSeveralPDFsOnOneEntry(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	a, b := uploadInvoicePDF(t, "page1"), uploadInvoicePDF(t, "page2")
	photo := uploadForFiling(t, 90, nil)

	code, results := fileToLogEntry(t, entry.ID, a, photo, b)
	if code != 200 || len(results) != 3 {
		t.Fatal(code, results)
	}
	for i, r := range results {
		if r["ok"] != true {
			t.Errorf("item %d: %v", i, r)
		}
	}
	got, _ := w.docs.GetMaintenanceLogEntry(entry.ID)
	if len(got.PhotoIDs) != 1 || len(got.PDFs) != 2 {
		t.Fatalf("photos %v pdfs %v", got.PhotoIDs, got.PDFs)
	}
	if got.PDFs[0].Name != "invoice-page1.pdf" || got.PDFs[1].Name != "invoice-page2.pdf" {
		t.Errorf("strip order: %v", got.PDFs)
	}
	if n, _ := w.inbox.Count(); n != 0 {
		t.Errorf("count %d", n)
	}
}

func TestInboxFileToLogEntryRefusesGIFByNameAndKeepsIt(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	g := uploadInboxGIF(t)
	pdf := uploadInvoicePDF(t, "ok")

	code, results := fileToLogEntry(t, entry.ID, g, pdf)
	if code != 200 || len(results) != 2 {
		t.Fatal(code, results)
	}
	msg, _ := results[0]["error"].(string)
	if results[0]["ok"] == true || msg != "only JPEG or PNG photos or a PDF can go on a log entry; this one is a GIF" {
		t.Errorf("gif: %v", results[0])
	}
	if results[1]["ok"] != true {
		t.Errorf("pdf: %v", results[1])
	}
	if _, err := w.inbox.Get(g); err != nil {
		t.Errorf("the GIF should stay: %v", err)
	}
	if n, _ := w.inbox.Count(); n != 1 {
		t.Errorf("count %d", n)
	}
}

func TestInboxLogEntryRefusalWording(t *testing.T) {
	dest := logEntryDestination(nil)
	for mime, want := range map[string]string{
		"image/gif":  "only JPEG or PNG photos or a PDF can go on a log entry; this one is a GIF",
		"image/webp": "only JPEG or PNG photos or a PDF can go on a log entry; this one is a WebP",
		"image/tiff": "only JPEG or PNG photos or a PDF can go on a log entry; this file isn't one",
	} {
		if err := dest.refuseItem(inboxItem{MIME: mime}); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", mime, err, want)
		}
	}
	for _, mime := range []string{"image/jpeg", "image/png", "application/pdf"} {
		if err := dest.refuseItem(inboxItem{MIME: mime}); err != nil {
			t.Errorf("%s: %v", mime, err)
		}
	}
}

func TestInboxFileToDeletedLogEntryRefusesEveryItemAndCopiesNothing(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	if err := w.docs.DeleteMaintenanceLogEntry(entry.ID); err != nil {
		t.Fatal(err)
	}
	ids := []string{uploadInvoicePDF(t, "gone"), uploadForFiling(t, 91, nil), uploadInboxGIF(t)}

	code, results := fileToLogEntry(t, entry.ID, ids...)
	if code != 200 || len(results) != 3 {
		t.Fatal(code, results)
	}
	for i, r := range results {
		if msg, _ := r["error"].(string); r["ok"] == true || msg != "that log entry no longer exists" {
			t.Errorf("item %d: %v", i, r)
		}
	}
	if docs, _ := w.docs.List(nil, false, "", 50, 0); len(docs) != 0 {
		t.Errorf("a document was made: %+v", docs)
	}
	if n, _ := w.inbox.Count(); n != 3 {
		t.Errorf("count %d", n)
	}
}

func TestInboxFileToLogEntryNeedsAnEntryAndRejectsOtherKeys(t *testing.T) {
	newInboxWorld(t)
	id := uploadInvoicePDF(t, "keys")
	items := `"items":[{"id":"` + id + `"}]`
	if code, _ := send(t, fileInboxToLogEntryHandler, http.MethodPost, `{`+items+`}`); code != 400 {
		t.Errorf("no log_entry_id: %d", code)
	}
	code, resp := send(t, fileInboxToLogEntryHandler, http.MethodPost, `{"equipment_id":"x",`+items+`}`)
	if code != 400 || resp["error"] != "invalid body" {
		t.Errorf("other target: %d %v", code, resp)
	}
}

// A PDF that was linked but failed to clear from the Inbox clears on a repeat,
// and the entry gets no second link.
func TestInboxRefilingALinkedPDFToALogEntryClearsItWithoutASecondLink(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	id := uploadInvoicePDF(t, "retry")

	prev := inboxRemoveItem
	inboxRemoveItem = func(*inboxStore, inboxItem) error { return os.ErrPermission }
	code, results := fileToLogEntry(t, entry.ID, id)
	inboxRemoveItem = prev
	if code != 200 || results[0]["ok"] != false || !strings.Contains(results[0]["error"].(string), "could not be cleared") {
		t.Fatal(code, results)
	}

	code, results = fileToLogEntry(t, entry.ID, id)
	if code != 200 || results[0]["ok"] != true || results[0]["document_id"] == "" {
		t.Fatalf("expected the item to clear, got %d %v", code, results)
	}
	got, _ := w.docs.GetMaintenanceLogEntry(entry.ID)
	if len(got.PDFs) != 1 {
		t.Errorf("pdfs %v", got.PDFs)
	}
	if _, err := w.inbox.Get(id); err == nil {
		t.Error("the item should be gone from the Inbox")
	}
}

// A PDF on a log entry is a file, not a photo, in the words for a clearing
// failure; equipment and jobs keep saying photo.
func TestInboxLogEntryClearFailureCallsAPDFAFileAndOthersAPhoto(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	id := uploadInvoicePDF(t, "wording")

	prev := inboxRemoveItem
	inboxRemoveItem = func(*inboxStore, inboxItem) error { return os.ErrPermission }
	defer func() { inboxRemoveItem = prev }()
	_, results := fileToLogEntry(t, entry.ID, id)
	if msg, _ := results[0]["error"].(string); !strings.HasPrefix(msg, "the file was added, but the item could not be cleared") {
		t.Errorf("first filing: %q", msg)
	}
	_, results = fileToLogEntry(t, entry.ID, id)
	if msg, _ := results[0]["error"].(string); !strings.HasPrefix(msg, "the file is already on a log entry, but") {
		t.Errorf("second filing: %q", msg)
	}

	if got := equipmentDestination(nil).itemNoun(); got != "photo" {
		t.Errorf("equipment noun %q", got)
	}
	if got := openJobDestination(nil).itemNoun(); got != "photo" {
		t.Errorf("job noun %q", got)
	}
}

// A link goes with its entry, so a PDF filed to an entry deleted since is refused
// and stays in the Inbox.
func TestInboxRefilingAPDFAfterTheEntryWasDeletedIsRefused(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	id := uploadInvoicePDF(t, "late")
	prev := inboxRemoveItem
	inboxRemoveItem = func(*inboxStore, inboxItem) error { return os.ErrPermission }
	fileToLogEntry(t, entry.ID, id)
	inboxRemoveItem = prev

	if err := w.docs.DeleteMaintenanceLogEntry(entry.ID); err != nil {
		t.Fatal(err)
	}
	_, results := fileToLogEntry(t, entry.ID, id)
	if results[0]["ok"] == true || results[0]["error"] != "that log entry no longer exists" {
		t.Errorf("%v", results[0])
	}
	if _, err := w.inbox.Get(id); err != nil {
		t.Errorf("the item should stay: %v", err)
	}
}

func TestInboxFileToLogEntryLeavesAnItemBeingBinned(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	id := uploadInvoicePDF(t, "busy")
	if _, err := w.inbox.Claim(id); err != nil {
		t.Fatal(err)
	}
	_, results := fileToLogEntry(t, entry.ID, id)
	if results[0]["ok"] == true || results[0]["error"] != errInboxBusy.Error() {
		t.Errorf("%v", results[0])
	}
	got, _ := w.docs.GetMaintenanceLogEntry(entry.ID)
	if len(got.PDFs) != 0 {
		t.Errorf("linked while busy: %v", got.PDFs)
	}
}

func TestMaintenanceLogPhotoIDBySHA(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	id := uploadInvoicePDF(t, "sha")
	it, _ := w.inbox.Get(id)
	if got, err := w.docs.MaintenanceLogPhotoIDBySHA(entry.ID, it.SHA256); err != nil || got != "" {
		t.Fatalf("before: %q %v", got, err)
	}
	_, results := fileToLogEntry(t, entry.ID, id)
	if got, err := w.docs.MaintenanceLogPhotoIDBySHA(entry.ID, it.SHA256); err != nil || got != results[0]["document_id"] {
		t.Fatalf("after: %q %v", got, err)
	}
}

// ── the entry shows PDFs apart from photos ───────────────────────────────

func TestLogEntryListsPDFsApartFromPhotos(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	pdf, photo := uploadInvoicePDF(t, "split"), uploadForFiling(t, 92, nil)
	fileToLogEntry(t, entry.ID, pdf, photo)

	got, _ := w.docs.GetMaintenanceLogEntry(entry.ID)
	if len(got.PhotoIDs) != 1 || len(got.PDFs) != 1 {
		t.Fatalf("photos %v pdfs %v", got.PhotoIDs, got.PDFs)
	}
	list, err := w.docs.ListMaintenanceLogEntries(maintenanceLogFilter{})
	if err != nil || len(list) != 1 || len(list[0].PhotoIDs) != 1 || len(list[0].PDFs) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	raw, _ := json.Marshal(got)
	if !strings.Contains(string(raw), `"pdfs":[{"id":"`) {
		t.Errorf("json: %s", raw)
	}
	empty, _ := w.docs.CreateMaintenanceLogEntry(maintenanceLogEntryInput{PerformedAt: "2026-12-02", Kind: "maintenance"})
	raw, _ = json.Marshal(empty)
	if !strings.Contains(string(raw), `"pdfs":[]`) {
		t.Errorf("an entry with none should say []: %s", raw)
	}
}

func TestLogEntryReadFailsOnALinkedFileThatIsNeitherPhotoNorPDF(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	doc, err := w.docs.Insert(document{SHA256: "sha-odd", Filename: "notes.txt", MIME: "text/plain"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.docs.db.Exec(`INSERT INTO maintenance_log_photos (log_entry_id, document_id, sort_index, created_at) VALUES (?, ?, 0, 0)`, entry.ID, doc.ID); err != nil {
		t.Fatal(err)
	}
	_, err = w.docs.GetMaintenanceLogEntry(entry.ID)
	if err == nil || !strings.Contains(err.Error(), entry.ID) || !strings.Contains(err.Error(), "text/plain") {
		t.Fatalf("want an error naming the entry and the MIME, got %v", err)
	}
	if _, err := w.docs.ListMaintenanceLogEntries(maintenanceLogFilter{}); err == nil {
		t.Error("the list should fail too, not drop the file")
	}
}

func TestLogPDFIsNeverDeletableAsOrphan(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	pdf, photo := uploadInvoicePDF(t, "orphan"), uploadForFiling(t, 93, nil)
	_, results := fileToLogEntry(t, entry.ID, pdf, photo)
	pdfDoc, photoDoc := results[0]["document_id"].(string), results[1]["document_id"].(string)

	if err := w.docs.RemoveMaintenanceLogPhoto(entry.ID, pdfDoc); err != nil {
		t.Fatal(err)
	}
	if ok, err := w.docs.MaintenanceLogPhotoDeletableAsOrphan(pdfDoc); err != nil || ok {
		t.Errorf("an unlinked PDF: %v %v", ok, err)
	}
	if err := w.docs.RemoveMaintenanceLogPhoto(entry.ID, photoDoc); err != nil {
		t.Fatal(err)
	}
	if ok, err := w.docs.MaintenanceLogPhotoDeletableAsOrphan(photoDoc); err != nil || !ok {
		t.Errorf("an unlinked photo: %v %v", ok, err)
	}
}

func TestDeletingALogEntryKeepsItsPDFDocument(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	_, results := fileToLogEntry(t, entry.ID, uploadInvoicePDF(t, "keep"))
	docID := results[0]["document_id"].(string)
	if err := w.docs.DeleteMaintenanceLogEntry(entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.docs.Get(docID); err != nil {
		t.Fatalf("the document should stay: %v", err)
	}
}

// ── the entry's own upload route ─────────────────────────────────────────

func uploadToLogEntry(t *testing.T, entryID, filename string, content []byte) (int, string) {
	t.Helper()
	c, rec := newMaintenanceLogPhotoUploadContext(t, entryID, []documentUploadField{{name: "file", filename: filename, content: content}})
	if err := uploadMaintenanceLogPhotoHandler(c); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String()
}

func TestUploadMaintenanceLogPhotoHandlerAcceptsAPDFAndRefusesTheRest(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)

	pdf, _ := os.ReadFile(testdataPath("two_page.pdf"))
	code, body := uploadToLogEntry(t, entry.ID, "invoice.pdf", pdf)
	if code != http.StatusCreated {
		t.Fatalf("pdf: %d %s", code, body)
	}
	got, _ := w.docs.GetMaintenanceLogEntry(entry.ID)
	if len(got.PDFs) != 1 || len(got.PhotoIDs) != 0 {
		t.Errorf("photos %v pdfs %v", got.PhotoIDs, got.PDFs)
	}

	code, body = uploadToLogEntry(t, entry.ID, "x.heic", []byte("heicbytes"))
	if code != http.StatusBadRequest || !strings.Contains(body, documentHEICRejectionMessage) {
		t.Errorf("heic: %d %s", code, body)
	}
	var g bytes.Buffer
	_ = gif.Encode(&g, image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White}), nil)
	code, body = uploadToLogEntry(t, entry.ID, "x.gif", g.Bytes())
	if code != http.StatusBadRequest || !strings.Contains(body, "only JPEG or PNG photos or a PDF are accepted") {
		t.Errorf("gif: %d %s", code, body)
	}
}

func TestUploadMaintenanceLogPhotoRefusesAnExistingDocumentOfAnotherType(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)

	pdf, _ := os.ReadFile(testdataPath("two_page.pdf"))
	sum := sha256.Sum256(pdf)
	if _, err := w.docs.Insert(document{SHA256: hex.EncodeToString(sum[:]), Filename: "notes.txt", MIME: "text/plain"}); err != nil {
		t.Fatal(err)
	}

	code, body := uploadToLogEntry(t, entry.ID, "invoice.pdf", pdf)
	if code != http.StatusBadRequest || !strings.Contains(body, "already in Documents") {
		t.Fatalf("want 400 naming Documents, got %d %s", code, body)
	}
	got, err := w.docs.GetMaintenanceLogEntry(entry.ID)
	if err != nil {
		t.Fatalf("the entry must still read: %v", err)
	}
	if len(got.PhotoIDs) != 0 || len(got.PDFs) != 0 {
		t.Errorf("linked anyway: photos %v pdfs %v", got.PhotoIDs, got.PDFs)
	}
}

// ── equipment and jobs still take photos only ────────────────────────────

func TestEquipmentAndJobStillRefusePDFsWithTheirOwnWords(t *testing.T) {
	w := newInboxWorld(t)
	pump, _ := w.docs.CreateEquipment(equipmentItem{Name: "Bilge pump", Category: "general"})
	job := mustOpenJob(t, w.docs, "2026-11-07", openJobReq("Leaking hose"))
	pdf := uploadInvoicePDF(t, "photosonly")

	_, results := fileToEquipment(t, pump.ID, pdf)
	if msg, _ := results[0]["error"].(string); msg != "only photos can go on equipment; this is a PDF" {
		t.Errorf("equipment: %v", results[0])
	}
	_, results = fileToJob(t, job.ID, pdf)
	if msg, _ := results[0]["error"].(string); msg != "only photos can go on a job; this is a PDF" {
		t.Errorf("job: %v", results[0])
	}
}

// ── Mate counts photos and PDFs apart ────────────────────────────────────

func TestGetMaintenanceLogCountsPhotosAndPDFsApart(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	fileToLogEntry(t, entry.ID, uploadInvoicePDF(t, "mate"))
	deps := assistantToolDeps{documents: func() *documentStore { return w.docs }, today: mustParseDate(t, "2026-12-12")}
	raw := runMaintenanceTool(t, deps, "get_maintenance_log", `{}`)
	var r assistantMaintenanceLogResult
	if err := json.Unmarshal([]byte(raw), &r); err != nil || len(r.Entries) != 1 {
		t.Fatal(err, raw)
	}
	if r.Entries[0].PhotoCount != 0 || r.Entries[0].PDFCount != 1 {
		t.Errorf("%+v", r.Entries[0])
	}
	if strings.Contains(raw, `"photo_count"`) {
		t.Errorf("no photos, so no photo_count: %s", raw)
	}
}

// ── the service log CSV does not change ──────────────────────────────────

func TestLogCSVIgnoresAttachedPDFs(t *testing.T) {
	w := newInboxWorld(t)
	_, entry := mustLogEntryOn(t, w)
	export := func() string {
		c, rec := newDocumentEchoContext(http.MethodGet, "/api/inventory/maintenance/log/export.csv", "", "")
		if err := exportMaintenanceLogCSVHandler(c); err != nil {
			t.Fatal(err)
		}
		return rec.Body.String()
	}
	before := export()
	fileToLogEntry(t, entry.ID, uploadInvoicePDF(t, "csv"))
	if after := export(); after != before {
		t.Errorf("the export changed:\n%q\n%q", before, after)
	}
}
