import { List, Text } from '@mantine/core';
import { outcome, secretOutcomes, type MovePlan } from '@/lib/vhostMove';

/** The body of the notice after a save that moved the flow. */
export function moveSummary(plan: MovePlan) {
  const secrets = secretOutcomes(plan);
  if (plan.items.length === 0 && secrets.length === 0) {
    return <Text size="sm">None of its connections or secrets were in {plan.from}.</Text>;
  }
  return (
    <List size="sm" spacing={2}>
      {plan.items.map((it) => <List.Item key={`${it.kind}:${it.id}`}>{outcome(it, plan)}</List.Item>)}
      {secrets.map((line) => <List.Item key={line}>{line}</List.Item>)}
    </List>
  );
}
