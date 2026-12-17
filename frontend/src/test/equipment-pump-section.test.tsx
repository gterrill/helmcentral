import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'

import { EquipmentPumpSection } from '@/components/inventory/equipment-pump-section'
import { BLANK_DRAFT, type EquipmentInput, type EquipmentItem } from '@/hooks/use-inventory'
import { addableGroups, switchHelp } from '@/lib/equipment-sources'

const tankItem = { id: 'tank-item', name: 'Black water PORT', sources: { tank: 'tanks.blackWater.0' } } as unknown as EquipmentItem
const otherItem = { id: 'other', name: 'Bilge', sources: {} } as unknown as EquipmentItem

function Harness({ initial, parent = tankItem, canWrite = true }: { initial?: Partial<EquipmentInput>; parent?: EquipmentItem | null; canWrite?: boolean }) {
  const [draft, setDraft] = useState<EquipmentInput>({
    ...BLANK_DRAFT, sources: { switch: 'electrical.switches.macerator-port' }, part_of: parent?.id ?? null, ...initial,
  })
  return (
    <>
      <EquipmentPumpSection draft={draft} setDraft={setDraft} canWrite={canWrite} partOfItem={parent} itemsReady />
      <pre data-testid="draft">{JSON.stringify({ limit: draft.pump_limit_s })}</pre>
    </>
  )
}

const limitOf = () => JSON.parse(screen.getByTestId('draft').textContent ?? '{}').limit

describe('Pump section of the equipment page', () => {
  it('shows an empty Stop after with the default of 120 as the placeholder', () => {
    render(<Harness />)
    const input = screen.getByLabelText('Stop after')
    expect(input).toHaveValue('')
    expect(input).toHaveAttribute('placeholder', '120')
  })

  it('shows the saved limit', () => {
    render(<Harness initial={{ pump_limit_s: 90 }} />)
    expect(screen.getByLabelText('Stop after')).toHaveValue('90')
  })

  it('puts a typed limit in the draft as whole seconds, and empty again means the default (0)', () => {
    render(<Harness />)
    fireEvent.change(screen.getByLabelText('Stop after'), { target: { value: '45' } })
    expect(limitOf()).toBe(45)
    expect(screen.queryByRole('alert')).toBeNull()
    fireEvent.change(screen.getByLabelText('Stop after'), { target: { value: '' } })
    expect(limitOf()).toBe(0)
  })

  it.each(['9', '601'])('says what is wrong with %s seconds, and the draft holds exactly that', (text) => {
    render(<Harness />)
    fireEvent.change(screen.getByLabelText('Stop after'), { target: { value: text } })
    expect(screen.getByRole('alert')).toHaveTextContent('Enter a whole number of seconds from 10 to 600, or leave it empty for 120.')
    expect(limitOf()).toBe(Number(text))
  })

  it.each([
    ['abc', '', 0],
    ['1.5', '15', 15],
    ['-5', '5', 5],
    ['4a5', '45', 45],
    ['0', '', 0],
    ['007', '7', 7],
  ])('takes only digits: %s shows %s and saves %s', (typed, shown, saved) => {
    render(<Harness initial={{ pump_limit_s: 60 }} />)
    fireEvent.change(screen.getByLabelText('Stop after'), { target: { value: typed } })
    expect(screen.getByLabelText('Stop after')).toHaveValue(shown)
    expect(limitOf()).toBe(saved)
  })

  it('accepts the ends of the range', () => {
    render(<Harness />)
    fireEvent.change(screen.getByLabelText('Stop after'), { target: { value: '10' } })
    expect(limitOf()).toBe(10)
    fireEvent.change(screen.getByLabelText('Stop after'), { target: { value: '600' } })
    expect(limitOf()).toBe(600)
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('is read-only without write access', () => {
    render(<Harness canWrite={false} />)
    expect(screen.getByLabelText('Stop after')).toBeDisabled()
  })

  it('says a pump that is not part of anything needs a tank', () => {
    render(<Harness parent={null} />)
    expect(screen.getByText("This pump isn't part of a tank. Set Part of to the tank it empties.")).toBeInTheDocument()
  })

  it('leaves the tank line out while the equipment list has not loaded', () => {
    render(<EquipmentPumpSection draft={{ ...BLANK_DRAFT, sources: { switch: 'electrical.switches.x' }, part_of: 'tank-item' }} setDraft={() => {}} canWrite partOfItem={undefined} itemsReady={false} />)
    expect(screen.queryByText(/isn't part of a tank/)).toBeNull()
  })

  it('says a pump with Part of set to None needs a tank even before the list has loaded', () => {
    render(<EquipmentPumpSection draft={{ ...BLANK_DRAFT, sources: { switch: 'electrical.switches.x' }, part_of: null }} setDraft={() => {}} canWrite partOfItem={undefined} itemsReady={false} />)
    expect(screen.getByText("This pump isn't part of a tank. Set Part of to the tank it empties.")).toBeInTheDocument()
  })

  it('says a pump whose parent holds no tank needs a tank', () => {
    render(<Harness parent={otherItem} />)
    expect(screen.getByText("This pump isn't part of a tank. Set Part of to the tank it empties.")).toBeInTheDocument()
  })

  it('says a pump with no switch needs one', () => {
    render(<Harness initial={{ sources: {} }} />)
    expect(screen.getByText('This pump has no switch. Add a Switch source under SignalK sources.')).toBeInTheDocument()
  })

  it('says nothing is missing for a complete pump', () => {
    render(<Harness />)
    expect(screen.queryByText(/isn't part of a tank/)).toBeNull()
    expect(screen.queryByText(/has no switch/)).toBeNull()
  })
})

describe('the switch source for a pump', () => {
  it('is offered to a pump as it is to a generator', () => {
    expect(addableGroups({}, 'pump')).toContain('switch')
    expect(addableGroups({}, 'generator')).toContain('switch')
    expect(addableGroups({}, 'heater')).not.toContain('switch')
    expect(addableGroups({ switch: 'electrical.switches.x' }, 'pump')).not.toContain('switch')
  })

  it('has help text that fits a pump, not a generator relay', () => {
    const pumpHelp = switchHelp('pump')
    expect(pumpHelp).toMatch(/pump/i)
    expect(pumpHelp).not.toMatch(/generator/i)
    expect(pumpHelp).not.toMatch(/GX/)
    expect(switchHelp('generator')).toMatch(/start the generator/i)
  })
})
