import { ScrollArea, type ScrollAreaProps } from '@mantine/core';
import type { CSSProperties } from 'react';

/**
 * A scroll area that takes the rest of a flex container and scrolls whatever does
 * not fit in it. In a row, the same holds for min-width.
 *
 * `<ScrollArea style={{ flex: 1 }}>` looks like it does this and does not. A
 * flex item will not shrink below its content unless it has min-height: 0, so
 * with a long list the scroll area grows to the list's full height, has
 * nothing to scroll, and an ancestor's overflow: hidden cuts the list off
 * part way through a row. That is how the Last run panel lost every step past
 * the canvas frame. Always reach for this rather than spelling the flex out:
 * a source guard (fillScrollArea.test.ts) fails on the hand-written form.
 *
 * The column it sits in needs a height of its own, from a fixed size or from a
 * flex or grid parent that has one, and every flex item between that height
 * and this one needs min-height: 0 or overflow: hidden too.
 */
export function FillScrollArea({ style, ...props }: ScrollAreaProps) {
  return <ScrollArea {...props} style={[FILL, style]} />;
}

const FILL: CSSProperties = { flex: '1 1 0', minHeight: 0, minWidth: 0 };
