export const getAllKeys = (obj: any, prefix = ''): string[] => {
  if (!obj || typeof obj !== 'object' || obj === null) return [];
  return Object.keys(obj).reduce((acc: string[], key: string) => {
    const path = prefix ? `${prefix}.${key}` : key;
    acc.push(path);
    if (obj[key] && typeof obj[key] === 'object' && !Array.isArray(obj[key])) {
      acc.push(...getAllKeys(obj[key], path));
    }
    return acc;
  }, []);
};

export interface FieldInfo {
  path: string;
  type: string;
  /** The step that adds this field, when it is not in the record itself: a continuing sink's answer. */
  from?: string;
}

export const getAllFieldsWithTypes = (obj: any, prefix = ''): FieldInfo[] => {
  if (!obj || typeof obj !== 'object' || obj === null) return [];
  return Object.keys(obj).reduce((acc: FieldInfo[], key: string) => {
    const path = prefix ? `${prefix}.${key}` : key;
    const value = obj[key];
    let type: string = typeof value;
    if (value === null) type = 'null';
    else if (Array.isArray(value)) type = 'array';
    
    acc.push({ path, type });
    
    if (value && typeof value === 'object' && !Array.isArray(value)) {
      acc.push(...getAllFieldsWithTypes(value, path));
    }
    return acc;
  }, []);
};

export const getValByPath = (obj: any, path: string) => {
  if (!path) return undefined;
  
  // Handle basic path without special characters efficiently
  if (!path.includes('#') && !path.includes('|') && !path.includes('*') && !path.includes('?') && !path.includes('(')) {
    return path.split('.').reduce((acc, part) => {
      if (acc && typeof acc === 'string' && (acc.startsWith('{') || acc.startsWith('['))) {
        try {
          acc = JSON.parse(acc);
        } catch {}
      }
      return acc && acc[part];
    }, obj);
  }

  // Fallback to basic dot notation for anything else in simulation
  // gjson and sjson support much more complex syntax that would require a full library to match perfectly.
  return path.split('.').reduce((acc, part) => {
    return acc && acc[part];
  }, obj);
};

// Simple template resolver mirroring backend ResolveTemplate for UI simulation
// Replaces tokens like {{.field.path}} with values from the payload. Also supports
// calling basic expressions inside {{ ... }} by delegating to parseAndEvaluate when it
// detects a function call (has parentheses at the end).
export const resolveTemplateStr = (tpl: string, source: any): string => {
  if (!tpl || typeof tpl !== 'string' || tpl.indexOf('{{') === -1) return String(tpl ?? '');
  let out = tpl;
  const re = /\{\{\s*([^}]+)\s*\}\}/g;
  out = out.replace(re, (_m, inner: string) => {
    const expr = String(inner || '').trim();
    try {
      // Function call (ends with ')') → evaluate
      if (expr.endsWith(')')) {
        const val = parseAndEvaluate(expr, source);
        return val == null ? '' : String(val);
      }
      // Path reference (optionally starting with '.')
      const p = expr.startsWith('.') ? expr.slice(1) : expr;
      const v = getValByPath(source, p);
      return v == null ? '' : String(v);
    } catch {
      return '';
    }
  });
  return out;
};

export const setValByPath = (obj: any, path: string, val: any) => {
  if (!path || !obj) return;
  const parts = path.split('.');
  const last = parts.pop()!;
  let target = obj;

  for (let i = 0; i < parts.length; i++) {
    const part = parts[i];
    
    // Support array append syntax (-1) from sjson
    if (part === '-1' && Array.isArray(target)) {
      // This is slightly tricky for setValByPath when -1 is in the middle
      // but sjson usually uses -1 at the end or to append to an array.
      // If it's in the middle, we assume the user wants to append an object/array.
      const newObj = {};
      target.push(newObj);
      target = newObj;
      continue;
    }

    const nextPart = i + 1 < parts.length ? parts[i+1] : last;
    const isNextNumber = !isNaN(Number(nextPart)) || nextPart === '-1';

    if (!target[part] || typeof target[part] !== 'object') {
      target[part] = isNextNumber ? [] : {};
    }
    target = target[part];
  }

  if (last === '-1' && Array.isArray(target)) {
    target.push(val);
  } else {
    target[last] = val;
  }
};

