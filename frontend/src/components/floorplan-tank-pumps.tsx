import { useLayoutEffect } from 'react'

import { TankPumpsPanel } from '@/components/pump-control'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { usePumpsState, type Pump } from '@/hooks/use-pumps-state'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { cn } from '@/lib/utils'
import { selectTimeZone } from '@/lib/vessel-time'

export interface PumpsFed {
  pumps: Pump[]
  live: boolean
  timeZone: string | undefined
}

/**
 * Reads the pumps stream for a tile that shows a tank. A hook can't be called
 * only sometimes, so the tile mounts this only when it has a use for it.
 */
export function PumpsFeed({ onFed }: { onFed: (fed: PumpsFed) => void }) {
  const { pumps, live } = usePumpsState()
  const timeZone = useVesselStateSelector(selectTimeZone)
  useLayoutEffect(() => { onFed({ pumps, live, timeZone }) }, [pumps, live, timeZone, onFed])
  return null
}

/** A tank that has at least one pump. */
export interface PumpedTank {
  id: string
  name: string
  /** In percent; null while the tank has no reading. */
  level: number | null
  pumps: Pump[]
}

interface TankPumpsButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  tank: PumpedTank
  open: boolean
  /** `press` is where on the screen a pointer pressed the button, if one did. */
  onOpenChange: (open: boolean, press: { x: number; y: number; button: Element } | null) => boolean
  live: boolean
  readOnly: boolean
  timeZone: string | undefined
}

/** A tank's reading as the button that opens its pump panel, the Tanks tile's own. */
export function TankPumpsButton({ tank, open, onOpenChange, live, readOnly, timeZone, className, ...button }: TankPumpsButtonProps) {
  return (
    <Popover
      open={open}
      onOpenChange={(next, details) => {
        const { event, trigger } = details
        const press = details.reason === 'trigger-press' && event instanceof MouseEvent && event.detail > 0 && trigger
          ? { x: event.clientX, y: event.clientY, button: trigger }
          : null
        if (!onOpenChange(next, press)) details.cancel()
      }}
    >
      <PopoverTrigger
        {...button}
        type="button"
        className={cn(
          'relative cursor-pointer rounded-md',
          // A 44px touch target without a taller row: the hit area reaches 10px past it.
          "after:absolute after:-inset-y-2.5 after:inset-x-0 after:content-['']",
          'focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring',
          className,
        )}
      />
      <PopoverContent align="center" aria-label={tank.name} className="max-h-(--available-height) w-[min(92vw,24rem)] overflow-y-auto p-3">
        <TankPumpsPanel tankName={tank.name} level={tank.level} pumps={tank.pumps} live={live} readOnly={readOnly} timeZone={timeZone} />
      </PopoverContent>
    </Popover>
  )
}
