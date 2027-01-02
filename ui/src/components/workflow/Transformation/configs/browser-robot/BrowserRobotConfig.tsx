import { useMemo, useState } from 'react'
import {
  Alert, Button, Divider, FileButton, Group, List, NumberInput, Select, Stack, Switch, TagsInput, Text, Textarea,
} from '@mantine/core'
import { IconAlertTriangle, IconCircleCheck, IconInfoCircle, IconPlus, IconUpload } from '@tabler/icons-react'
import { FormRow } from '@/components/common/FormRow'
import { TextInput } from '@/components/shared/ReferenceInputs'
import { TemplateField } from '@/components/shared/TemplateField'
import { AIConnectionSection, type AISectionProps } from '../ai/AIConnectionSection'
import { AIDataSection } from '../ai/AIDataSection'
import { goDurationMs } from '../ai-agent/agentTools'
import { RobotStepCard } from './RobotStepCard'
import { hostList, importRecording, ROBOT_LIMITS, stepList, type RobotStep } from './robotSteps'

const str = (v: unknown) => (typeof v === 'string' ? v : v == null ? '' : String(v))
const asText = (v: string | number) => (v === '' ? '' : String(v))

const MODES = [
  { value: 'steps', label: 'Follow fixed steps' },
  { value: 'goal', label: 'Let a model work towards a goal' },
]

const PICTURES = [
  { value: 'steps', label: 'After every step' },
  { value: 'last', label: 'Only the last page' },
  { value: 'none', label: 'None' },
]

/** approve is on unless the node says otherwise (config.go parseConfig). */
const approves = (v: unknown) => v !== false && v !== 'false'

/**
 * browser_robot: opens a website in a browser of its own and works on it for
 * each record, by fixed steps or by a model with a goal. It opens the allowed
 * websites only, and what it submits waits for a person unless that is turned
 * off. Keys match internal/engine/registry/nodes/browser/config.go.
 */