export const parseAndEvaluate = (expr: string, source: any): any => {
  expr = expr.trim();
  if (!expr) return null;

  // Check for function call
  if (expr.endsWith(')')) {
    let openParen = -1;
    let parenCount = 0;
    for (let i = expr.length - 1; i >= 0; i--) {
      if (expr[i] === ')') parenCount++;
      else if (expr[i] === '(') {
        parenCount--;
        if (parenCount === 0) {
          openParen = i;
          break;
        }
      }
    }

    if (openParen > 0) {
      const funcName = expr.substring(0, openParen).trim();
      const isFunc = /^[a-zA-Z0-9_]+$/.test(funcName);
      if (isFunc) {
        const argsStr = expr.substring(openParen + 1, expr.length - 1);
        const args = parseArgs(argsStr);
        const evaluatedArgs = args.map(arg => parseAndEvaluate(arg, source));
        return callFunction(funcName, evaluatedArgs);
      }
    }
  }

  // String literals
  if ((expr.startsWith('"') && expr.endsWith('"')) || (expr.startsWith("'") && expr.endsWith("'"))) {
    return expr.substring(1, expr.length - 1);
  }

  // Source reference
  if (expr.startsWith('source.')) {
    return getValByPath(source, expr.substring(7));
  }

  // Numbers
  if (!isNaN(Number(expr)) && expr !== '') {
    return Number(expr);
  }

  return expr;
};

const parseArgs = (argsStr: string): string[] => {
  const args: string[] = [];
  let current = '';
  let parenCount = 0;
  let inQuotes = false;
  let quoteChar = '';

  for (let i = 0; i < argsStr.length; i++) {
    const c = argsStr[i];
    if ((c === '"' || c === "'") && (i === 0 || argsStr[i - 1] !== '\\')) {
      if (!inQuotes) {
        inQuotes = true;
        quoteChar = c;
      } else if (c === quoteChar) {
        inQuotes = false;
      }
      current += c;
    } else if (!inQuotes && c === '(') {
      parenCount++;
      current += c;
    } else if (!inQuotes && c === ')') {
      parenCount--;
      current += c;
    } else if (!inQuotes && parenCount === 0 && c === ',') {
      args.push(current.trim());
      current = '';
    } else {
      current += c;
    }
  }
  if (current.trim() || args.length > 0) {
    args.push(current.trim());
  }
  return args;
};

const toBool = (val: any): boolean => {
  if (val === null || val === undefined) return false;
  if (typeof val === 'boolean') return val;
  if (typeof val === 'string') {
    const s = val.toLowerCase();
    if (['true', '1', 'yes', 'on'].includes(s)) return true;
    if (['false', '0', 'no', 'off'].includes(s)) return false;
  }
  if (typeof val === 'number') return val !== 0;
  return !!val;
};

const callFunction = (name: string, args: any[]): any => {
  switch (name.toLowerCase()) {
    case 'lower': return String(args[0] || '').toLowerCase();
    case 'upper': return String(args[0] || '').toUpperCase();
    case 'trim': return String(args[0] || '').trim();
    case 'replace': return String(args[0] || '').split(String(args[1] || '')).join(String(args[2] || ''));
    case 'concat': return args.join('');
    case 'substring': {
      const s = String(args[0] || '');
      const start = Number(args[1]) || 0;
      const end = args[2] !== undefined ? Number(args[2]) : s.length;
      return s.substring(start, end);
    }
    case 'date_format': {
      const dateStr = String(args[0] || '');
      // const toFormat = String(args[1] || ''); // Not used in simple fallback
      // Simple JS date formatting (won't match Go exactly but gives a preview)
      try {
        const d = new Date(dateStr);
        if (isNaN(d.getTime())) return dateStr;
        return d.toISOString().split('T')[0]; // Simple fallback for preview
      } catch { return dateStr; }
    }
    case 'coalesce': return args.find(a => a !== null && a !== undefined && a !== '');
    case 'now': return new Date().toISOString();
    case 'hash': return '[HASH]';
    case 'add': return (Number(args[0]) || 0) + (Number(args[1]) || 0);
    case 'sub': return (Number(args[0]) || 0) - (Number(args[1]) || 0);
    case 'mul': return (Number(args[0]) || 0) * (Number(args[1]) || 0);
    case 'div': return (Number(args[1]) || 0) !== 0 ? (Number(args[0]) || 0) / (Number(args[1]) || 0) : 0;
    case 'abs': return Math.abs(Number(args[0]) || 0);
    case 'floor': return Math.floor(Number(args[0]) || 0);
    case 'ceil': return Math.ceil(Number(args[0]) || 0);
    case 'len': return [...String(args[0] ?? '')].length;
    case 'normalize_space': return String(args[0] ?? '').trim().split(/\s+/).filter(Boolean).join(' ');
    case 'round': {
      const v = Number(args[0]) || 0;
      const precision = Number(args[1]) || 0;
      const ratio = Math.pow(10, precision);
      return Math.round(v * ratio) / ratio;
    }
    case 'and': return args.every(a => toBool(a));
    case 'or': return args.some(a => toBool(a));
    case 'not': return !toBool(args[0]);
    case 'if': return toBool(args[0]) ? args[1] : args[2];
    case 'eq': return String(args[0]) === String(args[1]);
    case 'gt': {
      const v1 = Number(args[0]);
      const v2 = Number(args[1]);
      if (!isNaN(v1) && !isNaN(v2)) return v1 > v2;
      return String(args[0]) > String(args[1]);
    }
    case 'lt': {
      const v1 = Number(args[0]);
      const v2 = Number(args[1]);
      if (!isNaN(v1) && !isNaN(v2)) return v1 < v2;
      return String(args[0]) < String(args[1]);
    }
    case 'contains': return String(args[0] || '').includes(String(args[1] || ''));
    case 'toint': return Math.floor(Number(args[0]) || 0);
    case 'tofloat': return Number(args[0]) || 0;
    case 'tostring': return String(args[0]);
    case 'tobool': return toBool(args[0]);
    default: return null;
  }
};

