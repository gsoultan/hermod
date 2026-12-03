/// <reference lib="webworker" />
// Web worker to run Dagre layout off the main thread
import { layoutPositions, type LayoutRequest, type LayoutResponse } from './layoutPositions';

export type { LayoutRequest, LayoutResponse };

// eslint-disable-next-line no-restricted-globals
self.onmessage = (e: MessageEvent<LayoutRequest>) => {
  const { id } = e.data;

  try {
    // eslint-disable-next-line no-restricted-globals
    (self as unknown as Worker).postMessage(layoutPositions(e.data));
  } catch {
    // No positions leaves every step where it was. Zero positions used to
    // stack the whole flow on one spot.
    // eslint-disable-next-line no-restricted-globals
    (self as unknown as Worker).postMessage({ id, nodes: [] } as LayoutResponse);
  }
};
