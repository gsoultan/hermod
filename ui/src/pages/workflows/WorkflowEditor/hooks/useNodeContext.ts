import { useMemo } from 'react';
import { type Node, type Edge } from '@xyflow/react';
import { useWorkflowStore } from '../store/useWorkflowStore';
import { useShallow } from 'zustand/react/shallow';
import { getAllFieldsWithTypes, deepMergeSim, preparePayload, getValByPath, type FieldInfo } from '@/utils/transformationUtils';
import { translatedFields } from '@/components/workflow/Transformation/configs/ai/translatedFields';
import { ownPayloadOf } from '../sampleCapture';
import { staleSimulationNodes } from '../simulation/simulationPath';
import {
  ANSWER_FIELD_TYPES,
  FAILURE_ANSWER_FIELDS,
  answerFieldName,
  writtenFields,
} from '@/components/workflow/Sink/sinkAnswer';

/** True for an edge that leaves a sink's Failed output. */
const isFailedBranch = (e: Edge): boolean =>
  e.sourceHandle === 'error' || (e.data as any)?.label === 'error';

export function useNodeContext(selectedNode: Node | null, testResults: any[] | null, sources: any[], sinks: any[]) {
  const { nodes, edges, nodeSamples, nodePreviews, testRunGraph } = useWorkflowStore(useShallow(state => ({
    nodes: state.nodes,
    edges: state.edges,
    nodeSamples: state.nodeSamples,
    nodePreviews: state.nodePreviews,
    testRunGraph: state.testRunGraph,
  })));

  const contextDataRaw = useMemo(() => {
    let incomingPayload = null;
    let availableFields: FieldInfo[] = [];
    let sinkSchema = null;
    let upstreamSource = null;
    // How many nodes before this one have no output for incomingPayload -- not
    // run yet, or failed or dropped the sample. The walk below found the input
    // that many nodes further up, so none of their changes are in what this node
    // is tested and previewed on. A running workflow does apply them, which is
    // how a Test can pass on data the pipeline never sends.
    let inputSkipped = 0;

    if (!selectedNode) return JSON.stringify({ incomingPayload, availableFields, sinkSchema, upstreamSource, inputSkipped });

    // See ownPayloadOf for the order and why `lastSample` comes last.
    const ownPayload = (node: Node) => ownPayloadOf(node, sources, nodeSamples);

    // The nodes the run no longer speaks for: reconfigured or rewired since,
    // or after one that was. Their steps describe a message the workflow no
    // longer produces, so they are passed over the way an unrun node is, and
    // the walk falls back to the nearest output that still holds.
    const stale = staleSimulationNodes(testResults, testRunGraph, nodes, edges);

    // What the last preview says a node emitted. A node can have two entries —
    // an error and a "filtered" one when it fails — so take the one carrying a
    // payload rather than the first.
    const simulatedOutput = (nodeId: string): any | null =>
      stale.has(nodeId)
        ? null
        : (testResults?.find((r: any) => r.node_id === nodeId && r.payload) as any)?.payload ?? null;

    // What a node emitted, newest first. A node's own Run Preview exists only
    // when it ran after the last workflow run (setTestResults drops older ones)
    // and since the last edit to that node or anything before it
    // (updateNodeConfig drops those), so it is the more recent of the two.
    // Read after the run, a run made before the lookup was set up hid the
    // object its preview had just shown.
    const emittedBy = (nodeId: string): any | null =>
      nodePreviews?.[nodeId] ?? simulatedOutput(nodeId);

    // 1. Try to get payload from testResults (if simulation was run)
    if (testResults) {
      const incomingEdges = edges.filter((e: Edge) => e.target === selectedNode?.id);
      if (incomingEdges.length > 0) {
        const mergedPayload: Record<string, any> = {};
        incomingEdges.forEach((edge: Edge) => {
          const output = emittedBy(edge.source);
          if (output) {
            deepMergeSim(mergedPayload, output);
          }
        });
        if (Object.keys(mergedPayload).length > 0) {
          incomingPayload = preparePayload(mergedPayload);
          availableFields = getAllFieldsWithTypes(incomingPayload);
        }
      }
    }

    // 2. Fallback: Use nearest upstream data from immediate predecessors only
    if (!incomingPayload) {
      const incomingEdges = edges.filter((e: Edge) => e.target === selectedNode.id);
      const mergedNearest: Record<string, any> = {};

      if (incomingEdges.length === 0) {
        const own = ownPayload(selectedNode);
        if (own) {
          incomingPayload = preparePayload(own);
          availableFields = getAllFieldsWithTypes(incomingPayload);
        }
      } else {
        const visited = new Set<string>();
        // depth is how many nodes the walk has passed: 0 at the node right
        // before this one, whose output is exactly what this node receives.
        const findNearestPayload = (nodeId: string, depth: number): { payload: any; skipped: number } | null => {
          if (visited.has(nodeId)) return null;
          visited.add(nodeId);
          const node = nodes.find(n => n.id === nodeId);
          if (!node) return null;

          // An upstream node's preview output before anything it holds itself:
          // when the node right before this one failed or filtered the sample,
          // the walk continues from the nearest output the preview did produce,
          // instead of dropping back to the source and losing every change the
          // nodes in between made.
          //
          // That includes the node's own Run Preview: without it the walk went
          // straight past a previewed lookup to the source's sample, so the
          // node after it never saw the object the lookup added and could only
          // list its target field as "any (inferred)".
          const emitted = emittedBy(nodeId);
          if (emitted) return { payload: preparePayload(emitted), skipped: depth };
          const own = ownPayload(node);
          if (own) return { payload: preparePayload(own), skipped: depth };

          const inc = edges.filter((e: Edge) => e.target === nodeId);
          for (const e of inc) {
            const found = findNearestPayload(e.source, depth + 1);
            if (found) return found;
          }
          return null;
        };

        for (const edge of incomingEdges) {
          const found = findNearestPayload(edge.source, 0);
          if (found) {
            deepMergeSim(mergedNearest, found.payload);
            inputSkipped = Math.max(inputSkipped, found.skipped);
          }
        }

        if (Object.keys(mergedNearest).length > 0) {
          incomingPayload = preparePayload(mergedNearest);
          availableFields = getAllFieldsWithTypes(incomingPayload);
        }
      }
    }

    // 3. Try to get sink schema from downstream sink
    const downstreamEdges = edges.filter((e: Edge) => e.source === selectedNode?.id);
    if (downstreamEdges.length > 0) {
      const sinkNode = nodes.find(n => n.id === downstreamEdges[0].target);
      if (sinkNode && sinkNode.type === 'sink') {
        const sinkData = sinks?.find((s: any) => s.id === sinkNode.data.ref_id);
        if (sinkData && sinkData.config?.table) {
           sinkSchema = sinkData;
        }
      }
    }

    // 4. Try to find the nearest upstream source node
    const findNearestSource = (nodeId: string): any | null => {
      const node = nodes.find(n => n.id === nodeId);
      if (!node) return null;
      if (node.type === 'source') {
        return sources?.find((s: any) => s.id === node.data?.ref_id);
      }
      const inc = edges.filter((e: Edge) => e.target === nodeId);
      for (const e of inc) {
        const found = findNearestSource(e.source);
        if (found) return found;
      }
      return null;
    };

    const incomingEdgesForSource = edges.filter((e: Edge) => e.target === selectedNode.id);
    for (const edge of incomingEdgesForSource) {
      const src = findNearestSource(edge.source);
      if (src) {
        upstreamSource = src;
        break;
      }
    }

    // 5. Supplement availableFields with inferred fields from upstream transformations (Schema Propagation)
    // This ensures fields that WILL be added by upstream nodes are visible even without a sample/test.
    if (selectedNode.type !== 'source') {
      const isCDC = upstreamSource?.config?.use_cdc === 'true' || upstreamSource?.config?.use_cdc === true;
      const visitedTransformations = new Set<string>();

      // useWorkflowInitialization hydrates a saved node as
      // `data: { ...node.config, ref_id }` — the config is spread *flat* onto
      // data, which is why TransformationForm passes `config: selectedNode.data`.
      // Reading node.data.config here found an empty object for every workflow
      // loaded from storage, so none of the inferred fields below ever appeared
      // on a saved workflow. The nested shape is kept as a fallback because a
      // node built in memory can still carry one.
      const configOf = (node: Node): any => ({
        ...((node.data?.config as Record<string, any>) || {}),
        ...((node.data as Record<string, any>) || {}),
      });

      const addInferred = (path: string, type = 'any (inferred)') => {
        if (path && !availableFields.find(f => f.path === path)) {
          availableFields.push({ path, type });
        }
      };

      // A fan-out node rewrites what the rest of the graph sees, and none of it
      // is a targetField, so without this everything downstream of a foreach
      // showed the source's columns and no way to address the item.
      //
      // These paths are not `after.`-prefixed the way a transformation's
      // targetField is: the engine writes them with SetData, and
      // evaluator.GetMsgValByPath reads the data map before any CDC envelope, so
      // `_item` is what resolves at runtime on a CDC message too.
      const addFanoutNodeFields = (config: any) => {
        addInferred('_index', 'number (inferred)');
        addInferred('_item');
        // The element shape is the only thing a downstream mapping can actually
        // address, and the upstream sample already carries it.
        const arrayPath = config.arrayPath || config.array_path;
        if (arrayPath && incomingPayload) {
          const arr = getValByPath(incomingPayload, String(arrayPath));
          const first = Array.isArray(arr) ? arr[0] : null;
          if (first && typeof first === 'object' && !Array.isArray(first)) {
            getAllFieldsWithTypes(first, '_item').forEach(f => addInferred(f.path, `${f.type} (inferred)`));
          }
        }
        // ForeachNode drops the array it iterated from every message it emits —
        // carrying it onto all N is what made the fan-out cost quadratic. Listing
        // it here would offer a path that resolves to nothing at run time.
        if (arrayPath && config.keepSourceArray !== true && config.keepSourceArray !== 'true') {
          const consumed = String(arrayPath);
          availableFields = availableFields.filter(
            f => f.path !== consumed && !f.path.startsWith(`${consumed}.`)
          );
        }
      };

      // Set Fields writes each `column.<path>` setting to <path>
      // (transformationUtils: transType 'set'), so those paths exist after it
      // whether or not a Test run has produced a sample yet.
      const addSetColumns = (config: any) => {
        if (config?.transType !== 'set' && config?.transType !== 'advanced') return;
        Object.keys(config).forEach((k) => {
          if (!k.startsWith('column.')) return;
          const field = k.slice('column.'.length);
          if (field) addInferred(isCDC ? `after.${field}` : field);
        });
      };

      // A Translate step writes each translation beside its original.
      const addTranslations = (config: Record<string, unknown>) => {
        if (config.transType !== 'ai_translate') return;
        translatedFields(config).forEach((f) => addInferred(isCDC ? `after.${f}` : f, 'string (inferred)'));
      };

      const collectInferredFields = (nodeId: string) => {
        if (visitedTransformations.has(nodeId)) return;
        visitedTransformations.add(nodeId);

        const node = nodes.find(n => n.id === nodeId);
        if (!node) return;

        // Execution-level fan-out: one message per array item, each carrying
        // _item and _index (internal/engine/registry/nodes/control/foreach.go).
        if (node.type === 'foreach') {
          addFanoutNodeFields(configOf(node));
        }

        // Fan-in: the collected batch and its size
        // (internal/engine/registry/nodes/control/collect.go).
        if (node.type === 'collect') {
          const config = configOf(node);
          addInferred(config.targetField || config.target_field || '_items', 'array (inferred)');
          addInferred('_count', 'number (inferred)');
        }

        if (node.type === 'transformation') {
          const config = configOf(node);
          // The foreach/fanout *transformation* is a different node from the
          // foreach *node type*: it materialises the expanded array on the same
          // message instead of splitting it (pkg/comm/transformer/logic/foreach.go).
          if (config.transType === 'foreach' || config.transType === 'fanout') {
            addInferred(config.resultField || config.result_field || '_fanout', 'array (inferred)');
          }
          addSetColumns(config);
          addTranslations(config);
          const targetField = config.targetField || config.target_field;
          if (targetField) {
            const path = isCDC ? `after.${targetField}` : targetField;
            if (!availableFields.find(f => f.path === path)) {
              availableFields.push({ path, type: 'any (inferred)' });
            }
          }
          // Also handle pipeline steps
          if (config.transType === 'pipeline' && config.steps) {
            let steps = [];
            try {
              steps = typeof config.steps === 'string' ? JSON.parse(config.steps) : config.steps;
            } catch {}
            if (Array.isArray(steps)) {
              steps.forEach((s: any) => {
                addSetColumns(s);
                addTranslations(s);
                if (s.targetField) {
                  const path = isCDC ? `after.${s.targetField}` : s.targetField;
                  if (!availableFields.find(f => f.path === path)) {
                    availableFields.push({ path, type: 'any (inferred)' });
                  }
                }
              });
            }
          }
        }

        const inc = edges.filter((e: Edge) => e.target === nodeId);
        inc.forEach(e => collectFrom(e));
      };

      // A sink that continues hands the record on with its answer under the
      // node's answer field (the sink's default when blank): what was written
      // on the Written output, why it failed on the Failed one. Every step
      // after it, however many transforms or sinks later, can read them.
      const addSinkAnswer = (edge: Edge) => {
        const node = nodes.find(n => n.id === edge.source);
        if (!node || node.type !== 'sink') return;
        const data = configOf(node);
        const sink = sinks?.find((s: any) => s.id === data.ref_id);
        const continues = typeof data.sequential === 'boolean'
          ? data.sequential
          : String(sink?.config?.sequential ?? '') === 'true';
        if (!continues || !sink) return;
        const target = answerFieldName(data, sink);
        const from = data.label || sink.name || 'sink';
        const fields = isFailedBranch(edge) ? FAILURE_ANSWER_FIELDS : writtenFields(sink);
        fields.forEach(f => {
          const path = `${target}.${f}`;
          if (!availableFields.find(x => x.path === path)) {
            availableFields.push({ path, type: ANSWER_FIELD_TYPES[f] ?? 'any', from });
          }
        });
      };

      const collectFrom = (edge: Edge) => {
        addSinkAnswer(edge);
        collectInferredFields(edge.source);
      };

      const immediateIncoming = edges.filter((e: Edge) => e.target === selectedNode.id);
      immediateIncoming.forEach(e => collectFrom(e));
    }

    return JSON.stringify({ incomingPayload, availableFields, sinkSchema, upstreamSource, inputSkipped });
  // The whole node, not only its id: its own sample is read above. The result is
  // a string, so a recompute that changes nothing changes nothing downstream.
  }, [selectedNode, edges, nodes, testResults, testRunGraph, sources, sinks, nodeSamples, nodePreviews]);

  return useMemo(() => JSON.parse(contextDataRaw), [contextDataRaw]);
}