export interface Condition {
  field: string;
  operator: string;
  value: any;
}

// matchesCondition is the client-side twin of the engine's EvaluateConditions
// (pkg/infra/evaluator/evaluator.go). The Test button, the filter preview and
// the switch preview all run it, so when the two disagree the preview lies —
// the user tunes a condition until the editor says it matches, then ships
// something that does not. matchesConditionParity.test.ts transcribes the Go
// table; change one side and it fails.

// The aliases stored configs and the API use. The dropdowns only ever write the
// symbols, but a workflow built through the API can carry either, and the
// engine accepts both — so a config using `gt` previewed as a flat "no match"
// while running correctly.
const CONDITION_OPERATOR_ALIASES: Record<string, string> = {
  eq: '=', neq: '!=', gt: '>', gte: '>=', lt: '<', lte: '<=',
};

// Go's ToFloat64 converts a number or a numeric string and nothing else.
// `Number()` is far more willing: it turns null, '', false and [] all into 0,
// which made an absent field compare greater than -1 here and not in the
// engine.
const conditionNumber = (v: any): number | null => {
  if (typeof v === 'number') return Number.isFinite(v) ? v : null;
  if (typeof v !== 'string') return null;
  const s = v.trim();
  if (s === '') return null;
  const n = Number(s);
  return Number.isNaN(n) ? null : n;
};

// Go's stringify. A number renders the way JSON renders it, which is what
// String() already does; null and undefined render as empty. A composite
// renders as JSON with its keys sorted, because Go sorts map keys when it
// marshals — without the sort the two sides disagree on any object with more
// than one key.
const conditionText = (v: any): string => {
  if (v === null || v === undefined) return '';
  if (typeof v === 'string') return v;
  if (typeof v !== 'object') return String(v);

  const sortKeys = (x: any): any => {
    if (Array.isArray(x)) return x.map(sortKeys);
    if (x && typeof x === 'object') {
      const out: Record<string, any> = {};
      for (const k of Object.keys(x).sort()) out[k] = sortKeys(x[k]);
      return out;
    }
    return x;
  };
  try {
    return JSON.stringify(sortKeys(v)) ?? String(v);
  } catch {
    return String(v);
  }
};

// RFC1123 is the one format in the engine's ToTime list whose lexicographic
// order is not its chronological order — it leads with the weekday name, so
// "Fri, ..." sorts before "Mon, ...". The ISO-ish formats need no help: they
// are zero-padded and big-endian, so comparing their text already orders them
// correctly, the way the engine's time comparison does.
const RFC1123_SHAPE = /^[A-Z][a-z]{2}, \d{2} [A-Z][a-z]{2} \d{4} /;
const rfc1123Millis = (v: any): number | null => {
  if (typeof v !== 'string' || !RFC1123_SHAPE.test(v.trim())) return null;
  const t = Date.parse(v.trim());
  return Number.isNaN(t) ? null : t;
};

