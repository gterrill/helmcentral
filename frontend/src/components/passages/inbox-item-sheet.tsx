import { ExternalLink } from 'lucide-react'
import { useState } from 'react'

import { buttonVariants } from '@/components/ui/button'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { formatBytes, mimeLabel } from '@/lib/document-display'
import type { InboxItem } from '@/lib/inbox-api'
import { cn } from '@/lib/utils'

// One Inbox item at full size, so the operator can see what it is before
// sending it anywhere. It only shows: filing stays on the Inbox itself. Mount
// it with key={item.id} so a failed picture does not carry to the next item.
export function InboxItemSheet({ item, onClose }: { item: InboxItem; onClose: () => void }) {
  const [imageFailed, setImageFailed] = useState(false)

  return (
    <Sheet open onOpenChange={(open) => { if (!open) onClose() }}>
      <SheetContent side="right" className="flex h-full w-full flex-col gap-4 sm:max-w-2xl">
        <SheetHeader>
          <SheetTitle className="break-words">{item.filename}</SheetTitle>
          <SheetDescription>{mimeLabel(item.mime)} · {formatBytes(item.size_bytes)}</SheetDescription>
        </SheetHeader>
        {/* A phone browser may show only the first page of an embedded PDF. */}
        <div className="flex flex-wrap items-center gap-2">
          <a
            href={item.content_url}
            target="_blank"
            rel="noopener noreferrer"
            className={cn(buttonVariants({ variant: 'outline', size: 'sm' }), 'gap-2')}
          >
            <ExternalLink className="h-4 w-4" aria-hidden="true" />
            Open in new tab
          </a>
        </div>
        <div className="min-h-0 flex-1 overflow-auto rounded-md border">
          {item.mime === 'application/pdf' && (
            // Chrome opens a page strip beside the PDF that takes a third of the sheet; other browsers ignore this.
            <iframe title={item.filename} src={`${item.content_url}#navpanes=0`} className="h-full min-h-[70vh] w-full" />
          )}
          {item.mime.startsWith('image/') && (imageFailed
            ? <p role="alert" className="p-4 text-sm text-destructive">This picture couldn't be shown.</p>
            : <img src={item.content_url} alt={item.filename} onError={() => setImageFailed(true)} className="block max-w-full" />)}
        </div>
      </SheetContent>
    </Sheet>
  )
}
