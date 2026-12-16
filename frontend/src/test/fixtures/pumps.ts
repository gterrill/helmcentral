import type { Pump } from '@/hooks/use-pumps-state'

/** A pump as GET /api/pumps and the pumps-state event send it (docs: tank-pumps contract). */
export function pump(over: Partial<Pump> = {}): Pump {
  return {
    item_id: 'pump-1',
    name: 'Macerator port',
    tank_item_id: 'tank-item-1',
    tank_name: 'Black water PORT',
    tank_id: 'tank-1',
    state: 'off',
    pumping: false,
    has_current: true,
    current_a: null,
    run: null,
    can_switch: true,
    limit_s: 120,
    message: '',
    message_tone: '',
    still_on: false,
    ...over,
  }
}

export function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}
