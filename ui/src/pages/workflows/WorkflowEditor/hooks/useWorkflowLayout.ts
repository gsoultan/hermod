import { useCallback, useEffect, useRef } from 'react';
import { useReactFlow, type Edge, type Node } from '@xyflow/react';
import { useWorkflowStore } from '@/pages/workflows/WorkflowEditor/store/useWorkflowStore';
import { layoutPositions, type LayoutRequest, type LayoutResponse } from '@/workers/layoutPositions';

type Direction = LayoutRequest['direction'];

function requestFor(id: number, direction: Direction, nodes: Node[], edges: Edge[]): LayoutRequest {
  return {
    id,
    direction,
    nodes: nodes.map((n) => ({ id: n.id, width: n.measured?.width, height: n.measured?.height })),
    edges: edges.map((e) => ({ source: e.source, target: e.target })),
  };
}

function placed(nodes: Node[], res: LayoutResponse): Node[] {
  const at = new Map(res.nodes.map((n) => [n.id, { x: n.x, y: n.y }]));
  return nodes.map((node) => {
    const p = at.get(node.id);
    return p ? { ...node, position: p } : node;
  });
}

/**
 * Tidy up: lays the flow out with dagre in a worker. If the worker cannot run,
 * the same layout runs here instead. It used to fall back to one line of steps
 * 280px apart, which is what a broken worker looked like.
 */
export function useWorkflowLayout() {
  const { getNodes, getEdges } = useReactFlow();
  const setNodes = useWorkflowStore(s => s.setNodes);
  const workerRef = useRef<Worker | null>(null);
  const seqRef = useRef(0);

  const layoutHere = useCallback((direction: Direction) => {
    const nodes = getNodes();
    setNodes(placed(nodes, layoutPositions(requestFor(0, direction, nodes, getEdges()))));
  }, [getNodes, getEdges, setNodes]);

  const onLayout = useCallback((direction: Direction = 'LR') => {
    const nodes = getNodes();
    const id = ++seqRef.current;
    try {
      if (!workerRef.current) {
        workerRef.current = new Worker(new URL('../../../../workers/layoutWorker.ts', import.meta.url), { type: 'module' });
      }
      const worker = workerRef.current;
      const fail = () => {
        worker.terminate();
        if (workerRef.current === worker) workerRef.current = null;
        if (id === seqRef.current) layoutHere(direction);
      };
      worker.onerror = fail;
      worker.onmessageerror = fail;
      worker.onmessage = (ev: MessageEvent<LayoutResponse>) => {
        if (ev.data?.id !== seqRef.current) return;
        setNodes(placed(getNodes(), ev.data));
      };
      worker.postMessage(requestFor(id, direction, nodes, getEdges()));
    } catch {
      layoutHere(direction);
    }
  }, [getNodes, getEdges, setNodes, layoutHere]);

  // Ensure worker is terminated on unmount to avoid leaks
  useEffect(() => {
    return () => {
      if (workerRef.current) {
        workerRef.current.onmessage = null;
        workerRef.current.onerror = null;
        workerRef.current.onmessageerror = null;
        workerRef.current.terminate();
        workerRef.current = null;
      }
    };
  }, []);

  return { onLayout };
}
