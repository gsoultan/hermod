import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MantineProvider } from '@mantine/core'
import { ReactFlowProvider } from '@xyflow/react'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { BrowserRobotConfig } from '@/components/workflow/Transformation/configs/browser-robot/BrowserRobotConfig'
import { NODE_TYPE_CONFIGS } from '@/components/workflow/Transformation/configs/registry'
import { AgentRunDetails } from '@/components/workflow/AgentTranscript/AgentRunDetails'
import { RobotRunDetails } from '@/components/workflow/RobotRun/RobotRunDetails'
import { StepPictures } from '@/components/workflow/RobotRun/StepPictures'
import { withoutRobotState } from '@/components/workflow/RobotRun/robotRun'
import { rendersNodeEditor } from '@/pages/workflows/WorkflowEditor/components/nodeEditorSurfaces'
import { canvasNodeTypes } from '@/pages/workflows/WorkflowEditor/components/FlowCanvas'
import { BrowserRobotNode } from '@/pages/workflows/WorkflowEditor/nodes/BrowserRobotNode'

let saved: Record<string, any> = {}

function Harness({ initial }: { initial: Record<string, any> }) {
  const [config, setConfig] = useState(initial)
  return (
    <BrowserRobotConfig
      config={config}
      nodeId="r1"
      updateNodeConfig={(_id: string, patch: any) => setConfig((c: any) => (saved = { ...c, ...patch }))}
    />
  )
}

const show = (ui: React.ReactNode) => render(<MantineProvider>{ui}</MantineProvider>)
const renderConfig = (initial: Record<string, any>) => {
  saved = initial
  return show(<Harness initial={initial} />)
}
const step = (i: number) => within(screen.getByRole('group', { name: `Step ${i}` }))

const PNG = 'data:image/jpeg;base64,AAAA'

describe('Browser Robot settings', () => {
  it('is the editor and the canvas node for a browser_robot', () => {
    expect(NODE_TYPE_CONFIGS.browser_robot).toBe(BrowserRobotConfig)
    expect(rendersNodeEditor('browser_robot')).toBe(true)
    expect(canvasNodeTypes.browser_robot).toBe(BrowserRobotNode)
  })

  it('builds steps, moves them and removes them', async () => {
    const user = userEvent.setup()
    renderConfig({ allowedHosts: ['a.example.com'] })
    expect(screen.getByText(/Add at least one step/)).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Add step' }))
    await user.click(screen.getByRole('button', { name: 'Add step' }))
    await user.type(step(2).getByLabelText(/Element/), '#save')
    await user.click(step(2).getByLabelText(/This step submits/))
    expect(saved.steps).toEqual([{ action: 'goto' }, { action: 'click', selector: '#save', submit: true }])
    expect(step(2).getByText('Needs approval')).toBeTruthy()

    await user.click(screen.getByRole('button', { name: 'Move step 2 up' }))
    expect(saved.steps.map((s: any) => s.action)).toEqual(['click', 'goto'])
    await user.click(screen.getByRole('button', { name: 'Remove step 1' }))
    expect(saved.steps).toEqual([{ action: 'goto' }])
  })

  // requireApproval is off only when it says false, so the form must write
  // that and warn.
  it('says so when it submits without asking', async () => {
    const user = userEvent.setup()
    renderConfig({ allowedHosts: ['a'], steps: [{ action: 'click', selector: '#a', submit: true }] })
    expect(screen.queryByText('The robot submits without asking anyone first.')).toBeNull()
    await user.click(screen.getByRole('switch', { name: /Ask a person before submitting/ }))
    expect(saved.requireApproval).toBe(false)
    expect(screen.getByText('The robot submits without asking anyone first.')).toBeTruthy()
  })

  // The robot looks at a page that changes, so it keeps no answers.
  it('offers no answer cache in goal mode', () => {
    renderConfig({ mode: 'goal', provider: 'ollama' })
    expect(screen.getByText('Limits & timeout')).toBeInTheDocument()
    expect(screen.queryByText('Answer cache')).not.toBeInTheDocument()
  })

  it('imports a recording: steps, websites, and what to check', async () => {
    const user = userEvent.setup()
    const { container } = renderConfig({ allowedHosts: ['a.example.com'] })
    const file = new File([JSON.stringify({ steps: [
      { type: 'navigate', url: 'https://b.example.com/' },
      { type: 'change', value: 'secret-pass', selectors: [['#pwd']] },
    ] })], 'r.json', { type: 'application/json' })
    await user.upload(container.querySelector('input[type=file]') as HTMLInputElement, file)
    expect(await screen.findByText(/Passwords were left out/)).toBeTruthy()
    expect(saved.allowedHosts).toEqual(['a.example.com', 'b.example.com'])
    expect(saved.steps).toHaveLength(2)
    expect(JSON.stringify(saved)).not.toContain('secret-pass')
  })

  it('drops the submit mark from sign-in steps, which the engine refuses there', async () => {
    const user = userEvent.setup()
    renderConfig({ allowedHosts: ['a'], steps: [{ action: 'click', selector: '#a', submit: true }] })
    await user.click(screen.getByRole('combobox', { name: 'How it works' }))
    await user.click(await screen.findByRole('option', { name: 'Let a model work towards a goal', hidden: true }))
    expect(saved.mode).toBe('goal')
    expect(saved.steps).toEqual([{ action: 'click', selector: '#a' }])
    expect(screen.getByRole('group', { name: 'Sign-in step 1' })).toBeTruthy()
    expect(screen.queryByLabelText(/This step submits/)).toBeNull()
  })
})