// Two spellings of one number are one number. The engine checks exact text
// first and only then compares numerically, and only when the *field* is a
// number — so a string identifier keeps string equality and "007" does not
// start equalling "7".
const conditionNumbersEqual = (fieldVal: any, val: any): boolean => {
  if (typeof fieldVal !== 'number') return false;
  const v2 = conditionNumber(val);
  return v2 !== null && fieldVal === v2;
};

// The engine's EvaluateField: a call or a source.<path> is evaluated, anything
// else is a path. A condition on lower(source.status) compares the lowered
// value, not the value of a field named after the expression.
const conditionFieldValue = (payload: any, field: string): any => {
  const f = String(field ?? '');
  if (f.startsWith('source.') || (f.includes('(') && f.endsWith(')'))) return parseAndEvaluate(f, payload);
  return getValByPath(payload, f);
};

export const matchesCondition = (payload: any, cond: Condition): boolean => {
  const fieldVal = conditionFieldValue(payload, cond.field);
  const rawOp = cond.operator || '=';
  const op = CONDITION_OPERATOR_ALIASES[rawOp] ?? rawOp;
  // Resolve value templates (e.g., {{.after.id}} or {{upper(source.name)}})
  const rawVal = cond.value as any;
  const val = typeof rawVal === 'string' && rawVal.includes('{{') ? resolveTemplateStr(rawVal, payload) : rawVal;

  const s1 = conditionText(fieldVal);
  const s2 = conditionText(val);

  if (op === '>' || op === '>=' || op === '<' || op === '<=') {
    let v1 = conditionNumber(fieldVal);
    let v2 = conditionNumber(val);
    if (v1 === null || v2 === null) {
      // Not numbers. Dates next, then fall through to the text comparison the
      // engine also falls through to.
      v1 = rfc1123Millis(fieldVal);
      v2 = rfc1123Millis(val);
    }
    if (v1 !== null && v2 !== null) {
      switch (op) {
        case '>': return v1 > v2;
        case '>=': return v1 >= v2;
        case '<': return v1 < v2;
        case '<=': return v1 <= v2;
      }
    }
    switch (op) {
      case '>': return s1 > s2;
      case '>=': return s1 >= s2;
      case '<': return s1 < s2;
      case '<=': return s1 <= s2;
    }
  }

  switch (op) {
    case '=': return s1 === s2 || conditionNumbersEqual(fieldVal, val);
    case '!=': return !(s1 === s2 || conditionNumbersEqual(fieldVal, val));
    case 'contains': return s1.includes(s2);
    case 'not_contains': return !s1.includes(s2);
    case 'regex': {
      try { return new RegExp(s2).test(s1); } catch { return false; }
    }
    case 'not_regex': {
      try { return !new RegExp(s2).test(s1); } catch { return false; }
    }
    default: return false;
  }
};

export interface SimulationResult {
  output: any;
  metadata: {
    isFiltered: boolean;
    filterReason?: string;
    matchedLabel?: string;
  };
}

