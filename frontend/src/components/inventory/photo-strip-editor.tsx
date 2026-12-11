import { useRef, type ChangeEvent, type ReactNode } from 'react'
import { Camera, FileText, ImagePlus } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { documentViewerHref } from '@/lib/document-citation'

// ADR 0127 (the plan's A5): the equipment editor's photo row - thumbnails
// in order, cover marked, no drag handles (Make cover is the only reorder
// that matters). This component never decides whether a picked file
// uploads immediately or stays local as a Blob - onFilesPicked hands the
// raw files straight to whichever caller mounts it (equipment-editor.tsx
// for a saved item OR a brand new draft; bin-quick-add.tsx for the bin
// page's quick add), which is also where downscaleImage (lib/image-
// downscale.ts) runs, before anything reaches the network. That split is
// what lets the SAME row work for both "each action calls its route
// immediately" (a saved item) and "picked photos stay local until Save"
// (a draft) with no mode flag of its own.

export interface PhotoStripPhoto {
  id: string
  previewUrl: string
  isCover: boolean
}

/** A non-image file on the strip, such as an invoice PDF: shown as a named tile that opens it in Documents. */
export interface PhotoStripFile {
  id: string
  name: string
}

interface PhotoStripEditorProps {
  photos: PhotoStripPhoto[]
  /** Files shown after the photos, such as a log entry's PDFs; passing the
   * list (even an empty one) also lets Add from library take a PDF. Each can
   * only be removed, never made the cover. */
  files?: PhotoStripFile[]
  /** Fired for BOTH Take photo and Add from library, already normalised to
   * a plain array regardless of the input's own `multiple`-ness. */
  onFilesPicked: (files: File[]) => void
  /** Absent hides Make cover, for a strip with no cover (a service log entry's). */
  onMakeCover?: (id: string) => void
  /** 2026-09-25 amendment: `deletePhoto` is the operator's own explicit
   * choice - false is an ordinary unlink, true is "Remove and delete",
   * offered only for a photo named in exclusivePhotoIds (below). */
  onRemove: (id: string, deletePhoto: boolean) => void
  /** The subset of `photos` (by id) that reference nothing else - nothing
   * else links them, so deleting the document alongside the unlink is safe
   * to offer. Omitted (the draft/local-photo case, where nothing is linked
   * or shared yet) or a photo's id absent from it means only a plain
   * "Remove" (unlink) is offered for it. */
  exclusivePhotoIds?: string[]
  canWrite?: boolean
}

/** One thumbnail-sized tile with its action row beneath. */
function StripTile({ children, actions }: { children: ReactNode; actions: ReactNode }) {
  return (
    <div className="flex w-20 min-w-0 flex-col items-center gap-1">
      {children}
      {actions}
    </div>
  )
}

function RemoveButton({ onClick }: { onClick: () => void }) {
  return (
    <button type="button" className="text-muted-foreground hover:text-destructive" onClick={onClick}>
      Remove
    </button>
  )
}

export function PhotoStripEditor({ photos, files: fileTiles, onFilesPicked, onMakeCover, onRemove, exclusivePhotoIds, canWrite = true }: PhotoStripEditorProps) {
  const files = fileTiles ?? []
  const accept = fileTiles ? 'image/*,application/pdf' : 'image/*'
  const exclusiveSet = new Set(exclusivePhotoIds ?? [])
  const cameraInputRef = useRef<HTMLInputElement>(null)
  const libraryInputRef = useRef<HTMLInputElement>(null)

  const handleInputChange = (e: ChangeEvent<HTMLInputElement>) => {
    const files = e.target.files
    if (files && files.length > 0) onFilesPicked(Array.from(files))
    // Clears the input's own value so pressing Take photo a SECOND time in a
    // row (the bin-quick-add workflow: a front and a back of the same
    // packet) fires a change event even when the browser hands back what
    // looks like "the same" capture - a file input that still holds its
    // previous value never fires 'change' again for an identical pick.
    e.target.value = ''
  }

  return (
    <div className="flex flex-col gap-2">
      {(photos.length > 0 || files.length > 0) && (
        <div className="flex flex-wrap gap-2">
          {photos.map((photo) => (
            <StripTile
              key={photo.id}
              actions={canWrite && (
                <div className="flex items-center gap-1.5 text-xs">
                  {onMakeCover && (
                    <button
                      type="button"
                      className="text-muted-foreground hover:text-primary disabled:pointer-events-none disabled:opacity-50"
                      disabled={photo.isCover}
                      onClick={() => onMakeCover(photo.id)}
                    >
                      Make cover
                    </button>
                  )}
                  <RemoveButton onClick={() => onRemove(photo.id, false)} />
                  {exclusiveSet.has(photo.id) && (
                    <button
                      type="button"
                      className="text-muted-foreground hover:text-destructive"
                      onClick={() => onRemove(photo.id, true)}
                    >
                      Remove and delete
                    </button>
                  )}
                </div>
              )}
            >
              <div className="relative h-20 w-20 shrink-0 overflow-hidden rounded-md border border-border bg-muted">
                <img src={photo.previewUrl} alt="" className="h-full w-full object-cover" />
                {photo.isCover && (
                  <span className="absolute left-1 top-1 rounded-sm bg-background/90 px-1 py-0.5 text-[9px] font-medium uppercase tracking-wider text-primary">
                    Cover
                  </span>
                )}
              </div>
            </StripTile>
          ))}
          {files.map((file) => (
            <StripTile
              key={file.id}
              actions={canWrite && <div className="text-xs"><RemoveButton onClick={() => onRemove(file.id, false)} /></div>}
            >
              <a
                href={documentViewerHref(file.id)}
                title={file.name}
                className="flex h-20 w-20 shrink-0 flex-col items-center justify-center gap-1 rounded-md border border-border bg-muted p-1 text-muted-foreground hover:text-primary"
              >
                <FileText className="h-6 w-6" aria-hidden="true" />
                <span className="w-full truncate text-center text-[10px]">{file.name}</span>
              </a>
            </StripTile>
          ))}
        </div>
      )}

      {canWrite && (
        <div className="flex items-center gap-2">
          <input
            ref={cameraInputRef}
            type="file"
            accept="image/*"
            capture="environment"
            aria-label="Take photo"
            className="hidden"
            onChange={handleInputChange}
          />
          <input
            ref={libraryInputRef}
            type="file"
            accept={accept}
            multiple
            aria-label="Add from library"
            className="hidden"
            onChange={handleInputChange}
          />
          <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={() => cameraInputRef.current?.click()}>
            <Camera className="h-3.5 w-3.5" aria-hidden="true" />
            Take photo
          </Button>
          <Button type="button" variant="outline" size="sm" className="gap-1.5" onClick={() => libraryInputRef.current?.click()}>
            <ImagePlus className="h-3.5 w-3.5" aria-hidden="true" />
            Add from library
          </Button>
        </div>
      )}
    </div>
  )
}