describe('Browser Robot on the canvas', () => {
  const node = (data: any) => show(
    <ReactFlowProvider><BrowserRobotNode {...({ id: 'n', data, selected: false } as any)} /></ReactFlowProvider>,
  )
  it('shows when it pauses for a person and when it submits unreviewed', () => {
    const steps = [{ action: 'click', selector: '#a', submit: true }]
    const a = node({ label: 'R', steps })
    expect(screen.getByText('Waits for approval')).toBeTruthy()
    a.unmount()
    node({ label: 'R', steps, requireApproval: false })
    expect(screen.getByText('Submits unreviewed')).toBeTruthy()
  })
})

describe('a robot run', () => {
  const data = {
    order_id: 7,
    browser_robot_run: {
      status: 'awaiting_approval', mode: 'steps',
      entries: [
        { step: 1, kind: 'step', action: 'goto', title: 'Open https://a.example.com/', ms: 120 },
        { step: 2, kind: 'approval_requested', action: 'click', title: 'Click "Save"' },
      ],
    },
    browser_robot_pending: {
      action: 'Click "Save"', url: 'https://a.example.com/new', title: 'New order', picture: PNG, then: ['Click "Pay"'],
      filled: [{ field: 'Email', value: 'ann@example.com' }, { field: 'Password', value: '••••' }],
    },
    _browser_robot_state: '{"print":"x"}',
  }

  it('shows a reviewer what will be sent', () => {
    show(<RobotRunDetails data={data} />)
    expect(screen.getByText('The browser robot wants to submit')).toBeTruthy()
    expect(screen.getByText('Approving also lets it: Click "Pay"')).toBeTruthy()
    const table = within(screen.getByRole('table', { name: 'What the robot filled in' }))
    expect(table.getByText('ann@example.com')).toBeTruthy()
    expect(screen.getByAltText('The page the robot wants to submit').getAttribute('src')).toBe(PNG)
    expect(within(screen.getByRole('list', { name: 'What the robot did' })).getAllByRole('listitem')).toHaveLength(2)
  })

  // Its outline is a transcript's, so it also showed as "AI agent run".
  it('is not taken for an AI agent run', () => {
    const { container } = show(<AgentRunDetails data={data} />)
    expect(container.textContent).not.toContain('AI agent run')
  })

  it('leaves its own bookkeeping out of the raw data', () => {
    expect(Object.keys(withoutRobotState(data))).toEqual(['order_id', 'browser_robot_run'])
  })

  // A picture comes with the message: an address there would have the
  // reviewer's browser fetch whatever it names.
  it('draws only pictures that are in the data', async () => {
    show(<StepPictures pictures={[{ label: 'Open', image: PNG }, { label: 'Bad', image: 'https://evil.example/x.png' }]} />)
    const open = screen.getAllByRole('button')
    expect(open).toHaveLength(1)
    await userEvent.setup().click(open[0])
    expect(await screen.findByAltText('The page after: Open')).toBeTruthy()
  })
})