export const simulateTransformation = (transType: string, data: any, inputPayload: any): SimulationResult => {
  const result: SimulationResult = {
    output: inputPayload ? JSON.parse(JSON.stringify(inputPayload)) : null,
    metadata: { isFiltered: false }
  };

  if (!inputPayload) return result;
  
  try {
    if (transType === 'mask' && data.field) {
       const val = String(getValByPath(result.output, data.field) || '');
       let masked = "****";
       if (data.maskType === 'email') {
          const parts = val.split('@');
          masked = parts.length === 2 ? (parts[0].length > 1 ? parts[0][0] + "****@" + parts[1] : "*@" + parts[1]) : "****";
       } else if (data.maskType === 'partial' && val.length > 4) {
          masked = val.substring(0, 2) + "****" + val.substring(val.length - 2);
       }
       setValByPath(result.output, data.field, masked);
    } else if (transType === 'mapping' && data.field && data.mapping) {
       const fieldValRaw = getValByPath(result.output, data.field);
       const val = String(fieldValRaw || '');
       let mapping = data.mapping;
       if (typeof mapping === 'string') {
         try { mapping = JSON.parse(mapping); } catch { mapping = {}; }
       }
       
       const mappingType = data.mappingType || 'exact';
       if (mappingType === 'range') {
         const numVal = Number(fieldValRaw);
         if (!isNaN(numVal)) {
           for (const [k, v] of Object.entries(mapping)) {
             if (k.includes('-')) {
               const [low, high] = k.split('-').map(Number);
               if (numVal >= low && numVal <= high) {
                 setValByPath(result.output, data.field, v);
                 break;
               }
             } else if (k.endsWith('+')) {
               const low = Number(k.replace('+', ''));
               if (numVal >= low) {
                 setValByPath(result.output, data.field, v);
                 break;
               }
             }
           }
         }
       } else if (mappingType === 'regex') {
         for (const [k, v] of Object.entries(mapping)) {
           try {
             const re = new RegExp(k);
             if (re.test(val)) {
               setValByPath(result.output, data.field, v);
               break;
             }
           } catch {}
         }
       } else {
         if (mapping && mapping[val] !== undefined) {
            setValByPath(result.output, data.field, mapping[val]);
         }
       }
    } else if (transType === 'filter_data' || transType === 'condition' || transType === 'validate') {
       let conditions: any[] = [];
       if (data.conditions) {
         try {
           conditions = typeof data.conditions === 'string' ? JSON.parse(data.conditions) : data.conditions;
         } catch { conditions = []; }
       }
       
       if (conditions.length === 0 && data.field) {
         conditions.push({
           field: data.field,
           operator: data.operator || '=',
           value: data.value || ''
         });
       }

       let allMatch = true;
       for (const cond of conditions) {
         if (!matchesCondition(result.output, cond)) {
           allMatch = false;
           result.metadata.filterReason = `${transType === 'condition' ? 'Condition' : 'Filter'}: ${cond.field} (${getValByPath(result.output, cond.field)}) ${cond.operator} ${cond.value} is false`;
           break;
         }
       }
       
       if (transType === 'filter_data') {
         if (data.asField) {
           const targetField = data.targetField || 'is_valid';
           setValByPath(result.output, targetField, allMatch);
         } else if (!allMatch) {
           result.metadata.isFiltered = true;
           result.output = null;
         }
       } else if (transType === 'validate') {
         const targetField = data.targetField || 'is_valid';
         setValByPath(result.output, targetField, allMatch);
       } else if (transType === 'condition') {
         result.metadata.matchedLabel = allMatch ? 'true' : 'false';
         result.metadata.filterReason = `Branch: ${result.metadata.matchedLabel} (${result.metadata.filterReason || 'all conditions met'})`;
       }
    } else if (transType === 'set' || transType === 'advanced') {
       const source = result.output;
       if (transType === 'advanced') {
         result.output = {};
       }
       Object.entries(data).forEach(([k, v]) => {
         if (k.startsWith('column.')) {
           const colPath = k.replace('column.', '');
           let val = v;
           if (typeof v === 'string') {
              val = parseAndEvaluate(v, source);
           }
           setValByPath(result.output, colPath, val);
         }
       });
    } else if (transType === 'stateful') {
       const op = data.operation || 'count';
       const field = data.field;
       const outputField = data.outputField || `${field}_${op}`;
       let currentVal = op === 'count' ? 1 : Number(getValByPath(result.output, field) || 0);
       setValByPath(result.output, outputField, currentVal);
    } else if (transType === 'pipeline') {
       let steps = data.steps;
       if (typeof steps === 'string') {
          try { steps = JSON.parse(steps); } catch { steps = []; }
       }
       if (Array.isArray(steps)) {
          steps.forEach(step => {
             const stepRes = simulateTransformation(step.transType, step, result.output);
             result.output = stepRes.output;
             if (stepRes.metadata.isFiltered) {
               result.metadata.isFiltered = true;
               result.metadata.filterReason = `Pipeline step filtered: ${stepRes.metadata.filterReason}`;
             }
          });
       }
    } else if (transType === 'switch') {
      let cases: any[] = [];
      try {
        cases = typeof data.cases === 'string' ? JSON.parse(data.cases) : (data.cases || []);
      } catch {}

      let matchedLabel = "default";
      for (const c of cases) {
        if (c.conditions && c.conditions.length > 0) {
          let caseMatch = true;
          for (const cond of c.conditions) {
            if (!matchesCondition(result.output, cond)) {
              caseMatch = false;
              break;
            }
          }
          if (caseMatch) {
            matchedLabel = c.label;
            break;
          }
        } else if (matchesCondition(result.output, { field: data.field, operator: c.operator || '=', value: c.value })) {
          // Same comparison the engine's SwitchNode makes, so the case's
          // operator and a {{field}} value are honoured here too.
          matchedLabel = c.label;
          break;
        }
      }
      result.metadata.matchedLabel = matchedLabel;
      result.metadata.filterReason = `Switch Branch: ${matchedLabel}`;
    } else if (transType === 'db_lookup') {
       if (data.targetField) {
          setValByPath(result.output, data.targetField, data.defaultValue ? `[DB Lookup Result (or ${data.defaultValue})]` : `[DB Lookup Result]`);
       }
    } else if (transType === 'api_lookup') {
       if (data.targetField) {
          setValByPath(result.output, data.targetField, data.defaultValue ? `[API Lookup Result (or ${data.defaultValue})]` : `[API Lookup Result]`);
       }
    } else if (transType === 'redis_lookup') {
       if (data.targetField) {
          setValByPath(result.output, data.targetField, data.defaultValue ? `[Redis Lookup Result (or ${data.defaultValue})]` : `[Redis Lookup Result]`);
       }
    } else if (transType === 'panmail_providers') {
       setValByPath(result.output, data.targetField || 'panmail_providers', '[Panmail Providers]');
    } else if (transType === 'send_record') {
       setValByPath(result.output, data.targetField || 'sent', '[Provider Answer]');
    } else if (transType === 'metis_decide') {
       setValByPath(result.output, data.targetField || 'decision', '[Metis Decision]');
    }
  } catch {
    // Ignore simulation errors
  }
  return result;
};

