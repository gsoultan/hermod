/**
 * What is wrong with a JSON field of the panmail sink, in the user's words,
 * or '' when nothing is. The sink parses these when it is built
 * (`parseFieldTemplates`, `newWhatsAppPlan`) and refuses the save, so saying it
 * beside the field is the same news, earlier.
 */
export function jsonShapeProblem(raw: string | undefined, shape: 'object' | 'array'): string {
  if (!raw || !raw.trim()) return '';
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return 'This is not valid JSON yet.';
  }
  if (shape === 'array') {
    return Array.isArray(parsed) ? '' : 'Buttons must be a JSON array, like [{"index":"0","type":"url","value":"{{.code}}"}].';
  }
  return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
    ? ''
    : 'This must be a JSON object, like {"order":"{{.id}}"}.';
}

/** The template values, one per line, as the factory reads them (`templateValues`). */
export function templateValues(raw: string | undefined): string[] {
  const trimmed = (raw ?? '').replace(/\r\n/g, '\n').replace(/[\n ]+$/, '');
  return trimmed.trim() ? trimmed.split('\n') : [];
}
