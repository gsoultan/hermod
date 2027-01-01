import { memo } from 'react';
import { Position, type NodeProps } from '@xyflow/react';
import { Badge } from '@mantine/core';
import { IconAlertTriangle, IconHandStop, IconWorldCog } from '@tabler/icons-react';
import { stepList } from '@/components/workflow/Transformation/configs/browser-robot/robotSteps';
import { BaseNode, BranchOutputs, TargetHandle } from './BaseNode';

/**
 * The browser_robot node. Its outputs are the branches the engine names
 * (node.go BranchDone and BranchRejected). Like the AI agent, what the canvas
 * must make obvious is that it can pause a record for a person, or submit with
 * nobody looking.
 */
const BrowserRobotNodeImpl = ({ id, data, selected }: NodeProps) => {
  const goal = data.mode === 'goal';
  const { steps } = stepList(data.steps);
  const submits = goal || steps.some((s) => s.submit);
  const approve = data.requireApproval !== false && data.requireApproval !== 'false';

  const badge = (
    <>
      <Badge size="xs" variant="outline" color="grape">
        {goal ? 'AI goal' : steps.length === 1 ? '1 step' : `${steps.length} steps`}
      </Badge>
      {submits && approve && (
        <Badge size="xs" variant="light" color="yellow" leftSection={<IconHandStop size={10} />}>
          Waits for approval
        </Badge>
      )}
      {submits && !approve && (
        <Badge size="xs" variant="light" color="red" leftSection={<IconAlertTriangle size={10} />}>
          Submits unreviewed
        </Badge>
      )}
    </>
  );

  return (
    <BaseNode id={id} type="Browser Robot" color="grape" icon={IconWorldCog} data={data} selected={selected} badge={badge}>
      <TargetHandle position={Position.Left} color="grape" />
      <BranchOutputs nodeId={id} branches={[
        { id: 'done', label: 'Done', color: 'green' },
        { id: 'rejected', label: 'Rejected', color: 'red' },
      ]} />
    </BaseNode>
  );
};

export const BrowserRobotNode = memo(BrowserRobotNodeImpl);
BrowserRobotNode.displayName = 'BrowserRobotNode';
