import { describe, it, expect, vi } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { useState } from 'react'

import { EquipmentSourceSection } from '@/components/inventory/equipment-source-section'
import { BLANK_DRAFT, type EquipmentInput } from '@/hooks/use-inventory'
import { addableGroups, tileSource, withGroupSource } from '@/lib/equipment-sources'
import { sourceTakeLabel, sourceTakeMessage, sourceTakePlan } from '@/lib/equipment-source-take'
import { noTracking, type DiscoveryRow, type VesselDiscoveryResponse } from '@/lib/vessel-settings'

// The editor's Sources list (ADR 0314, PR 4c): one row per source an item
// holds, an item holds one source of its own plus one AC meter, and a swap or
// move is staged per group, one per save.

const row = (source: string, extra: Partial<DiscoveryRow> = {}): DiscoveryRow => ({
  source, instance: source.split('.').slice(1).join('.'), bus_name: '', charger_input: false, charger_input_mark: 'none', can_mark: false,
  reporting: true, metrics: [], item: null, last_seen: null, signature: 'carried', ...extra,
})

const discovery: VesselDiscoveryResponse = {
  connected: true,
  detectors: {},
  tracking: noTracking,
  groups: [
    { kind: 'generator', mappable: true, signature_label: 'state', rows: [row('electrical.generator.0'), row('electrical.generator.1')] },
    { kind: 'ac', mappable: true, signature_label: 'real power', rows: [
      row('electrical.ac.0', { metrics: [{ label: 'Real power', text: '1250 W' }] }),
      row('electrical.ac.1', { item: { id: 'shore', name: 'Shore meter' } }),
      row('electrical.ac.2', { item: { id: 'spare', name: 'Spare meter' } }),
    ] },
    { kind: 'battery', mappable: true, signature_label: 'voltage', rows: [row('electrical.batteries.1', { item: { id: 'bank', name: 'Bank', figures: 'bank' } })] },
    { kind: 'temperature', mappable: true, signature_label: 'temperature', rows: [
      row('environment.venus.24', { metrics: [{ label: 'Temperature', text: '27.0 °C' }] }),
      row('environment.venus.25', { item: { id: 'cabin', name: 'Cabin sensor' } }),
    ] },
  ],
}

function Harness({ initial, saved, id = 'gen' }: { initial: Record<string, string>; saved?: Record<string, string>; id?: string | null }) {
  const [draft, setDraft] = useState<EquipmentInput>({ ...BLANK_DRAFT, sources: initial })
  return (
    <>
      <EquipmentSourceSection id={id} draft={draft} savedSources={saved ?? initial} setDraft={setDraft} discovery={discovery} canWrite />
      <output data-testid="sources">{JSON.stringify(draft.sources)}</output>
      <output data-testid="take">{draft.take_source_from ?? ''}</output>
    </>
  )
}

