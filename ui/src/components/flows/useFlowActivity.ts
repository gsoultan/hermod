import { useEffect, useState } from 'react';
import type { Workflow } from '@/types';
import { flowRates, type ProcessedReading } from '@/pages/workflows/flowsModel';

interface Seen { reading: ProcessedReading | null; rates: Record<string, number>; lastEvent: Record<string, number> }

// Kept for the session, not per page: going from Home to Flows should not
// throw away the reading that makes the next one a rate.
const seen: Seen = { reading: null, rates: {}, lastEvent: {} };

/** Forget what was seen; for tests. */
export function resetFlowActivity() {
  seen.reading = null;
  seen.rates = {};
  seen.lastEvent = {};
}

/**
 * Each flow's throughput and when it last moved a message, worked out in the
 * browser from the processed count the flows list already carries: the rate is
 * the count gained between two readings, and "last event" is when the count
 * last went up while this tab watched. Until a second reading there is no rate,
 * and a flow that has not moved since the tab opened has no last event, so both
 * show a dash rather than a guess.
 */
export function useFlowActivity(flows: Pick<Workflow, 'id' | 'total_processed'>[], now: () => number = Date.now) {
  const [, setTick] = useState(0);
  useEffect(() => {
    if (flows.length === 0) return;
    const reading: ProcessedReading = { at: now(), processed: {} };
    for (const f of flows) {
      if (typeof f.total_processed === 'number') reading.processed[f.id] = f.total_processed;
    }
    const prev = seen.reading;
    const rates = flowRates(prev, reading);
    if (prev && Object.keys(rates).length > 0) {
      seen.rates = { ...seen.rates, ...rates };
      for (const [id, rate] of Object.entries(rates)) {
        if (rate > 0) seen.lastEvent[id] = reading.at;
      }
    }
    seen.reading = { at: reading.at, processed: { ...(prev?.processed ?? {}), ...reading.processed } };
    setTick((t) => t + 1);
    // A new list object is a new reading; the clock is not a dependency.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [flows]);
  return { rates: seen.rates, lastEvent: seen.lastEvent };
}