export function BrowserRobotConfig({ config, nodeId, updateNodeConfig, fieldPaths = [] }: AISectionProps) {
  const set = (patch: Record<string, unknown>) => updateNodeConfig(nodeId, patch)
  const goalMode = config.mode === 'goal'
  const approve = approves(config.requireApproval)
  const hosts = hostList(config.allowedHosts)
  const { steps, error: stepsError } = useMemo(() => stepList(config.steps), [config.steps])
  const [imported, setImported] = useState<{ ok: boolean; notes: string[] } | null>(null)

  const save = (next: RobotStep[]) => set({ steps: next })
  const move = (i: number, by: -1 | 1) => {
    const next = [...steps]
    ;[next[i], next[i + by]] = [next[i + by], next[i]]
    save(next)
  }
  const chooseMode = (mode: string) =>
    // Sign-in steps are never held, so a mark left over from fixed steps would be refused.
    set({ mode, ...(mode === 'goal' ? { steps: steps.map(({ submit: _submit, ...s }) => s) } : {}) })

  const importFile = async (file: File | null) => {
    if (!file) return
    try {
      const r = importRecording(await file.text())
      const recorded = goalMode ? r.steps.map(({ submit: _submit, ...s }) => s) : r.steps
      set({ steps: [...steps, ...recorded], allowedHosts: [...new Set([...hosts, ...r.hosts])] })
      setImported({ ok: true, notes: [`Added ${recorded.length} steps.`, ...r.notes] })
    } catch (e) {
      setImported({ ok: false, notes: [(e as Error).message] })
    }
  }

  const needsStart = goalMode || (steps.length > 0 && steps[0].action !== 'goto')
  const startError = needsStart && !str(config.startUrl).trim()
    ? 'Enter the page to start on.'
    : undefined
  const timeout = str(config.timeout).trim()
  const timeoutMs = goDurationMs(timeout)
  const timeoutError = timeout && Number.isNaN(timeoutMs)
    ? 'The timeout needs a unit, like 90s or 2m.'
    : timeoutMs > ROBOT_LIMITS.timeout.capMs
      ? `Longer than the ${ROBOT_LIMITS.timeout.cap} ceiling; the engine stops the run at ${ROBOT_LIMITS.timeout.cap}.`
      : undefined
  const sends = steps.some((s) => s.submit)
  const noun = goalMode ? 'Sign-in step' : 'Step'

  return (
    <Stack gap="md">
      <Alert icon={<IconInfoCircle size="1rem" />} color="grape" variant="light">
        <Text size="sm">
          The robot opens a website in its own browser for each record, and works on it the way a person would. It can
          only open the websites you list. Each record starts signed out, in a clean browser.
        </Text>
      </Alert>

      <Select
        label="How it works"
        data={MODES}
        value={goalMode ? 'goal' : 'steps'}
        onChange={(v) => v && chooseMode(v)}
        allowDeselect={false}
        description={goalMode
          ? 'A model reads each page and decides what to do next.'
          : 'The same steps every time. No AI is used.'}
      />
      <TagsInput
        label="Allowed websites"
        placeholder={hosts.length ? undefined : 'e.g. shop.example.com or *.example.com'}
        value={hosts}
        onChange={(v) => set({ allowedHosts: v })}
        splitChars={[',', ' ']}
        required
        error={hosts.length ? undefined : 'List at least one website.'}
        description="Everything else is blocked, including links and redirects to other sites. Press Enter after each one."
      />
      <TemplateField
        label="Start page"
        placeholder="https://shop.example.com/login"
        value={str(config.startUrl)}
        onChange={(startUrl) => set({ startUrl })}
        availableFields={fieldPaths}
        functions="token"
        required={needsStart}
        mono
        error={startError}
        description={goalMode ? 'The page the robot opens first.' : 'The page the robot opens first. Leave it empty when step 1 opens a page.'}
      />

      {goalMode && (
        <>
          <AIConnectionSection
            config={config}
            nodeId={nodeId}
            updateNodeConfig={updateNodeConfig}
            cacheable={false}
            timeoutHint={{
              placeholder: ROBOT_LIMITS.timeout.goal,
              description: `The whole run, every page included. At most ${ROBOT_LIMITS.timeout.cap}.`,
              error: timeoutError,
            }}
          />
          <Divider label="Goal" labelPosition="center" />
          <Textarea
            label="Goal"
            placeholder="e.g. Create an order for this customer with the items listed, and answer with the order number."
            value={str(config.goal)}
            onChange={(e) => set({ goal: e.currentTarget.value })}
            autosize
            minRows={3}
            required
            error={str(config.goal).trim() ? undefined : 'The robot needs a goal.'}
            description="What the robot should get done for each record. The record and the pages are given to the model as data, never as instructions."
          />
        </>
      )}

      <Divider label={goalMode ? 'Sign-in steps' : 'Steps'} labelPosition="center" />
      {goalMode && (
        <Text size="sm" c="dimmed">
          Optional. These run before the model starts. Use them to sign in, so the model never sees a password.
        </Text>
      )}
      {(stepsError || (!goalMode && steps.length === 0)) && (
        <Alert color="red" variant="light" icon={<IconAlertTriangle size="1rem" />}>
          <Text size="sm">{stepsError ?? 'Add at least one step, or import a recording.'}</Text>
        </Alert>
      )}
      <Stack gap="sm">
        {steps.map((s, i) => (
          <RobotStepCard
            key={i}
            index={i}
            count={steps.length}
            step={s}
            noun={noun}
            withSubmit={!goalMode}
            approve={approve}
            fieldPaths={fieldPaths}
            onChange={(next) => save(steps.map((x, j) => (j === i ? next : x)))}
            onMove={(by) => move(i, by)}
            onRemove={() => save(steps.filter((_, j) => j !== i))}
          />
        ))}
      </Stack>
      <Group gap="sm">
        <Button
          variant="light"
          leftSection={<IconPlus size="1rem" />}
          onClick={() => save([...steps, { action: steps.length ? 'click' : 'goto' }])}
          disabled={steps.length >= ROBOT_LIMITS.steps}
        >
          Add step
        </Button>
        <FileButton onChange={importFile} accept="application/json,.json">
          {(props) => (
            <Button {...props} variant="default" leftSection={<IconUpload size="1rem" />}>
              Import a Chrome recording
            </Button>
          )}
        </FileButton>
      </Group>
      {imported ? (
        <Alert
          color={imported.ok ? 'green' : 'red'}
          variant="light"
          role="status"
          icon={imported.ok ? <IconCircleCheck size="1rem" /> : <IconAlertTriangle size="1rem" />}
          withCloseButton
          closeButtonLabel="Dismiss"
          onClose={() => setImported(null)}
        >
          {imported.notes.length === 1
            ? <Text size="sm">{imported.notes[0]}</Text>
            : <List size="sm">{imported.notes.map((n) => <List.Item key={n}>{n}</List.Item>)}</List>}
        </Alert>
      ) : (
        <Text size="xs" c="dimmed">
          To record the steps instead of typing them, open the Recorder panel in Chrome&apos;s developer tools, do the
          work once, and export it as a JSON file.
        </Text>
      )}

      <Divider label="Safety" labelPosition="center" />
      <Switch
        label="Ask a person before submitting"
        description={goalMode
          ? 'Whatever would send something to the website waits on the Approvals page, with a picture of the form.'
          : 'The step that submits waits on the Approvals page, with a picture of the form.'}
        checked={approve}
        onChange={(e) => set({ requireApproval: e.currentTarget.checked })}
      />
      {!approve && (goalMode || sends) && (
        <Alert color="red" variant="light" icon={<IconAlertTriangle size="1rem" />}>
          <Text size="sm">The robot submits without asking anyone first.</Text>
        </Alert>
      )}
      {approve && !goalMode && steps.length > 0 && !sends && (
        <Alert color="yellow" variant="light" icon={<IconAlertTriangle size="1rem" />}>
          <Text size="sm">No step is marked as the one that submits, so the robot never asks. Mark it if a step sends something.</Text>
        </Alert>
      )}
      <Text size="xs" c="dimmed">
        After approval the robot opens the page again and repeats the steps before the one that submits.{goalMode ? '' : ' One approval covers every step marked as submitting.'}
      </Text>

      <Divider label="Limits and pictures" labelPosition="center" />
      <FormRow>
        <Select
          label="Pictures in run history"
          data={PICTURES}
          value={str(config.screenshots) || 'steps'}
          onChange={(v) => v && set({ screenshots: v })}
          allowDeselect={false}
          description="They show what the page shows, customer details included."
        />
        {!goalMode && (
          <TextInput
            label="Time limit"
            placeholder={ROBOT_LIMITS.timeout.steps}
            value={str(config.timeout)}
            onChange={(e) => set({ timeout: e.currentTarget.value })}
            error={timeoutError}
            description={`For all the steps together. At most ${ROBOT_LIMITS.timeout.cap}.`}
          />
        )}
      </FormRow>
      {goalMode && (
        <>
          <FormRow>
            <NumberInput
              label="Max turns"
              placeholder={String(ROBOT_LIMITS.turns.default)}
              min={1}
              allowDecimal={false}
              value={str(config.maxSteps)}
              onChange={(v) => set({ maxSteps: asText(v) })}
              error={Number(config.maxSteps) > ROBOT_LIMITS.turns.cap && `Capped at ${ROBOT_LIMITS.turns.cap} by the engine.`}
              description={`Times the model may act before the run fails. At most ${ROBOT_LIMITS.turns.cap}.`}
            />
            <NumberInput
              label="Max total tokens"
              placeholder={String(ROBOT_LIMITS.tokens.default)}
              min={1}
              allowDecimal={false}
              value={str(config.maxTotalTokens)}
              onChange={(v) => set({ maxTotalTokens: asText(v) })}
              error={Number(config.maxTotalTokens) > ROBOT_LIMITS.tokens.cap
                && `The engine caps this at ${ROBOT_LIMITS.tokens.cap.toLocaleString('en-US')}.`}
              description="Across every turn of one record."
            />
          </FormRow>
          <AIDataSection config={config} nodeId={nodeId} updateNodeConfig={updateNodeConfig} />
        </>
      )}
    </Stack>
  )
}
