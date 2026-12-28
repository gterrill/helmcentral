import { useLayoutEffect } from 'react'

import { TankPumpsPopover } from '@/components/pump-control'
import { Popover, PopoverTrigger } from '@/components/ui/popover'
import { usePumpsState, type Pump } from '@/hooks/use-pumps-state'
import { cn } from '@/lib/utils'

export interface PumpsFed {
  pumps: Pump[]
  live: boolean
}

/**
 * Reads the pumps stream for a tile that shows a tank. A hook can't be called
 * only sometimes, so the tile mounts this only when it has a use for it.
 */
export function PumpsFeed({ onFed }: { onFed: (fed: PumpsFed) => void }) {
  const { pumps, live } = usePumpsState()
  useLayoutEffect(() => { onFed({ pumps, live }) }, [pumps, live, onFed])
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
  /** Whether another panel has taken this one's place, and so keeps the focus. */
  replaced: () => boolean
  live: boolean
  readOnly: boolean
}

/** A tank's reading as the button that opens its pump panel. */
export function TankPumpsButton({ tank, open, onOpenChange, replaced, live, readOnly, className, ...button }: TankPumpsButtonProps) {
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
          'focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring',
          className,
        )}
      />
      <TankPumpsPopover
        tankName={tank.name}
        level={tank.level}
        pumps={tank.pumps}
        live={live}
        readOnly={readOnly}
        finalFocus={() => !replaced()}
      />
    </Popover>
  )
}