describe('the Sources list', () => {
  it('shows one row per source: a generator with an AC meter has two', () => {
    render(<Harness initial={{ generator: 'electrical.generator.0', ac: 'electrical.ac.0' }} />)

    expect((screen.getByLabelText('Source') as HTMLSelectElement).value).toBe('electrical.generator.0')
    expect((screen.getByLabelText('AC meter') as HTMLSelectElement).value).toBe('electrical.ac.0')
  })

  it('shows one row for an item with one source, and none for the meter', () => {
    render(<Harness initial={{ generator: 'electrical.generator.0' }} />)

    expect(screen.getByLabelText('Source')).toBeInTheDocument()
    expect(screen.queryByLabelText('AC meter')).toBeNull()
  })

  it('removes the AC meter with None and leaves the item its own source', () => {
    render(<Harness initial={{ generator: 'electrical.generator.0', ac: 'electrical.ac.0' }} />)

    fireEvent.change(screen.getByLabelText('AC meter'), { target: { value: '' } })

    expect(screen.getByTestId('sources')).toHaveTextContent('{"generator":"electrical.generator.0"}')
    expect(screen.queryByLabelText('AC meter')).toBeNull()
  })

  it('Add a source offers only what the server would allow', () => {
    const { unmount } = render(<Harness initial={{ generator: 'electrical.generator.0' }} />)
    // One own source: the AC meter and the temperature sensor can be added.
    const add = screen.getByLabelText('Add a source')
    expect(within(add).getAllByRole('option').map((o) => o.textContent)).toEqual(['Add a source…', 'AC meter', 'Temperature sensor'])
    unmount()

    // Own source and meter held: only the sensor is left.
    const meter = render(<Harness initial={{ generator: 'electrical.generator.0', ac: 'electrical.ac.0' }} />)
    expect(within(screen.getByLabelText('Add a source')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Add a source…', 'Temperature sensor'])
    meter.unmount()

    // All three held: nothing is left to add, so the control is not offered.
    const all = render(<Harness initial={{ generator: 'electrical.generator.0', ac: 'electrical.ac.0', temperature: 'environment.venus.24' }} />)
    expect(screen.queryByLabelText('Add a source')).toBeNull()
    all.unmount()

    // Only a meter: a source of its own can still be added, and the meter cannot.
    render(<Harness initial={{ ac: 'electrical.ac.0' }} />)
    const options = within(screen.getByLabelText('Add a source')).getAllByRole('option').map((o) => o.textContent)
    expect(options).not.toContain('AC meter')
    expect(options).toContain('generator')
    expect(options).toContain('battery')
  })

  it('adds an AC meter beside the item\'s own source', () => {
    render(<Harness initial={{ generator: 'electrical.generator.0' }} />)

    fireEvent.change(screen.getByLabelText('Add a source'), { target: { value: 'ac' } })
    fireEvent.change(screen.getByLabelText('AC meter'), { target: { value: 'electrical.ac.0' } })

    expect(screen.getByTestId('sources')).toHaveTextContent('{"generator":"electrical.generator.0","ac":"electrical.ac.0"}')
  })

  it('stages a move of an owned AC meter, and refuses a second take in the other slot', () => {
    render(<Harness initial={{ generator: 'electrical.generator.0' }} />)
    fireEvent.change(screen.getByLabelText('Add a source'), { target: { value: 'ac' } })
    fireEvent.change(screen.getByLabelText('AC meter'), { target: { value: 'electrical.ac.1' } })

    expect(screen.getByTestId('take')).toHaveTextContent('shore')
    // The own source row now cannot take one from another item: one take per save.
    const own = screen.getByLabelText('Source')
    expect(within(own).getByRole('option', { name: 'electrical.batteries.1 · on Bank' })).toBeDisabled()
    // A free source in the own slot is still fine.
    expect(within(own).getByRole('option', { name: 'electrical.generator.1' })).not.toBeDisabled()
    // Another AC meter in the same slot replaces the staged take, and is allowed.
    expect(within(screen.getByLabelText('AC meter')).getByRole('option', { name: 'electrical.ac.2 · on Spare meter' })).not.toBeDisabled()
  })

  it('does not let a new item take a source', () => {
    render(<Harness initial={{}} saved={{}} id={null} />)
    fireEvent.change(screen.getByLabelText('Add a source'), { target: { value: 'ac' } })
    expect(within(screen.getByLabelText('AC meter')).getByRole('option', { name: 'electrical.ac.1 · on Shore meter' })).toBeDisabled()
  })

  it('keeps the bank figures under a battery row only', () => {
    render(<Harness initial={{ battery: 'electrical.batteries.5', ac: 'electrical.ac.0' }} />)
    expect(screen.getByLabelText('Bank capacity in amp-hours')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('AC meter'), { target: { value: '' } })
    // Removing the meter leaves the figures where they were.
    expect(screen.getByLabelText('Bank capacity in amp-hours')).toBeInTheDocument()
  })
})

describe('the Sources list with a temperature sensor', () => {
  const heater = { switch: 'electrical.switches.gx.relay2', temperature: 'environment.venus.24' }

  it('shows a switch row and a sensor row', () => {
    render(<Harness initial={heater} id="heater" />)

    expect((screen.getByLabelText('Source') as HTMLSelectElement).value).toBe('electrical.switches.gx.relay2')
    expect((screen.getByLabelText('Temperature sensor') as HTMLSelectElement).value).toBe('environment.venus.24')
    expect(screen.queryByLabelText('AC meter')).toBeNull()
    // The own row lists no sensors: a sensor is not an own source.
    expect(within(screen.getByLabelText('Source')).queryByRole('option', { name: /environment\.venus/ })).toBeNull()
  })

  it('removes the sensor with None and leaves the switch', () => {
    render(<Harness initial={heater} id="heater" />)

    fireEvent.change(screen.getByLabelText('Temperature sensor'), { target: { value: '' } })

    expect(screen.getByTestId('sources')).toHaveTextContent('{"switch":"electrical.switches.gx.relay2"}')
    expect(screen.queryByLabelText('Temperature sensor')).toBeNull()
  })

  it('adds a temperature sensor beside the item\'s own source', () => {
    render(<Harness initial={{ switch: 'electrical.switches.gx.relay2' }} id="heater" />)

    fireEvent.change(screen.getByLabelText('Add a source'), { target: { value: 'temperature' } })
    fireEvent.change(screen.getByLabelText('Temperature sensor'), { target: { value: 'environment.venus.24' } })

    expect(screen.getByTestId('sources')).toHaveTextContent('{"switch":"electrical.switches.gx.relay2","temperature":"environment.venus.24"}')
  })

  it('stages a move of an owned sensor, one take per save, and a new item cannot take it', () => {
    const { unmount } = render(<Harness initial={{ switch: 'electrical.switches.gx.relay2' }} id="heater" />)
    fireEvent.change(screen.getByLabelText('Add a source'), { target: { value: 'temperature' } })
    fireEvent.change(screen.getByLabelText('Temperature sensor'), { target: { value: 'environment.venus.25' } })
    expect(screen.getByTestId('take')).toHaveTextContent('cabin')
    unmount()

    render(<Harness initial={{}} saved={{}} id={null} />)
    fireEvent.change(screen.getByLabelText('Add a source'), { target: { value: 'temperature' } })
    expect(within(screen.getByLabelText('Temperature sensor')).getByRole('option', { name: 'environment.venus.25 · on Cabin sensor' })).toBeDisabled()
  })

  it('names the sensor in a staged take', () => {
    const move = sourceTakePlan('cabin', { switch: 'electrical.switches.gx.relay2', temperature: 'environment.venus.25' }, { switch: 'electrical.switches.gx.relay2' }, discovery)
    expect(move).toMatchObject({ mode: 'move', group: 'temperature', ownerName: 'Cabin sensor' })
    expect(sourceTakeMessage(move!, 'Hot water heater')).toBe('Move environment.venus.25 from Cabin sensor. Cabin sensor will have no temperature sensor.')
    expect(sourceTakeLabel(move!)).toBe('Move temperature sensor')

    const swap = sourceTakePlan('cabin', { temperature: 'environment.venus.25' }, { temperature: 'environment.venus.24' }, discovery)
    expect(sourceTakeMessage(swap!, 'Hot water heater')).toBe('Swap temperature sensors with Cabin sensor. Hot water heater gets environment.venus.25, Cabin sensor gets environment.venus.24.')
    expect(sourceTakeLabel(swap!)).toBe('Swap temperature sensors')
  })
})

describe('equipment-sources helpers', () => {
  it('an item holds one source of its own plus an AC meter', () => {
    expect(addableGroups({})).toContain('ac')
    // Discovery never lists a switch, so Add a source would have nothing to offer for it.
    expect(addableGroups({})).not.toContain('switch')
    expect(addableGroups({ ac: 'a' })).not.toContain('switch')
    expect(addableGroups({ generator: 'g' })).toEqual(['ac', 'temperature'])
    expect(addableGroups({ ac: 'a' })).not.toContain('ac')
    expect(addableGroups({ generator: 'g', ac: 'a', temperature: 't' })).toEqual([])
  })

  it('tileSource is the item\'s own source, never the AC meter', () => {
    expect(tileSource({ sources: { ac: 'electrical.ac.0', generator: 'electrical.generator.0' } })).toEqual({ group: 'generator', source: 'electrical.generator.0' })
    expect(tileSource({ sources: { ac: 'electrical.ac.0' } })).toBeNull()
  })

  it('withGroupSource replaces an own source, keeps the meter, and removes with an empty source', () => {
    expect(withGroupSource({ generator: 'g', ac: 'a' }, 'battery', 'b')).toEqual({ ac: 'a', battery: 'b' })
    expect(withGroupSource({ generator: 'g', ac: 'a' }, 'ac', '')).toEqual({ generator: 'g' })
  })
})

describe('the save bar for a staged take', () => {
  it('names the group: a moved AC meter leaves its owner with no AC meter', () => {
    const plan = sourceTakePlan('shore', { generator: 'electrical.generator.0', ac: 'electrical.ac.1' }, { generator: 'electrical.generator.0' }, discovery)
    expect(plan).toMatchObject({ mode: 'move', group: 'ac', ownerName: 'Shore meter', newSource: 'electrical.ac.1', oldSource: '' })
    expect(sourceTakeMessage(plan!, 'Genset')).toBe('Move electrical.ac.1 from Shore meter. Shore meter will have no AC meter.')
    expect(sourceTakeLabel(plan!)).toBe('Move AC meter')
  })

  it('a take into a filled slot is a swap, in that group only', () => {
    const plan = sourceTakePlan('shore', { generator: 'electrical.generator.0', ac: 'electrical.ac.1' }, { generator: 'electrical.generator.0', ac: 'electrical.ac.0' }, discovery)
    expect(plan).toMatchObject({ mode: 'swap', group: 'ac', oldSource: 'electrical.ac.0' })
    expect(sourceTakeMessage(plan!, 'Genset')).toBe('Swap AC meters with Shore meter. Genset gets electrical.ac.1, Shore meter gets electrical.ac.0.')
  })

  it('a moved battery still says its owner loses its figures', () => {
    const plan = sourceTakePlan('bank', { battery: 'electrical.batteries.1' }, {}, discovery)
    expect(sourceTakeMessage(plan!, 'Other')).toBe('Move electrical.batteries.1 from Bank. Bank will have no source of its own and loses its bank figures.')
  })

  it('stages nothing when the source is not the one the owner holds', () => {
    expect(sourceTakePlan('nobody', { ac: 'electrical.ac.1' }, {}, discovery)).toBeNull()
    expect(sourceTakePlan(undefined, { ac: 'electrical.ac.1' }, {}, discovery)).toBeNull()
  })
})

vi.mock('@/hooks/use-vessel-state', () => ({ useVesselStateSelector: () => undefined }))
