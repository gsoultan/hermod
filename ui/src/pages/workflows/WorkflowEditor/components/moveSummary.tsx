import { List, Text } from '@mantine/core';
import { outcome, type MovePlan } from '@/lib/vhostMove';

/** The body of the notice after a save that moved the flow. */
export function moveSummary(plan: MovePlan) {
  if (plan.items.length === 0) {
    return <Text size="sm">None of its connections were in {plan.from}.</Text>;
  }
  return (
    <List size="sm" spacing={2}>
      {plan.items.map((it) => <List.Item key={`${it.kind}:${it.id}`}>{outcome(it, plan)}</List.Item>)}
    </List>
  );
}
