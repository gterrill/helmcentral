import { isExtraGroup } from '@/lib/equipment-sources'
import { SOURCE_KIND_NOUNS, type SourceKind } from '@/lib/vessel-settings'
import { BellRing, Pencil, Plus, Sparkles, Trash2, TriangleAlert } from 'lucide-react'
import { memo, useCallback, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { ChoiceCheckbox } from '@/components/patterns'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { StopShowingAlarm } from '@/components/stop-showing-alarm'
import { Tile, tilePillButtonClass } from '@/components/ui/tile'
import { alarmConditionSentence, alarmFooterText, alarmUnitForPath, formatAlarmReading, TANK_ALARM_RULE_PREFIX, formatAlarmTime, ignorableSensors, isQuietItemAlarm, isSensorHealthPath, sensorHealthLines } from '@/lib/alarm-display'
import { useIgnoredSensors } from '@/hooks/use-ignored-sensors'
import { groupRulesByDomain } from '@/lib/alarm-rules-view'
import { severityClass } from '@/lib/severity'
import {
  ALARM_OPERATORS,
  RAISABLE_ALARM_STATES,
  ALARM_VESSEL_ITEM_ID,
  newAlarmRuleDraft,
  useAlarmRuleHolders,
  type AlarmHolderItem,
  type AlarmRuleHolders,
  useAlarmLog,
  type AlarmOperator,
  type AlarmRule,
  type AlarmRuleDraft,
} from '@/hooks/use-alarm-rules'
import { COLLISION_ALARM_RULE_PREFIX, isSecurityAlarm, type ActiveAlarm, type AlarmMateReview, type SecurityStatus } from '@/hooks/use-alarms'
import { SecurityAlarmTile } from '@/components/security-alarm-tile'
import { formatAppLocation } from '@/lib/app-location'
import { runCostLabel } from '@/lib/watches'
import { joinEquipmentLabel, labelEquipmentList } from '@/lib/maintenance-equipment-labels'
import { forecastWarningDetailsUrl, type ForecastWarnings } from '@/hooks/use-forecast-warnings'
import { useSignalKPaths } from '@/hooks/use-signalk-paths'
import type { MateAskOptions } from '@/hooks/use-mate-sheet-request'
import { useVesselStateSelector } from '@/hooks/use-vessel-state'
import { formatDayTimeIn, selectTimeZone } from '@/lib/vessel-time'
import { errorMessage } from '@/lib/errors'
import { identifierInputProps } from '@/lib/identifier-input'

function formatTime(value: string | undefined, timeZone: string | undefined): string {
  if (!value) return '--'
  return formatDayTimeIn(value, timeZone)
}

// The dwell field is stored in seconds but read on a phone screen, so it
// gets the coarsest unit that keeps it a whole number: seconds under a
// minute, minutes under an hour, hours beyond that.
/**
 * The card's "where" line (ADR 0314): the item the alarm is on and the larger
 * item it is part of. When the title already starts with the item's name the
 * item is left out, so the line is the parent alone or nothing.
 */
function whereLine(alarm: ActiveAlarm): string {
  const item = alarm.item_name?.trim() ?? ''
  if (item === '') return ''
  const parent = alarm.part_of_name?.trim() ?? ''
  const titled = alarm.label.trim().toLowerCase().startsWith(item.toLowerCase())
  if (titled) return parent
  return parent ? `${item} · ${parent}` : item
}

function formatDwell(seconds: number): string {
  if (seconds < 60) return `${seconds}s`
  if (seconds < 3600) return `${Math.round(seconds / 60)}m`
  return `${Math.round(seconds / 3600)}h`
}

/** How a page opens Mate with a question (`ask` from useMateSheetRequest); the alarm is the one the question is about. */
export type AskMateAboutAlarm = (question: string, options: Required<Pick<MateAskOptions, 'newConversation' | 'alarm'>>) => void

interface AlarmsDrawerProps {
  /**
   * Opens Mate on a new conversation about one alarm (ADR 0226). Absent, the
   * Ask Mate buttons are not drawn.
   */
  onAskMate?: AskMateAboutAlarm
  /**
   * Whether Mate is switched on. The "Mate reviews it" switch in the rule
   * editor is drawn only then (turning Mate on is the consent, ADR 0120).
   */
  mateOn?: boolean
  /** Opens the Mate conversation that holds a review. Absent, the link is a plain address. */
  onOpenMateReview?: (conversationId: string) => void
  /** Null until the first alarms event: not known yet, so not "All clear". */
  alarms: ActiveAlarm[] | null
  /** The security alarm. Its switch is drawn once a camera is set up. */
  security?: SecurityStatus | null
  onAcknowledge: (ruleId: string) => Promise<void>
  onSilence: (ruleId: string) => Promise<void>
  // Rules are lifted into App and passed down (rather than the drawer
  // calling useAlarmRules() itself) so a rule saved here is immediately
  // visible to other consumers of the same list, such as the battery tile's
  // SoC bands, without a reload.
  rules: AlarmRule[]
  loading: boolean
  error: string | null
  createRule: (draft: AlarmRuleDraft) => Promise<void>
  updateRule: (id: string, draft: AlarmRuleDraft) => Promise<void>
  deleteRule: (id: string) => Promise<void>
  // Computed in App from the configured SignalK address (ADR 0090); null
  // when unconfigured, in which case no tuning link renders.
  collisionTuningUrl: string | null
  // The forecast-warnings payload App already holds (ADR 0087), read only
  // to resolve each forecast alarm card's own bulletin link (ADR 0114).
  // Null before the first fetch lands, in which case the card's sentence
  // keeps pointing at the Forecast page instead.
  forecastWarnings: ForecastWarnings | null
}

const NO_ALARMS: ActiveAlarm[] = []

export const AlarmsDrawer = memo(function AlarmsDrawer({
  alarms: knownAlarms,
  security = null,
  onAcknowledge,
  onSilence,
  rules,
  loading,
  error,
  createRule,
  updateRule,
  deleteRule,
  collisionTuningUrl,
  forecastWarnings,
  onAskMate,
  mateOn = false,
  onOpenMateReview,
}: AlarmsDrawerProps) {
  const alarms = knownAlarms ?? NO_ALARMS
  const timeZone = useVesselStateSelector(selectTimeZone)
  const { entries, refresh: refreshLog } = useAlarmLog(true)
  const { paths: signalKPaths } = useSignalKPaths(true)
  const holders = useAlarmRuleHolders(true)
  const { identifiers: ignoredSensors, ignore: ignoreSensor } = useIgnoredSensors()
  const [ignoringSensor, setIgnoringSensor] = useState<string | null>(null)

  const handleIgnoreSensor = useCallback(async (identifier: string, label: string) => {
    setIgnoringSensor(identifier)
    try {
      await ignoreSensor(identifier)
      toast.success(`Ignoring ${label}`, { description: 'This sensor no longer counts toward the frozen, impossible or silent-source check.' })
    } catch (err) {
      toast.error('Could not ignore this sensor', { description: errorMessage(err) })
    } finally {
      setIgnoringSensor(null)
    }
  }, [ignoreSensor])
  const [draft, setDraft] = useState<AlarmRuleDraft | null>(null)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [formError, setFormError] = useState<string | null>(null)
  const [ackError, setAckError] = useState<string | null>(null)

  // Acknowledging or clearing changes history, so keep the log in step.
  useEffect(() => { void refreshLog() }, [alarms.length, refreshLog])

  // A rule's threshold is stored in SI, same as a gauge binding; this reuses
  // the same path->units lookup the gauge picker already fetches, so a rule
  // row and the edit form can both show the reading in operator units.
  const unitsByPath = useMemo(() => {
    const map = new Map<string, string | undefined>()
    for (const path of signalKPaths) map.set(path.path, alarmUnitForPath(path.path, path.units))
    return map
  }, [signalKPaths])

  // A rule is "firing" when it currently has a live alarm on the board,
  // acknowledged or not (an acknowledged alarm is still live, ADR 0038); the
  // pill ties the rule list back to the Active Alarms tile above it.
  const firingRuleIds = useMemo(() => {
    const ids = new Set<string>()
    for (const alarm of alarms) {
      if (alarm.phase === 'active' || alarm.phase === 'acknowledged') ids.add(alarm.rule_id)
    }
    return ids
  }, [alarms])

  const startCreate = useCallback(() => {
    setEditingId(null)
    setFormError(null)
    setDraft(newAlarmRuleDraft())
  }, [])

  const startEdit = useCallback((rule: AlarmRule) => {
    setEditingId(rule.id)
    setFormError(null)
    // The server owns id and timestamps; the draft carries only editable fields.
    setDraft({
      enabled: rule.enabled,
      item_id: rule.item_id,
      source_group: rule.source_group,
      role: rule.role,
      reading: rule.reading,
      label: rule.label,
      op: rule.op,
      value: rule.value,
      hysteresis: rule.hysteresis,
      dwell_seconds: rule.dwell_seconds,
      stale_after_seconds: rule.stale_after_seconds,
      state: rule.state,
      methods: rule.methods,
      notify: rule.notify,
      escalate_after_seconds: rule.escalate_after_seconds,
      mate_reviews: rule.mate_reviews ?? false,
    })
  }, [])

  const save = useCallback(async () => {
    if (!draft) return
    setFormError(null)
    try {
      if (editingId) {
        await updateRule(editingId, draft)
      } else {
        await createRule(draft)
      }
      setDraft(null)
      setEditingId(null)
    } catch (err) {
      setFormError(errorMessage(err))
    }
  }, [draft, editingId, createRule, updateRule])

  const acknowledge = useCallback(async (ruleId: string) => {
    setAckError(null)
    try {
      await onAcknowledge(ruleId)
    } catch (err) {
      setAckError(errorMessage(err))
    }
  }, [onAcknowledge])

  const silence = useCallback(async (ruleId: string) => {
    setAckError(null)
    try {
      await onSilence(ruleId)
    } catch (err) {
      setAckError(errorMessage(err))
    }
  }, [onSilence])

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-4">
      {security?.set_up && <SecurityAlarmTile status={security} />}
      <Tile title="Active Alarms" icon={<BellRing className="h-3.5 w-3.5 text-gauge-secondary" />}>
        {ackError && (
          <p className="mb-2 text-xs text-destructive">{ackError}</p>
        )}
        {knownAlarms === null ? (
          <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Waiting for the alarm list</p>
        ) : alarms.length === 0 ? (
          <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">All clear</p>
        ) : (
          <div className="flex flex-col gap-2">
            {alarms.map((alarm) => {
              // Raised/acknowledged times and the path are the only "when
              // and where" facts on the card; a missing time is omitted
              // rather than rendered as "--" (formatAlarmTime already
              // returns null for that).
              const raised = formatAlarmTime(alarm.raised_at, timeZone)
              const acked = formatAlarmTime(alarm.acked_at, timeZone)
              const timeParts = [raised && `Raised ${raised}`, acked && `acknowledged ${acked}`, alarmFooterText(alarm)].filter(Boolean)
              const hasMeta = timeParts.length > 0
              // The URL lives on the forecast-warnings payload, not on the
              // alarm (ADR 0114); null for every non-forecast alarm and for
              // a forecast alarm with no currently-active matching
              // bulletin, in which case the sentence keeps its own
              // "Details on the Forecast page." clause.
              const forecastDetailsUrl = forecastWarningDetailsUrl(forecastWarnings, alarm.path)
              // The three sensor-health alarms say what is wrong with each
              // sensor, one line each; they have no count sentence.
              const sensorLines = sensorHealthLines(alarm)
              const conditionSentence = alarmConditionSentence(alarm, { forecastDetailsLinked: forecastDetailsUrl !== null })

              return (
                <div key={alarm.rule_id} className="rounded-md border bg-background/60 px-3 py-3">
                  <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                    <div className="min-w-0">
                      <p className={`wrap-break-word font-display text-lg leading-none sm:truncate ${severityClass(alarm.state)}`}>
                        {alarm.label}
                      </p>
                      {whereLine(alarm) && (
                        <p data-testid="alarm-where" className="mt-1 text-xs text-muted-foreground">
                          {whereLine(alarm)}
                        </p>
                      )}
                      {sensorLines.length > 0 && (
                        <div className="mt-1.5 flex flex-col gap-0.5 text-sm text-foreground/90">
                          {sensorLines.map((line) => (
                            <p key={line.identifier}>{line.text}</p>
                          ))}
                        </div>
                      )}
                      {sensorLines.length === 0 && (conditionSentence !== '' || forecastDetailsUrl) && (
                      <p className="mt-1.5 text-sm text-foreground/90">
                        {conditionSentence}
                        {forecastDetailsUrl && (
                          <>
                            {' '}
                            <a
                              href={forecastDetailsUrl}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="underline underline-offset-2 hover:opacity-80"
                            >
                              View details →
                            </a>
                          </>
                        )}
                      </p>
                      )}
                      {/*
                        The COLREGS "situation + role" line (ADR 0098):
                        what kind of encounter this is and what the rules
                        ask of us. Collision-only, computed live server-side
                        (collision_colregs.go) so the frontend has nothing
                        left to derive -- absent whenever the classifier
                        can't vouch for the geometry (stopped, opening, a
                        missing input), in which case nothing renders here
                        rather than a guess.
                      */}
                      {alarm.encounter && (
                        <p className="mt-1.5 text-sm text-foreground/90">{alarm.encounter}</p>
                      )}
                      {/*
                        The anomaly-detection "why" line (frozen at raise,
                        anomaly_detector.go): what the reading actually was
                        when the alarm fired, e.g. "House bank 96% SoC,
                        28.90 V, charging 42 A". Anomaly-only, absent for
                        every other alarm source, and secondary to the
                        condition sentence above rather than another
                        headline, so it renders muted.
                      */}
                      {alarm.evidence && !isSensorHealthPath(alarm.path) && !isQuietItemAlarm(alarm) && (
                        <p className="mt-1.5 text-xs text-muted-foreground">{alarm.evidence}</p>
                      )}
                      {/*
                        "Ignore this sensor" (the frozen/impossible/silent-
                        source count alarms only): each offending path or
                        $source named in the evidence line above gets its
                        own small action, so a sensor known to be dead (a
                        broken exhaust sender) stops counting toward the
                        check without touching a settings file.
                      */}
                      {ignorableSensors(alarm).filter((sensor) => !ignoredSensors.includes(sensor.identifier)).length > 0 && (
                        <div className="mt-1.5 flex flex-wrap gap-1.5">
                          {ignorableSensors(alarm).filter((sensor) => !ignoredSensors.includes(sensor.identifier)).map((sensor) => (
                            <Button
                              key={sensor.identifier}
                              type="button"
                              size="sm"
                              variant="outline"
                              className="h-6 gap-1 px-2 text-xs"
                              disabled={ignoringSensor === sensor.identifier}
                              onClick={() => void handleIgnoreSensor(sensor.identifier, sensor.label)}
                              aria-label={`Ignore ${sensor.label}`}
                            >
                              Ignore {sensor.label}
                            </Button>
                          ))}
                        </div>
                      )}
                      {alarm.mate_review && <MateReviewLine review={alarm.mate_review} onOpen={onOpenMateReview} />}
                      {hasMeta && (
                        <p className="mt-1 truncate text-xs text-muted-foreground">
                          {timeParts.join(' · ')}
                        </p>
                      )}
                      {/*
                        A collision alarm's CPA/TCPA thresholds live in the
                        AIS Target Prioritizer plugin, not in a Helmcentral
                        rule, so the card points at the one place they can
                        actually be changed (ADR 0090). No other bus
                        producer has a tuning page to send anyone to, so
                        only collision alarms get this link.
                      */}
                      {alarm.rule_id.startsWith(COLLISION_ALARM_RULE_PREFIX) && collisionTuningUrl && (
                        <a
                          href={collisionTuningUrl}
                          target="_blank"
                          rel="noreferrer"
                          className="mt-1.5 inline-block rounded-sm border px-2 py-1 text-xs hover:bg-muted"
                        >
                          Adjust thresholds in AIS Target Prioritizer
                        </a>
                      )}
                    </div>
                    {/*
                      The pill describes state (still live after silencing or
                      acknowledging); it does not replace the actions. SignalK
                      reports per notification which of those it still
                      offers, so the buttons render independently, driven
                      only by can_silence/can_acknowledge. An acknowledged
                      alarm already gets both false from the server, so no
                      special-casing is needed to hide them there (ADR 0038:
                      silencing is not acknowledging, and the drawer renders
                      exactly what the server advertises).

                      Below sm this sits in its own row under the text
                      instead of squeezing it into a narrow column (a phone
                      at 390px was truncating the headline to a few
                      characters and wrapping the sentence word by word).
                    */}
                    <div className="flex min-w-0 shrink-0 flex-wrap items-center gap-2 sm:flex-col sm:items-end sm:gap-1">
                      <span className={`text-[10px] uppercase tracking-[0.16em] ${severityClass(alarm.state)}`}>
                        {alarm.state}
                      </span>
                      {alarm.phase === 'acknowledged' ? (
                        <span className="rounded-xs border px-1.5 py-0.5 text-[10px] uppercase tracking-[0.16em] text-muted-foreground">
                          Acknowledged · still live
                        </span>
                      ) : alarm.silenced ? (
                        <span className="rounded-xs border px-1.5 py-0.5 text-[10px] uppercase tracking-[0.16em] text-muted-foreground">
                          Silenced · still live
                        </span>
                      ) : null}
                      <div className="flex min-w-0 flex-wrap items-center gap-2">
                        {onAskMate && !isSecurityAlarm(alarm.rule_id) && (
                          <Button
                            size="sm"
                            variant="ghost"
                            aria-label={`Ask Mate about ${alarm.label}`}
                            onClick={() => onAskMate(`Why did ${alarm.label} go off?`, { newConversation: true, alarm: { id: alarm.rule_id, title: alarm.label } })}
                          >
                            <Sparkles className="h-3.5 w-3.5" />
                            <span className="hidden sm:inline">Ask Mate</span>
                          </Button>
                        )}
                        {alarm.can_silence && (
                          <Button size="sm" variant="ghost" onClick={() => void silence(alarm.rule_id)}>
                            Silence
                          </Button>
                        )}
                        {alarm.can_acknowledge && (
                          <Button size="sm" variant="outline" onClick={() => void acknowledge(alarm.rule_id)}>
                            Acknowledge
                          </Button>
                        )}
                        {alarm.ignorable && (
                          <StopShowingAlarm kind={alarm.path.replace(/^notifications\./, '')} title={alarm.label} />
                        )}
                      </div>
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </Tile>

      <Tile
        title="Rules"
        icon={<TriangleAlert className="h-3.5 w-3.5 text-gauge-secondary" />}
        titleExtra={
          <button type="button" className={tilePillButtonClass} onClick={startCreate}>
            <Plus className="size-3.5" /> Add Rule
          </button>
        }
      >
        {error && <p className="mb-2 text-xs text-destructive">{error}</p>}
        {loading ? (
          <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">Loading…</p>
        ) : rules.length === 0 ? (
          <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">
            No rules configured
          </p>
        ) : (
          <div className="flex flex-col gap-4">
            {/* Grouped by the domain segment already in the path (electrical,
                environment, radar, ...) rather than a second taxonomy the
                operator would have to maintain; see lib/alarm-rules-view. */}
            {groupRulesByDomain(rules).map((group) => (
              <div key={group.domain}>
                <p className="mb-1.5 text-[10px] uppercase tracking-[0.16em] text-muted-foreground">{group.domain}</p>
                <div className="flex flex-col gap-2">
                  {group.rules.map((rule) => (
                    <RuleRow
                      key={rule.id}
                      rule={rule}
                      unit={unitsByPath.get(rule.path)}
                      firing={firingRuleIds.has(rule.id)}
                      onEdit={startEdit}
                      onDelete={(id) => void deleteRule(id)}
                    />
                  ))}
                </div>
              </div>
            ))}
          </div>
        )}

        {draft && (
          <RuleForm
            key={editingId ?? 'new'}
            draft={draft}
            error={formError}
            isEditing={editingId !== null}
            unitsByPath={unitsByPath}
            holders={holders}
            needsItem={editingId !== null && rules.find((r) => r.id === editingId)?.needs_item === true}
            itemName={editingId !== null ? rules.find((r) => r.id === editingId)?.item_name : undefined}
            mateOn={mateOn}
            onChange={setDraft}
            onCancel={() => { setDraft(null); setEditingId(null); setFormError(null) }}
            onSave={() => void save()}
          />
        )}
      </Tile>

      <Tile title="History" icon={<BellRing className="h-3.5 w-3.5 text-gauge-secondary" />}>
        {entries.length === 0 ? (
          <p className="text-xs uppercase tracking-[0.16em] text-muted-foreground">No alarms recorded</p>
        ) : (
          <div className="flex flex-col gap-1">
            {entries.slice(0, 25).map((entry) => (
              <div key={entry.id} className="flex min-w-0 items-baseline justify-between gap-3 border-b py-1 last:border-b-0">
                <span className="min-w-0 truncate text-xs">
                  <span className={severityClass(entry.state)}>{entry.state}</span>
                  {' · '}
                  {entry.label}
                  {entry.source === 'signalk' && (
                    <span className="ml-1 text-[10px] uppercase tracking-[0.16em] text-muted-foreground">signalk</span>
                  )}
                </span>
                <span className="flex shrink-0 items-center gap-1 text-xs tabular-nums text-muted-foreground">
                  {formatTime(entry.raised_at, timeZone)}
                  {entry.cleared_at ? ' → cleared' : ''}
                  {onAskMate && !isSecurityAlarm(entry.rule_id) && (
                    <Button
                      size="icon"
                      variant="ghost"
                      className="-my-2.5"
                      aria-label={`Ask Mate about ${entry.label}`}
                      title="Ask Mate about this"
                      onClick={() => onAskMate(`Why did ${entry.label} go off?`, { newConversation: true, alarm: { id: entry.id, title: entry.label } })}
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                    </Button>
                  )}
                </span>
              </div>
            ))}
          </div>
        )}
      </Tile>
    </div>
  )
})

/**
 * The line-2 condition text for a rule row: what it watches, what clears
 * it, how long it must hold, its severity, and finally its path. The path
 * is the last segment (in its own font-display span) because two derived
 * rules can share a label ("RPM" per engine) and the path is the only
 * thing on the row that tells them apart.
 */
function RuleCondition({ rule, unit }: { rule: AlarmRule; unit?: string }) {
  if (rule.op === 'stale') {
    return (
      <>
        no data for {rule.stale_after_seconds}s · <span className={severityClass(rule.state)}>{rule.state}</span>
        {' · '}<span className="font-display">{rule.path || 'watches nothing'}</span>
      </>
    )
  }

  let line = `${rule.op} ${formatAlarmReading(rule.value, unit)}`

  // Only above/below have a clear point; equal/notEqual clear the instant
  // the value stops matching, so there is nothing extra to say.
  if (rule.hysteresis > 0 && (rule.op === 'above' || rule.op === 'below')) {
    const clear = rule.op === 'below' ? rule.value + rule.hysteresis : rule.value - rule.hysteresis
    line += ` · clears at ${formatAlarmReading(clear, unit)}`
  }

  if (rule.dwell_seconds > 0) {
    line += ` · for ${formatDwell(rule.dwell_seconds)}`
  }

  return (
    <>
      {line} · <span className={severityClass(rule.state)}>{rule.state}</span>
      {' · '}<span className="font-display">{rule.path || 'watches nothing'}</span>
    </>
  )
}

interface RuleRowProps {
  rule: AlarmRule
  unit?: string
  firing: boolean
  onEdit: (rule: AlarmRule) => void
  onDelete: (id: string) => void
}

function RuleRow({ rule, unit, firing, onEdit, onDelete }: RuleRowProps) {
  // Delete confirms inline rather than as a modal, so a mis-tap on the trash
  // icon isn't the fastest way to lose a rule (Thaler & Sunstein 2008).
  const [pendingDelete, setPendingDelete] = useState(false)

  const rowClassName = `flex min-w-0 items-center justify-between gap-3 rounded-md border bg-background/60 px-3 py-2 ${firing ? 'border-amber-300' : ''}`

  if (pendingDelete) {
    return (
      <div className={rowClassName}>
        <p className="min-w-0 truncate text-sm">
          Delete {rule.label}?{firing ? ' It is firing now.' : ''}
        </p>
        <div className="flex shrink-0 gap-2">
          <Button size="sm" variant="ghost" onClick={() => setPendingDelete(false)}>Keep</Button>
          <Button size="sm" className="bg-red-600 text-white hover:bg-red-700" onClick={() => onDelete(rule.id)}>
            Delete rule
          </Button>
        </div>
      </div>
    )
  }

  return (
    <div className={rowClassName}>
      <div className="min-w-0">
        {/* The label truncates on its own; the marks sit beside it and wrap
            below on a phone, so a long label never hides them. */}
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          <p className="min-w-0 max-w-full truncate text-sm">{rule.label}</p>
          {!rule.enabled && (
            <span className="shrink-0 text-[10px] uppercase tracking-[0.16em] text-muted-foreground">Disabled</span>
          )}
          {rule.derived && (
            <span className="shrink-0 text-[10px] uppercase tracking-[0.16em] text-muted-foreground">
              {rule.id.startsWith(TANK_ALARM_RULE_PREFIX) ? 'From the tank levels' : 'From a gauge zone'}
            </span>
          )}
          {rule.needs_item && (
            <span className="shrink-0 text-[10px] uppercase tracking-[0.16em] text-amber-600 dark:text-amber-400">Choose its item</span>
          )}
          {firing && (
            <span className="shrink-0 rounded-xs bg-amber-100 px-1.5 py-0.5 text-[10px] uppercase tracking-[0.16em] text-amber-700">
              firing
            </span>
          )}
        </div>
        <p className="wrap-break-word text-xs text-muted-foreground">
          <RuleCondition rule={rule} unit={unit} />
        </p>
      </div>
      {/* A derived rule is edited by editing the gauge zone it comes from, so
          offering controls that would only 400 is worse than offering none. */}
      {rule.derived ? (
        <span className="shrink-0 text-[10px] uppercase tracking-[0.16em] text-muted-foreground">
          {rule.id.startsWith(TANK_ALARM_RULE_PREFIX) ? 'Edit on the tank' : 'Edit on the gauge'}
        </span>
      ) : (
        <div className="flex shrink-0 gap-1">
          <Button size="sm" variant="ghost" onClick={() => onEdit(rule)} aria-label={`Edit ${rule.label}`}>
            <Pencil className="size-3.5" />
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setPendingDelete(true)} aria-label={`Delete ${rule.label}`}>
            <Trash2 className="size-3.5" />
          </Button>
        </div>
      )}
    </div>
  )
}

/** What Mate made of an alarm: a link to the review with its first sentence, or why there is none. */
function MateReviewLine({ review, onOpen }: { review: AlarmMateReview; onOpen?: (conversationId: string) => void }) {
  if (review.state === 'running') {
    return <p className="mt-1.5 text-xs text-muted-foreground">Mate is reviewing this</p>
  }
  if (review.state === 'failed') {
    return <p className="mt-1.5 text-xs text-muted-foreground">Mate's review failed: {review.problem}</p>
  }
  const cost = runCostLabel({ cost_usd: review.cost_usd ?? null, cost_known: review.cost_known })
  return (
    <p className="mt-1.5 text-sm text-foreground/90">
      <a
        href={formatAppLocation({ panel: 'assistant', conversationId: review.conversation_id ?? null }, { firstPageId: null })}
        className="inline-flex items-center gap-1 underline underline-offset-2 hover:opacity-80"
        onClick={(e) => {
          if (!onOpen || !review.conversation_id) return
          e.preventDefault()
          onOpen(review.conversation_id)
        }}
      >
        <Sparkles className="h-3.5 w-3.5" aria-hidden />
        Mate reviewed this
      </a>
      {review.summary && <> · {review.summary}</>}
      {cost && <span className="ml-1 text-xs text-muted-foreground">{cost}</span>}
    </p>
  )
}

interface RuleFormProps {
  draft: AlarmRuleDraft
  error: string | null
  isEditing: boolean
  unitsByPath: Map<string, string | undefined>
  holders: AlarmRuleHolders
  /** The rule was stored before alarms followed equipment: its item is still to be chosen. */
  needsItem: boolean
  /** The name of the item the rule being edited watches; holders lists only items with a source. */
  itemName?: string
  mateOn: boolean
  onChange: (draft: AlarmRuleDraft) => void
  onCancel: () => void
  onSave: () => void
}

const WATCHES_VESSEL = 'vessel'

/** The key of one source of one item: an item that holds two is listed twice. */
function holderKey(id: string, group: string | undefined): string {
  return `${id}:${group ?? ''}`
}

/** The holder entry for an item's source group; with no group, the item's only (or first) entry. */
function holderFor(holders: AlarmRuleHolders, id: string | undefined, group: string | undefined): AlarmHolderItem | undefined {
  if (!id) return undefined
  const entries = holders.items.filter((item) => item.id === id)
  return (group ? entries.find((item) => item.source_group === group) : undefined) ?? (group ? undefined : entries[0])
}

/** The select's value for what a draft watches. */
function watchesValue(draft: AlarmRuleDraft, holders: AlarmRuleHolders): string {
  if (draft.role) return `role:${draft.role}`
  if (draft.item_id === ALARM_VESSEL_ITEM_ID) return WATCHES_VESSEL
  if (!draft.item_id) return ''
  // A draft with no group yet watches the item's first source.
  return `item:${holderKey(draft.item_id, draft.source_group ?? holderFor(holders, draft.item_id, undefined)?.source_group)}`
}

/** The draft with what it watches changed; a role names no item, an item carries its source group. */
function withWatches(draft: AlarmRuleDraft, value: string, holders: AlarmRuleHolders): AlarmRuleDraft {
  const next = { ...draft, item_id: undefined, source_group: undefined, role: undefined } as AlarmRuleDraft
  if (value.startsWith('role:')) return { ...next, role: value.slice('role:'.length) }
  if (value.startsWith('item:')) {
    const [id, group] = value.slice('item:'.length).split(':')
    return { ...next, item_id: id, source_group: group || holderFor(holders, id, undefined)?.source_group }
  }
  return { ...next, item_id: ALARM_VESSEL_ITEM_ID }
}

interface WatchedTarget {
  kind: 'vessel' | 'item' | 'role'
  /** The SignalK path the draft reads now, '' when it reads nothing. */
  path: string
  /** Why it reads nothing, in the operator's words. */
  problem?: string
}

/** "an AC meter", "a temperature sensor", "a tank source": what an item that lost a source no longer has. */
function lostSourceWords(group: string | undefined): string {
  if (group !== undefined && isExtraGroup(group)) {
    const extra = SOURCE_KIND_NOUNS[group as SourceKind]
    return `${/^[AEIOU]/.test(extra) ? 'an' : 'a'} ${extra}`
  }
  const noun = SOURCE_KIND_NOUNS[group as SourceKind]
  return noun ? `a ${noun} source` : 'that source'
}

function watchedTarget(draft: AlarmRuleDraft, holders: AlarmRuleHolders, itemName?: string): WatchedTarget {
  if (draft.role) {
    const role = holders.roles.find((r) => r.role === draft.role)
    const item = holderFor(holders, role?.item_id, role?.source_group)
    if (!role?.item_id) {
      return { kind: 'role', path: '', problem: `${role?.label ?? 'This role'} is not chosen, so this alarm watches nothing. Choose one under Settings, SignalK, Roles.` }
    }
    if (!item?.source) return { kind: 'role', path: '', problem: `${role.item_name ?? 'The chosen item'} has no SignalK source, so this alarm watches nothing.` }
    return { kind: 'role', path: draft.reading ? `${item.source}.${draft.reading}` : '' }
  }
  if (!draft.item_id || draft.item_id === ALARM_VESSEL_ITEM_ID) return { kind: 'vessel', path: draft.reading }
  const item = holderFor(holders, draft.item_id, draft.source_group)
  // The item still holds other sources, but not the one this rule is on.
  if (!item && holders.items.some((i) => i.id === draft.item_id)) {
    return { kind: 'item', path: '', problem: `${itemName ?? 'This item'} no longer has ${lostSourceWords(draft.source_group)}, so this alarm watches nothing.` }
  }
  if (!item?.source) {
    return { kind: 'item', path: '', problem: 'This item has no SignalK source, so this alarm watches nothing. Give it one on its equipment page.' }
  }
  return { kind: 'item', path: draft.reading ? `${item.source}.${draft.reading}` : '' }
}

function RuleForm({ draft, error, isEditing, unitsByPath, holders, needsItem, itemName, mateOn, onChange, onCancel, onSave }: RuleFormProps) {
  const set = <K extends keyof AlarmRuleDraft>(key: K, value: AlarmRuleDraft[K]) =>
    onChange({ ...draft, [key]: value })

  const isStale = draft.op === 'stale'
  // An item with no source is not listed to watch, but a rule already on it
  // must still show it, not the first option the select falls back to.
  const itemMissingFromHolders = Boolean(draft.item_id)
    && !draft.role
    && draft.item_id !== ALARM_VESSEL_ITEM_ID
    && holderFor(holders, draft.item_id, draft.source_group) === undefined
  // Two items of one name are told apart by their source, e.g. both engines.
  // An item that holds two sources is listed once per source, so it is
  // labelled once and each entry adds its own group ("Generator · AC meter").
  const itemLabels = labelEquipmentList(
    holders.items
      .filter((item, index) => holders.items.findIndex((other) => other.id === item.id) === index)
      .map((item) => ({ id: item.id, name: item.name, alias: null, location: item.source ?? null })),
  )
  const itemLabel = (id: string | undefined, fallback: string): string => {
    const label = id ? itemLabels.get(id) : undefined
    return label ? joinEquipmentLabel(label) : fallback
  }
  const holderLabel = (item: AlarmHolderItem): string => {
    const base = itemLabel(item.id, item.name)
    return item.group_label ? `${base} · ${item.group_label}` : base
  }
  const watched = watchedTarget(draft, holders, itemName)
  const unit = unitsByPath.get(watched.path)
  const hasUnit = typeof unit === 'string' && unit.trim() !== ''

  // Advanced starts open only when the rule already departs from the plain
  // defaults (an operator editing a tuned rule should see the tuning), never
  // just because a rule is being edited, since most rules never touch these three.
  const [advancedOpen, setAdvancedOpen] = useState(() => {
    const defaults = newAlarmRuleDraft()
    return draft.hysteresis !== defaults.hysteresis
      || draft.dwell_seconds !== defaults.dwell_seconds
      || draft.escalate_after_seconds !== defaults.escalate_after_seconds
  })

  return (
    <div className="mt-3 rounded-md border bg-background/60 p-3">
      <div className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="alarm-label">Label</FieldLabel>
          <Input id="alarm-label" value={draft.label} onChange={(e) => set('label', e.target.value)} placeholder="House bank low" />
        </Field>
        <Field>
          <FieldLabel htmlFor="alarm-watches">Watches</FieldLabel>
          <select
            id="alarm-watches"
            className="h-9 w-full rounded-md border bg-transparent px-3 text-sm"
            value={watchesValue(draft, holders)}
            onChange={(e) => onChange(withWatches(draft, e.target.value, holders))}
          >
            {needsItem && <option value="">Choose an item</option>}
            <option value={WATCHES_VESSEL}>{holders.vessel.name} (depth, wind and other readings no item owns)</option>
            {(holders.items.length > 0 || itemMissingFromHolders) && (
              <optgroup label="Equipment">
                {itemMissingFromHolders && (
                  <option value={`item:${holderKey(draft.item_id ?? '', draft.source_group)}`}>{itemName ?? 'This item'}</option>
                )}
                {holders.items.map((item) => (
                  <option key={holderKey(item.id, item.source_group)} value={`item:${holderKey(item.id, item.source_group)}`}>{holderLabel(item)}</option>
                ))}
              </optgroup>
            )}
            {holders.roles.length > 0 && (
              <optgroup label="Whichever item is chosen as">
                {holders.roles.map((role) => (
                  <option key={role.role} value={`role:${role.role}`}>
                    {role.item_name ? `${role.label} (${itemLabel(role.item_id, role.item_name)})` : `${role.label} (none chosen)`}
                  </option>
                ))}
              </optgroup>
            )}
          </select>
        </Field>
        <Field>
          <FieldLabel htmlFor="alarm-reading">Reading</FieldLabel>
          <Input
            id="alarm-reading"
            {...identifierInputProps}
            value={draft.reading}
            onChange={(e) => set('reading', e.target.value)}
            placeholder={watched.kind === 'vessel' ? 'environment.depth.belowTransducer' : 'currentLevel'}
          />
          <p className="text-xs text-muted-foreground">
            {watched.kind === 'vessel'
              ? 'The full SignalK path.'
              : 'What to read on it, such as currentLevel. It follows the item if its source changes.'}
          </p>
          {watched.problem && (
            <p role="status" className="text-xs text-amber-600 dark:text-amber-400">{watched.problem}</p>
          )}
          {needsItem && !watched.problem && (
            <p role="status" className="text-xs text-amber-600 dark:text-amber-400">
              This alarm was saved before alarms followed equipment. Choose the item it watches.
            </p>
          )}
        </Field>
        <Field>
          <FieldLabel htmlFor="alarm-op">Condition</FieldLabel>
          <select
            id="alarm-op"
            className="h-9 w-full rounded-md border bg-transparent px-3 text-sm"
            value={draft.op}
            onChange={(e) => set('op', e.target.value as AlarmOperator)}
          >
            {ALARM_OPERATORS.map((op) => <option key={op} value={op}>{op}</option>)}
          </select>
        </Field>
        {isStale ? (
          <Field>
            <FieldLabel htmlFor="alarm-stale">No data for (seconds)</FieldLabel>
            <Input
              id="alarm-stale"
              type="number"
              value={draft.stale_after_seconds}
              onChange={(e) => set('stale_after_seconds', Number(e.target.value))}
            />
          </Field>
        ) : (
          <Field>
            <FieldLabel htmlFor="alarm-value">{hasUnit ? `Threshold (${unit})` : 'Threshold'}</FieldLabel>
            <Input id="alarm-value" type="number" step="any" value={draft.value} onChange={(e) => set('value', Number(e.target.value))} />
            {hasUnit && (
              <p className="text-xs text-muted-foreground">= {formatAlarmReading(draft.value, unit)}</p>
            )}
          </Field>
        )}
        <Field>
          <FieldLabel htmlFor="alarm-state">Severity</FieldLabel>
          <select
            id="alarm-state"
            className="h-9 w-full rounded-md border bg-transparent px-3 text-sm"
            value={draft.state}
            onChange={(e) => set('state', e.target.value as AlarmRuleDraft['state'])}
          >
            {RAISABLE_ALARM_STATES.map((state) => <option key={state} value={state}>{state}</option>)}
          </select>
        </Field>
      </div>

      <button
        type="button"
        className="mt-3 text-xs uppercase tracking-[0.16em] text-muted-foreground"
        aria-expanded={advancedOpen}
        onClick={() => setAdvancedOpen((open) => !open)}
      >
        Advanced
      </button>

      {advancedOpen && (
        <div className="mt-2 grid gap-3 sm:grid-cols-2">
          {!isStale && (
            <Field>
              <FieldLabel htmlFor="alarm-hysteresis">Deadband</FieldLabel>
              <Input
                id="alarm-hysteresis"
                type="number"
                step="any"
                value={draft.hysteresis}
                onChange={(e) => set('hysteresis', Number(e.target.value))}
              />
              <p className="text-xs text-muted-foreground">How far back past the threshold before it clears.</p>
            </Field>
          )}
          <Field>
            <FieldLabel htmlFor="alarm-dwell">Must hold for (seconds)</FieldLabel>
            <Input
              id="alarm-dwell"
              type="number"
              value={draft.dwell_seconds}
              onChange={(e) => set('dwell_seconds', Number(e.target.value))}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="alarm-escalate">Escalate after (seconds, 0 = never)</FieldLabel>
            <Input
              id="alarm-escalate"
              type="number"
              value={draft.escalate_after_seconds}
              onChange={(e) => set('escalate_after_seconds', Number(e.target.value))}
            />
          </Field>
        </div>
      )}

      <div className="mt-3">
        <ChoiceCheckbox label="Enabled" checked={draft.enabled} onCheckedChange={(on) => set('enabled', on)} />
        {/* With Mate off the switch can only be turned off: the setting stays visible, and nothing can be switched on that would not run. */}
        <ChoiceCheckbox
          id="alarm-mate-reviews"
          label="Mate reviews it"
          details={
            mateOn
              ? "When this alarm goes off, Mate reads what the reading has been doing, writes a short review and sends the first sentence to this alarm's channels. Each review is billed by your model provider, and this alarm is reviewed at most once an hour."
              : "Mate is off, so it won't review this"
          }
          checked={draft.mate_reviews ?? false}
          disabled={!mateOn && !draft.mate_reviews}
          onCheckedChange={(on) => set('mate_reviews', on)}
        />
      </div>


      {error && <FieldError className="mt-2">{error}</FieldError>}

      <div className="mt-3 flex justify-end gap-2">
        <Button size="sm" variant="ghost" onClick={onCancel}>Cancel</Button>
        <Button size="sm" onClick={onSave}>{isEditing ? 'Save Rule' : 'Create Rule'}</Button>
      </div>
    </div>
  )
}
