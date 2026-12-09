import { Paper, Text } from '@mantine/core';
import type { ReactNode } from 'react';

/** A titled card on the Tuning tab: a heading, one line on what it is, then the content. */
export function TuningSection({ id, title, lede, children, bare }: {
  id: string; title: string; lede: string; children: ReactNode;
  /** Content that brings its own cards, so a second border around them would only box them in twice. */
  bare?: boolean;
}) {
  return (
    <section aria-labelledby={id}>
      <div className="hermod-section hermod-tuning-head">
        <h2 id={id}>{title}</h2>
        <Text className="hermod-tuning-lede">{lede}</Text>
      </div>
      {bare ? children : <Paper withBorder radius={10} className="hermod-tuning-card">{children}</Paper>}
    </section>
  );
}
