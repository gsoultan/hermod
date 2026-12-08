/** One line of a release's notes, read from the Markdown GitHub generates. */
export interface NoteLine {
  kind: 'heading' | 'item' | 'text';
  text: string;
  /** The pull request or comparison the line names, as a short link. */
  link?: { label: string; url: string };
}

const URL_AT_END = /\s*(?:in\s+)?(https?:\/\/\S+)\s*$/;
const BY_AUTHOR = /\s+by\s+@[\w-]+\s*$/;

function shortLabel(url: string): string {
  const pull = url.match(/\/pull\/(\d+)/);
  if (pull) return `#${pull[1]}`;
  const compare = url.match(/\/compare\/(.+)$/);
  if (compare) return compare[1];
  return url.replace(/^https?:\/\//, '');
}

function withLink(text: string): Pick<NoteLine, 'text' | 'link'> {
  const m = text.match(URL_AT_END);
  if (!m) return { text: text.replace(BY_AUTHOR, '') };
  const rest = text.slice(0, m.index).replace(BY_AUTHOR, '').replace(/\*\*/g, '').replace(/:\s*$/, '').trim();
  return { text: rest, link: { label: shortLabel(m[1]), url: m[1] } };
}

/**
 * GitHub's generated notes ("## What's Changed", "* change by @who in URL")
 * as headings and items, so the Updates page does not show raw Markdown.
 */
export function parseReleaseNotes(notes: string): NoteLine[] {
  const lines: NoteLine[] = [];
  for (const raw of notes.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line) continue;
    const heading = line.match(/^#{1,6}\s+(.*)$/);
    if (heading) { lines.push({ kind: 'heading', text: heading[1].trim() }); continue; }
    const item = line.match(/^[*-]\s+(.*)$/);
    if (item) { lines.push({ kind: 'item', ...withLink(item[1]) }); continue; }
    lines.push({ kind: 'text', ...withLink(line) });
  }
  return lines;
}