export const preparePayload = (payload: any) => {
  if (!payload || typeof payload !== 'object' || payload === null) return payload;
  const result = Array.isArray(payload) ? [...payload] : { ...payload };
  
  if (!Array.isArray(result)) {
    ['after', 'before'].forEach(key => {
      const val = result[key];
      let nested = null;
      if (typeof val === 'string' && val.trim().startsWith('{')) {
        try {
          nested = JSON.parse(val);
          result[key] = nested;
        } catch {}
      } else if (val && typeof val === 'object' && !Array.isArray(val)) {
        nested = val;
      }

      // Hoist nested CDC payload fields (e.g. from "after") to the root so the
      // workflow editor can surface them as available fields. Existing root
      // keys always win (like "table" or "op") BUT "id" is a special case:
      // we prefer the data ID (from the payload) over the message ID (LSN/offset)
      // because that's what users care about in mappings.
      if (nested && typeof nested === 'object' && !Array.isArray(nested)) {
        Object.keys(nested).forEach(nestedKey => {
          if (!(nestedKey in result) || nestedKey === 'id') {
            result[nestedKey] = nested[nestedKey];
          }
        });
      }
    });

    // Enrich CDC metadata for simulator/UX: expose operation/table/schema at root
    const hasCDC = !!(result as any).after || !!(result as any).before;
    if (hasCDC) {
      // Map Debezium-style op codes to readable operations if possible
      const opVal = (result as any).operation || (result as any).op;
      if (!('operation' in result) && typeof opVal === 'string') {
        const map: Record<string, string> = { c: 'create', u: 'update', d: 'delete', r: 'snapshot' };
        (result as any).operation = map[opVal] || opVal;
      }
      // Surface table/schema from common locations (e.g., source.table)
      const src = (result as any).source || {};
      if (!('table' in result) && typeof src.table === 'string') {
        (result as any).table = src.table;
      }
      if (!('schema' in result) && typeof src.schema === 'string') {
        (result as any).schema = src.schema;
      }
    }
  }
  return result;
};

export const deepMergeSim = (dst: any, src: any, strategy: string = 'deep') => {
  if (!src || typeof src !== 'object') return;
  if (!dst || typeof dst !== 'object') return;

  switch (strategy) {
    case 'overwrite':
      Object.keys(src).forEach(key => {
        dst[key] = src[key];
      });
      break;
    case 'if_missing':
      Object.keys(src).forEach(key => {
        if (dst[key] === undefined) {
          dst[key] = src[key];
        }
      });
      break;
    case 'shallow':
      Object.keys(src).forEach(key => {
        dst[key] = src[key];
      });
      break;
    case 'deep':
    default:
      Object.keys(src).forEach(key => {
        if (src[key] && typeof src[key] === 'object' && !Array.isArray(src[key])) {
          if (!dst[key] || typeof dst[key] !== 'object') {
            dst[key] = {};
          }
          deepMergeSim(dst[key], src[key], 'deep');
        } else {
          dst[key] = src[key];
        }
      });
      break;
  }
};
