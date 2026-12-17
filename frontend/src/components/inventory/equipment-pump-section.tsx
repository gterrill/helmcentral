import { useEffect, useState, type Dispatch, type SetStateAction } from 'react'

import { FormSection } from '@/components/patterns'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { InputGroup, InputGroupAddon, InputGroupInput, InputGroupText } from '@/components/ui/input-group'
import type { EquipmentInput, EquipmentItem } from '@/hooks/use-inventory'
import { itemSource } from '@/lib/equipment-sources'
import { PUMP_LIMIT_DEFAULT_S, PUMP_LIMIT_MAX_S, PUMP_LIMIT_MIN_S } from '@/lib/pumps'

interface EquipmentPumpSectionProps {
  draft: EquipmentInput
  setDraft: Dispatch<SetStateAction<EquipmentInput>>
  canWrite: boolean
  /** The item this pump is part of, or null when it is part of none (or the list has not loaded). */
  partOfItem: Pick<EquipmentItem, 'sources'> | null | undefined
  /** The equipment list has loaded; until then (or if it failed) the tank line is left out, as it could be wrong. */
  itemsReady: boolean
}

/**
 * The box takes digits only, so what it shows is always a whole number or
 * nothing, and the draft holds exactly that: blank is 0 ("use the default").
 * Leading zeros go, so "0" cannot sit in the box while the default is saved.
 * The editor has no way to block Save, so a number outside the range is
 * kept as typed and the server refuses it with its own sentence.
 */
function digitsOf(text: string): string {
  return text.replace(/\D/g, '').replace(/^0+/, '')
}

const limitOf = (text: string): number => (text === '' ? 0 : Number(text))

const asText = (value: number): string => (value === 0 ? '' : String(value))

const LIMIT_MESSAGE = `Enter a whole number of seconds from ${PUMP_LIMIT_MIN_S} to ${PUMP_LIMIT_MAX_S}, or leave it empty for ${PUMP_LIMIT_DEFAULT_S}.`

function limitProblem(value: number): string | null {
  if (value === 0) return null
  return value >= PUMP_LIMIT_MIN_S && value <= PUMP_LIMIT_MAX_S ? null : LIMIT_MESSAGE
}

/**
 * A pump's own settings: how long Helmcentral lets a run last, and what it is
 * still missing before it can be started from a tank row. The switch and the
 * tank it is part of are set in their own sections.
 */
export function EquipmentPumpSection({ draft, setDraft, canWrite, partOfItem, itemsReady }: EquipmentPumpSectionProps) {
  const limit = draft.pump_limit_s ?? 0
  const [text, setText] = useState(asText(limit))

  // Discard and a fresh load change the draft from outside; the box follows.
  useEffect(() => {
    setText((current) => (limitOf(current) === limit ? current : asText(limit)))
  }, [limit])

  const problem = limitProblem(limitOf(text))
  const missing: string[] = []
  if (itemSource(draft, 'switch') === '') missing.push('This pump has no switch. Add a Switch source under SignalK sources.')
  const partOfTank = partOfItem != null && itemSource(partOfItem, 'tank') !== ''
  // With Part of set to None there is nothing to look up; with one set, the line waits for the list.
  if ((draft.part_of == null || itemsReady) && !partOfTank) missing.push("This pump isn't part of a tank. Set Part of to the tank it empties.")

  return (
    <FormSection title="Pump" description="Helmcentral starts and stops this pump from its tank's row on the Tanks tile, and from here.">
      <Field>
        <FieldLabel htmlFor="equipment-pump-limit">Stop after</FieldLabel>
        <InputGroup>
          <InputGroupInput
            id="equipment-pump-limit"
            type="text"
            inputMode="numeric"
            value={text}
            placeholder={String(PUMP_LIMIT_DEFAULT_S)}
            disabled={!canWrite}
            onChange={(e) => {
              const digits = digitsOf(e.target.value)
              setText(digits)
              const value = limitOf(digits)
              setDraft((p) => ({ ...p, pump_limit_s: value }))
            }}
          />
          <InputGroupAddon align="inline-end">
            <InputGroupText>s</InputGroupText>
          </InputGroupAddon>
        </InputGroup>
        <FieldDescription>
          Helmcentral switches the pump off after this long if nothing else has. Leave it empty for {PUMP_LIMIT_DEFAULT_S} seconds.
        </FieldDescription>
      </Field>
      {problem && <p role="alert" className="text-sm text-destructive">{problem}</p>}
      {missing.map((line) => <p key={line} className="text-sm text-muted-foreground">{line}</p>)}
    </FormSection>
  )
}
