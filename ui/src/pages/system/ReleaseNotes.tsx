import { Anchor, Box, Text } from '@mantine/core';
import { parseReleaseNotes, type NoteLine } from './releaseNotes';

function LinkOf({ line }: { line: NoteLine }) {
  if (!line.link) return null;
  return <> <Anchor href={line.link.url} target="_blank" rel="noreferrer" inherit>{line.link.label}</Anchor></>;
}

/** A release's notes as headings and a list, not the raw Markdown GitHub sends. */
export function ReleaseNotes({ notes }: { notes: string }) {
  const lines = parseReleaseNotes(notes);
  const out: React.ReactNode[] = [];
  let items: NoteLine[] = [];
  const flush = () => {
    if (items.length === 0) return;
    out.push(
      <Box component="ul" key={`ul-${out.length}`} m={0} pl={18}>
        {items.map((l, i) => <Text component="li" size="sm" key={i}>{l.text}<LinkOf line={l} /></Text>)}
      </Box>,
    );
    items = [];
  };
  lines.forEach((l, i) => {
    if (l.kind === 'item') { items.push(l); return; }
    flush();
    out.push(l.kind === 'heading'
      ? <Text key={i} size="sm" fw={600} mt={out.length ? 'xs' : 0}>{l.text}</Text>
      : <Text key={i} size="sm" c="dimmed">{l.text}<LinkOf line={l} /></Text>);
  });
  flush();
  return <Box style={{ overflowWrap: 'anywhere' }}>{out}</Box>;
}
