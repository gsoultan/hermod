/**
 * A small area chart of recent readings, under a figure. It has no axes and
 * no labels: the figure above it carries the number, this carries the shape.
 */
export function Sparkline({ points, color = 'var(--mantine-primary-color-filled)', label }: { points: number[]; color?: string; label?: string }) {
  if (points.length < 2) return <svg className="hermod-spark" aria-hidden viewBox="0 0 200 28" />;
  const w = 200;
  const h = 28;
  const max = Math.max(...points);
  const min = Math.min(...points);
  const xy = points.map((p, i) => [i * (w / (points.length - 1)), h - 3 - ((p - min) / (max - min || 1)) * (h - 6)]);
  const d = xy.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(1)} ${y.toFixed(1)}`).join(' ');
  return (
    <svg className="hermod-spark" viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" role={label ? 'img' : undefined} aria-label={label} aria-hidden={label ? undefined : true}>
      <path d={`${d} L${w} ${h} L0 ${h}Z`} fill={color} opacity={0.08} />
      <path d={d} fill="none" stroke={color} strokeWidth={1.5} vectorEffect="non-scaling-stroke" />
    </svg>
  );
}
