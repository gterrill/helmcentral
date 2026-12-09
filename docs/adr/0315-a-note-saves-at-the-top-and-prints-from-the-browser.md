# ADR 0315: A Note Saves At The Top And Prints From The Browser

## Status

Accepted (2026-12-09). Amends
[ADR 0117](0117-markdown-is-the-storage-format-not-the-authoring-format.md)
(the note editor's own Save button) and
[ADR 0124](0124-a-new-note-opens-in-the-editor.md) (the editor's body/footer
split, whose footer this removes).

## Context

The operator imported a 44-step departure checklist from YachtWave into the
operations manual, then tried to work on it the way they work on everything
else in Helmcentral. Three things stopped them:

- **Save was at the bottom.** The note editor carried its own Save button
  under the text. Every other edit page (document details, equipment, watches,
  settings) saves through the CRUD pattern library's save bar, which takes over
  the app header while a draft is dirty. On a long checklist the editor's Save
  was a scroll away, and nothing at the top said the note had unsaved changes.
- **A manual section couldn't be renamed.** Rename and Details live on the row
  menu of the ordinary document list. A manual folder replaces that list with
  its table of contents, which had no menu, and a manual's subfolders never
  appear in the folder pane. A section's title could change only by typing the
  Details URL by hand.
- **There was no way to get a note onto paper.** A checklist clipped to a board
  in the cockpit is still how a crew runs a departure. The browser's own print
  prints the whole app shell.

## Decision

### Editing saves through the save bar

The manual reading pane edits a note against `SaveBar`, the same component and
the same header slot every CRUD page uses. Save sends one
`PATCH /api/notes/:id`; Discard drops the draft and returns to the read view.
While the draft is dirty the Read toggle hides, and the draft registers a real
navigation guard, not the old `useUnsavedWorkReport`, which never held a move.
Picking another section, opening Details or leaving Documents brings up the
app's unsaved-changes prompt, the same one Watches uses, and its Save saves the
draft. The editor this replaces dropped a half-edited section silently when the
operator tapped another one.

The document viewer is a modal Sheet. Its overlay covers the header, so a
portalled `SaveBar` there would be live but unreachable. `SaveBar` gains an
`inline` variant that renders in place, with the same message, error line,
Discard and Save, and the Sheet puts it in its own action row, at the top of
the Sheet where Edit was. Same component, same rules, different place.
Closing the Sheet is not a router move, so the guard can't catch it: while the
draft is dirty the Sheet refuses to close, and the bar says "Save or discard
your changes first."

The editor's footer (its bottom Save button and dirty line) goes. Every caller
now embeds the body that note capture already used and owns its own save.
ADR 0117's rules stand: dirty comes from operator edits only, and nothing
autosaves.

### The title is part of the edit

Edit shows a **Title** field above the text, and Save writes title and body in
the same PATCH. An empty title blocks Save rather than falling back to a title
derived from the first line. A note created without a title still gets one
derived at capture (ADR 0124's "nothing to fill in first" holds), but a title
the operator has cleared by hand is a mistake to catch, not a gap to fill.

### A manual's table of contents has row menus

Each line in the tree gets the pattern library's `RowActions` menu, hidden in
Arrange mode. A section has **Rename**, through `PATCH /api/documents/:id`
like the document list, and **Details…**, the same Details page. A chapter
(a subfolder of the manual) has **Rename**, because the folder pane is not
somewhere it can be reached.

### PDF export is the browser's print sheet

**Export PDF** loads the Markdown renderer, mounts a print-only copy of the
note (title, then the rendered body), waits up to 15 seconds for its images and
calls `window.print()`. Any print root carries `data-print-root`, and one
`@media print` rule hides everything else on the page, for inventory labels and
notes alike. Task-list items print as
empty tick boxes, one per line, in two columns past twelve items. The document
title becomes the note's title for the length of the print, so Save as PDF
suggests the right file name.

## Rejected

- **A server-rendered PDF.** One tap to a downloaded file is nicer than a print
  sheet. But the box has no browser to render with, and drawing Markdown,
  images and tick boxes with a Go PDF library means a second renderer to keep
  in step with `NoteMarkdown`. Every device on board already has a print sheet
  with Save as PDF in it.
- **A second save slot inside the Sheet.** `SaveBar` portals to the header by
  design, and a missing slot throws. A slot mounted in the Sheet would give the
  pattern two homes and make "which slot wins" depend on what is open. The
  inline variant renders where it is placed and looks up nothing.
- **Hand-built Save and Discard buttons in the Sheet.** The first build did
  this, and it drifted from `SaveBar` straight away: a different disabled rule
  and an error line in a different place.
- **Click the heading to rename.** An inline-editable heading in the read view
  is a second way to change the title, with its own dirty state, outside the
  save bar. The Title field keeps one draft and one Save.

## Consequences

- The PDF is a snapshot. Change the note and it must be exported again.
- Print layout follows the browser. Margins and page breaks differ a little
  between Safari, Chrome and the iOS print sheet.
