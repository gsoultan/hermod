import { PanelBoundary } from '@/components/common/PanelBoundary';
import { 
  useCallback, useEffect, useMemo, useRef, useState 
} from 'react';
import { useShallow } from 'zustand/react/shallow';
import { 
  ReactFlowProvider,
  useReactFlow,
  useStore
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import { 
  Box, Button, Flex, Group, Kbd, Tabs, Text
} from '@mantine/core';
import { Spotlight, spotlight } from '@mantine/spotlight';
import '@mantine/spotlight/styles.css';
import { NODE_CATEGORIES, paletteItemData } from './WorkflowEditor/constants/nodeCategories';
import { IconPlus, IconSearch } from '@tabler/icons-react';
import { useNavigate, useParams } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import type { Source, Sink } from '@/types';
import { apiFetch } from '@/api';
import { useVHost } from '@/context/VHostContext';
import { notifications } from '@mantine/notifications';

// Refactored Components & Hooks
import { useWorkflowStore } from './WorkflowEditor/store/useWorkflowStore';
import { EditorToolbar } from './WorkflowEditor/components/EditorToolbar';
import { FLOW_TABS } from './flowTabs';
import { AddStepPicker } from './WorkflowEditor/picker/AddStepPicker';
import type { StepItem } from './WorkflowEditor/picker/stepChoices';
import { useFlowActions } from './useFlowActions';
import { FlowCanvas } from './WorkflowEditor/components/FlowCanvas';
import { ExtractSubflowButton } from './WorkflowEditor/components/ExtractSubflow';
import { LiveLogPanel } from './WorkflowEditor/components/LiveLogPanel';
import { CanvasControls } from '@/components/flows/CanvasControls';
import { SidebarDrawer } from './WorkflowEditor/components/SidebarDrawer';
import { NodeConfigDrawer } from './WorkflowEditor/components/NodeConfigDrawer';
import { WorkflowContext } from './WorkflowEditor/nodes/BaseNode';
import { useWorkflowLayout } from './WorkflowEditor/hooks/useWorkflowLayout';
import { useNodeContext } from './WorkflowEditor/hooks/useNodeContext';
import { useAutoSampleUpstream } from './WorkflowEditor/hooks/useAutoSampleUpstream';
import { useWorkflowInitialization } from './WorkflowEditor/hooks/useWorkflowInitialization';
import { useWorkflowWebSockets } from './WorkflowEditor/hooks/useWorkflowWebSockets';
import { useEdgeBreakpoints } from './WorkflowEditor/hooks/useEdgeBreakpoints';
import { useWorkflowMutations } from './WorkflowEditor/hooks/useWorkflowMutations';
import { useWorkflowEvents } from './WorkflowEditor/hooks/useWorkflowEvents';
import { useWorkflowHotkeys } from './WorkflowEditor/hooks/useWorkflowHotkeys';
import { WorkflowModals } from './WorkflowEditor/components/WorkflowModals';
import { WorkflowNodeSettingsModal } from './WorkflowEditor/components/WorkflowNodeSettingsModal';
import { UnsavedChangesGuard } from './WorkflowEditor/components/UnsavedChangesGuard';
import { deadLetterPageFor, wantsDeadLetterQueue } from './WorkflowEditor/utils/deadLetterLink';
import { FLOW_ACTIONS_HEIGHT } from '@/components/layout/nav';
import { errorMessage } from '@/lib/errorFields';

const API_BASE = '/api';

function EditorInner() {
  const { id } = useParams({ strict: false }) as any;
  const reactFlowWrapper = useRef<HTMLDivElement>(null);
  // The canvas element as state too, for the spotlight's actions: they are
  // built during render, so they may not read the ref; state they may.
  const [canvasEl, setCanvasEl] = useState<HTMLDivElement | null>(null);
  const canvasRef = useCallback((el: HTMLDivElement | null) => {
    reactFlowWrapper.current = el;
    setCanvasEl(el);
  }, []);
  const { screenToFlowPosition, zoomIn, zoomOut, fitView: rfFitView } = useReactFlow();
  const zoom = useStore((s) => s.transform[2]);
  const { onLayout } = useWorkflowLayout();
  const { selectedVHost } = useVHost();

  const { 
    vhost, selectedNode, active, logsPaused,
    testResults, workerID,
    workflowStatus, settingsOpened,
    updateNodeConfig, setTestModalOpened,
    setTraceInspectorOpened, setTraceMessageID,
    setQuickAddSource, setDrawerOpened, setDrawerTab,
    setTestResults, setSelectedNode, setSettingsOpened, name
  } = useWorkflowStore(useShallow(state => ({
    name: state.name,
    setDrawerTab: state.setDrawerTab,
    vhost: state.vhost,
    selectedNode: state.selectedNode,
    active: state.active,
    logsPaused: state.logsPaused,
    testResults: state.testResults,
    workerID: state.workerID,
    workflowStatus: state.workflowStatus,
    settingsOpened: state.settingsOpened,
    updateNodeConfig: state.updateNodeConfig,
    setTestModalOpened: state.setTestModalOpened,
    setTraceInspectorOpened: state.setTraceInspectorOpened,
    setTraceMessageID: state.setTraceMessageID,
    setQuickAddSource: state.setQuickAddSource,
    setDrawerOpened: state.setDrawerOpened,
    setTestResults: state.setTestResults,
    setSelectedNode: state.setSelectedNode,
    setSettingsOpened: state.setSettingsOpened,
  })));

  const navigate = useNavigate();
  const flowActions = useFlowActions(id, name);
  const [pickerOpened, setPickerOpened] = useState(false);
  const hasSource = useWorkflowStore((s) => s.nodes.some((n: any) => n.type === 'source'));
  // The open Live logs panel covers the bottom of the canvas, so the canvas
  // controls and the minimap move up above it (see .hermod-flow-canvas[data-logs-open]).
  const logsOpened = useWorkflowStore((s) => s.logsOpened);
  const { data: installedPlugins } = useQuery<any[]>({
    queryKey: ['marketplace', 'plugins', 'installed'],
    queryFn: async () => {
      const res = await apiFetch('/api/marketplace/plugins');
      const all = await res.json();
      return (Array.isArray(all) ? all : []).filter((p: any) => p.installed);
    },
  });
  const [configModalOpen, setConfigModalOpen] = useState(false);
  const [aiFixModalData, setAIFixModalData] = useState<any>(null);
  const [saveConfirmOpened, setSaveConfirmOpened] = useState(false);

  // Custom Hooks
  const { isNew, isLoading } = useWorkflowInitialization(id, selectedVHost);

  // Dead-letter mail from an earlier release links here with ?dlq=open. The
  // workflow's dead letters are on the Dead Letters page now: send it there.
  useEffect(() => {
    if (id && wantsDeadLetterQueue(window.location.search)) {
      window.location.replace(deadLetterPageFor(id));
    }
  }, [id]);

  const { data: sources } = useQuery({ 
    queryKey: ['sources', vhost], 
    queryFn: async () => {
      const vhostParam = (vhost && vhost !== 'all') ? `?vhost=${vhost}` : '';
      return (await apiFetch(`${API_BASE}/sources${vhostParam}`)).json();
    } 
  });
  
  const { data: sinks } = useQuery({ 
    queryKey: ['sinks', vhost], 
    queryFn: async () => {
      const vhostParam = (vhost && vhost !== 'all') ? `?vhost=${vhost}` : '';
      return (await apiFetch(`${API_BASE}/sinks${vhostParam}`)).json();
    } 
  });

  // A step whose connection lives in another vhost (shared after a move) is
  // not in this vhost's lists; read it by id so its settings still open.
  const selectedRef = String(selectedNode?.data?.ref_id ?? '');
  const selectedKind = selectedNode?.type === 'source' || selectedNode?.type === 'sink' ? selectedNode.type : null;
  const inLists = selectedKind === 'source'
    ? (sources?.data as Source[] | undefined)?.some((s: Source) => s.id === selectedRef)
    : (sinks?.data as Sink[] | undefined)?.some((s: Sink) => s.id === selectedRef);
  const { data: otherVHostConnection } = useQuery({
    queryKey: [`${selectedKind}s`, 'by-id', selectedRef],
    queryFn: async () => (await apiFetch(`${API_BASE}/${selectedKind}s/${encodeURIComponent(selectedRef)}`, { silent: true })).json(),
    enabled: Boolean(selectedKind && selectedRef && selectedRef !== 'new' && (sources && sinks) && !inLists),
    retry: false,
  });

  // Keyed on the selected node's identity fields, not the node object, which
  // changes on every edit of its config: a fresh result each keystroke would
  // reinitialise the forms that read it.
  const selId = selectedNode?.id;
  const selKind = selectedNode?.type;
  const selRefId = selectedNode?.data?.ref_id;
  const selSubType = selectedNode?.data?.type;
  const selectedNodeData = useMemo(() => {
    if (!selId) return null;
    if (selRefId === 'new') {
       if (selSubType && selSubType !== 'new') {
           return { type: selSubType, vhost: vhost };
       }
       return { vhost: vhost };
    }
    if (selKind === 'source') {
      return (sources?.data as Source[])?.find((s: Source) => s.id === selRefId)
        ?? (otherVHostConnection?.id === selRefId ? otherVHostConnection : undefined);
    }
    if (selKind === 'sink') {
      return (sinks?.data as Sink[])?.find((s: Sink) => s.id === selRefId)
        ?? (otherVHostConnection?.id === selRefId ? otherVHostConnection : undefined);
    }
    return null;
  }, [selId, selKind, selRefId, selSubType, sources, sinks, vhost, otherVHostConnection]);

  const { data: vhosts } = useQuery({ 
    queryKey: ['vhosts'], 
    queryFn: async () => (await apiFetch(`${API_BASE}/vhosts`)).json() 
  });

  const { data: workers } = useQuery({ 
    queryKey: ['workers'], 
    queryFn: async () => (await apiFetch(`${API_BASE}/workers`)).json() 
  });

  useWorkflowWebSockets(id, active, logsPaused);
  useEdgeBreakpoints(id);

  const {
    testMutation, saveMutation, toggleMutation, rebuildMutation,
    handleTest, captureSample, handleRefreshFields, isRefreshing, handleSave, handleInlineSave
  } = useWorkflowMutations(id, isNew, sources?.data, setSaveConfirmOpened);

  const {
    onNodeClick, onEdgeClick, onDragStart, onDragOver, onDrop, addNodeAtPosition, deleteNode
  } = useWorkflowEvents(reactFlowWrapper, setConfigModalOpen);

  // Node operations
  // The + on a node and the Add step button both open the picker; the + also
  // remembers where the new step goes.
  const handlePlusClick = (nodeId: string, handleId: string | null) => {
    setQuickAddSource({ nodeId, handleId });
    setPickerOpened(true);
  };

  // A source or sink step with no label of its own is called by its connection.
  const refNames = useMemo(() => {
    const names: Record<string, string> = {};
    for (const c of [...((sources?.data as Source[]) || []), ...((sinks?.data as Sink[]) || [])]) {
      if (c?.id && c.name) names[c.id] = c.name;
    }
    return names;
  }, [sources, sinks]);

  const openPicker = () => {
    setQuickAddSource(null);
    setPickerOpened(true);
  };

  const addStep = (type: string, refId: string, label: string, subType: string, extraData?: any) => {
    const bounds = reactFlowWrapper.current?.getBoundingClientRect();
    const { nodes, quickAddSource: from } = useWorkflowStore.getState();
    let pos;
    if (from) {
      const sourceNode = nodes.find(n => n.id === from.nodeId);
      pos = sourceNode ? { x: sourceNode.position.x + 250, y: sourceNode.position.y } : { x: 100, y: 100 };
    } else {
      pos = screenToFlowPosition({ x: (bounds?.width || 400) / 2, y: (bounds?.height || 400) / 2 });
    }
    const node = addNodeAtPosition(type, refId, label, subType, pos, extraData);
    // Select the newly added node and open popup/drawer accordingly
    setSelectedNode(node);
    if (type === 'source' || type === 'sink' || type === 'transformation' || type === 'validator') {
      setConfigModalOpen(true);
    } else {
      // Logic/flow nodes (switch, router, condition, merge, ...)
      // open the node settings modal for configuration.
      setDrawerOpened(false);
      setSettingsOpened(true);
    }
  };

  const openPalette = () => {
    setQuickAddSource(null);
    setDrawerTab(hasSource ? 'transformations' : 'sources');
    setDrawerOpened(true);
  };

  useWorkflowHotkeys(handleSave, handleTest);

  const { incomingPayload, availableFields, sinkSchema, upstreamSource, inputSkipped } = useNodeContext(
    selectedNode,
    testResults,
    sources?.data || [],
    sinks?.data || []
  );

  // A node opened with an empty field list means the upstream source has never
  // been sampled. Pull one now rather than leaving the operator to discover the
  // refresh icon the empty-state alert points at.
  const { graphNodes, graphEdges } = useWorkflowStore(useShallow(state => ({
    graphNodes: state.nodes,
    graphEdges: state.edges,
  })));

  useAutoSampleUpstream({
    enabled: settingsOpened || configModalOpen,
    selectedNode,
    nodes: graphNodes,
    edges: graphEdges,
    sources: sources?.data,
    fieldCount: availableFields?.length || 0,
    capture: captureSample,
  });

  // Adds the picked node at the centre of the canvas. A callback of its own,
  // so the canvas ref is read only when an action runs, never while rendering.
  const addFromSpotlight = useCallback((item: (typeof NODE_CATEGORIES)[number]['items'][number]) => {
      const bounds = canvasEl?.getBoundingClientRect();
      const pos = screenToFlowPosition({ 
        x: (bounds?.width || 400) / 2, 
        y: (bounds?.height || 400) / 2 
      });
      const node = addNodeAtPosition(item.type, item.refId, item.label, item.subType, pos, paletteItemData(item));
      setSelectedNode(node);
      if (item.type === 'source' || item.type === 'sink' || item.type === 'transformation' || item.type === 'validator') {
        setConfigModalOpen(true);
      } else {
        setDrawerOpened(false);
        setSettingsOpened(true);
      }
  }, [canvasEl, addNodeAtPosition, screenToFlowPosition, setConfigModalOpen, setDrawerOpened, setSelectedNode, setSettingsOpened]);

  const spotlightActions = useMemo(() => {
    const actions: any[] = [];
    NODE_CATEGORIES.forEach(cat => {
      cat.items.forEach(item => {
        actions.push({
          id: `${item.type}-${item.subType}-${item.label}`,
          label: item.label,
          description: item.description,
          leftSection: <item.icon size="1.2rem" color={`var(--mantine-color-${item.color}-6)`} />,
          onClick: () => addFromSpotlight(item),
        });
      });
    });
    return actions;
  }, [addFromSpotlight]);

  if (isLoading && !isNew) return <Box p="xl" ta="center"><Text>Loading...</Text></Box>;

  return (
    <WorkflowContext.Provider value={{ onPlusClick: handlePlusClick, refNames }}>
      <Spotlight
        actions={spotlightActions}
        shortcut="mod + shift + K"
        nothingFound="No components found..."
        highlightQuery
        searchProps={{
          leftSection: <IconSearch size="1.2rem" />,
          placeholder: 'Search components to add...',
        }}
      />
      {/* The screen less whatever the shell puts above and below the page.
          Above is Mantine's header offset, which is 0 now that the shell has no
          header. Below, on a phone, is the flow's action bar, which takes the
          place of the bottom tabs on a flow page. Viewport-relative on purpose:
          a percentage height would need every ancestor to have a definite
          height, and ErrorBoundary sits in that chain without one, which
          collapses the canvas to zero. The shell gives flow pages no padding
          or card, so the page brings its own gutter (.hermod-flow-page). */}
      <Box
        className="hermod-flow-page hermod-editor-page"
        h={{
          base: `calc(100dvh - var(--app-shell-header-offset, 0px) - ${FLOW_ACTIONS_HEIGHT})`,
          sm: 'calc(100dvh - var(--app-shell-header-offset, 0px))',
        }}
      >
        <EditorToolbar 
          id={id}
          isNew={isNew}
          workflowStatus={workflowStatus}
          onSave={handleSave}
          onTest={() => handleTest(null)}
          onConfigureTest={() => setTestModalOpened(true)}
          onToggle={() => {
            if (!active) {
              // Ensure the latest workflow state is saved before starting
              saveMutation.mutate(undefined, {
                onSuccess: () => {
                  toggleMutation.mutate();
                }
              });
            } else {
              toggleMutation.mutate();
            }
          }}
          onRebuild={() => rebuildMutation.mutate(0)}
          onClearTest={() => setTestResults(null)}
          onExport={flowActions.exportJson}
          onClone={flowActions.clone}
          onDelete={flowActions.remove}
          isSaving={saveMutation.isPending}
          isTesting={testMutation.isPending}
          isToggling={toggleMutation.isPending}
          vhosts={vhosts?.data || []}
          workers={workers?.data || []}
        />

        {/* The same seven tabs as the read-only view. Build is this page; the others open the view on that tab. */}
        {!isNew && (
          <Tabs
            value="build"
            className="hermod-flow-tabs"
            onChange={(t) => { if (t && t !== 'build') navigate({ to: '/workflows/$id', params: { id }, search: { tab: t } } as any); }}
          >
            <Tabs.List>
              {FLOW_TABS.map((t) => <Tabs.Tab key={t.value} value={t.value}>{t.label}</Tabs.Tab>)}
            </Tabs.List>
          </Tabs>
        )}

        {/* The canvas card. position: relative (from .hermod-flow-canvas) makes
            it the containing block for the SidebarDrawer and the Live logs
            bar, which float over the canvas inside the card instead of
            consuming its width and height as inline siblings. */}
        <Flex className="hermod-flow-canvas" gap={0} data-logs-open={logsOpened || undefined}>
          <Box style={{ flex: 1, display: 'flex', flexDirection: 'column', overflow: 'hidden', minWidth: 0 }}>
            <Box style={{ flex: 1, position: 'relative' }} ref={canvasRef}>
              <FlowCanvas 
                onNodeClick={onNodeClick}
                onEdgeClick={onEdgeClick}
                onDragOver={onDragOver}
                onDrop={onDrop}
              />
              {/* The ways in to the step palette, on the canvas where the steps go. */}
              <Group gap="xs" wrap="nowrap" className="hermod-canvas-top">
                <Button
                  variant="light"
                  leftSection={<IconPlus size="1rem" />}
                  onClick={openPicker}
                  className="hermod-add-step"
                >
                  Add step
                </Button>
                <Button
                  variant="default"
                  color="gray"
                  leftSection={<IconSearch size="1rem" />}
                  rightSection={<Kbd size="xs" visibleFrom="sm">⌘⇧K</Kbd>}
                  onClick={() => spotlight.open()}
                  className="hermod-search-steps"
                  justify="space-between"
                  fw={400}
                  c="dimmed"
                >
                  Search steps
                </Button>
                <ExtractSubflowButton />
              </Group>
              <Box className="hermod-canvas-bottom-left">
                <CanvasControls
                  zoom={zoom}
                  onZoomIn={() => zoomIn()}
                  onZoomOut={() => zoomOut()}
                  onFit={() => rfFitView({ padding: 0.2 })}
                  onTidy={() => {
                    try {
                      onLayout('LR');
                      notifications.show({ message: 'Auto-layout applied', color: 'blue' });
                    } catch (e) {
                      notifications.show({ message: errorMessage(e) || 'Failed to layout', color: 'red' });
                    }
                  }}
                />
              </Box>
            </Box>

            {/* Node Config Drawer (enhanced right-side configuration) */}
            <PanelBoundary name="Step settings" resetKey={selectedNode?.id}>
              <NodeConfigDrawer 
                opened={configModalOpen} 
                onClose={() => setConfigModalOpen(false)} 
                selectedNode={selectedNode}
                updateNodeConfig={updateNodeConfig}
                onSave={handleInlineSave}
                vhost={vhost}
                workerID={workerID}
                testResults={testResults}
                sources={sources?.data || []}
                sinks={sinks?.data || []}
                onRefreshFields={handleRefreshFields}
                isRefreshing={isRefreshing || testMutation.isPending}
              />
            </PanelBoundary>

            {/* Live Log Panel */}
            <PanelBoundary name="Live logs">
              <LiveLogPanel 
                workflowId={id} 
                active={active} 
                onTraceClick={(msgId) => {
                  setTraceMessageID(msgId);
                  setTraceInspectorOpened(true);
                }}
                onErrorClick={(log) => {
                  setAIFixModalData({ 
                    workflow_id: id, 
                    node_id: log.node_id, 
                    error: log.message 
                  });
                }}
              />
            </PanelBoundary>
          </Box>

          <PanelBoundary name="Steps">
            <SidebarDrawer 
              onDragStart={onDragStart}
              // The drawer passes the item's icon and colour before its extra
              // data; taking extraData fifth spread the icon component into the
              // new node's data and dropped a plugin's id.
              onAddItem={(type, refId, label, subType, _icon, _color, extraData) => addStep(type, refId, label, subType, extraData)}
              sources={sources?.data || []}
              workflowId={isNew ? undefined : id}
              sinks={sinks?.data || []}
            />
          </PanelBoundary>
        </Flex>

        <PanelBoundary name="Add a step">
          <AddStepPicker
            opened={pickerOpened}
            onClose={() => setPickerOpened(false)}
            onPick={(item: StepItem) => addStep(item.type, item.refId, item.label, item.subType, item.pluginID || item.defaults ? { ...(item.pluginID ? { pluginID: item.pluginID } : {}), ...(item.defaults ?? {}) } : undefined)}
            onOpenPalette={openPalette}
            hasSource={hasSource}
            sources={sources?.data || []}
            sinks={sinks?.data || []}
            plugins={installedPlugins || []}
          />
        </PanelBoundary>

        <PanelBoundary name="Step settings" resetKey={selectedNode?.id}>
          <WorkflowNodeSettingsModal 
            opened={settingsOpened}
            onClose={() => {
              setSettingsOpened(false);
              setSelectedNode(null);
            }}
            selectedNode={selectedNode}
            selectedNodeData={selectedNodeData}
            handleInlineSave={handleInlineSave}
            handleTest={handleTest}
            handleRefreshFields={handleRefreshFields}
            isRefreshing={isRefreshing || testMutation.isPending}
            vhost={vhost}
            workerID={workerID}
            availableFields={availableFields}
            incomingPayload={incomingPayload}
            inputSkipped={inputSkipped}
            sources={sources?.data || []}
            sinks={sinks?.data || []}
            upstreamSource={upstreamSource}
            setSettingsOpened={setSettingsOpened}
            updateNodeConfig={updateNodeConfig}
            deleteNode={deleteNode}
            sinkSchema={sinkSchema}
          />
        </PanelBoundary>

        <PanelBoundary name="Flow dialogs">
          <WorkflowModals 
            id={id}
            testMutation={testMutation}
            saveMutation={saveMutation}
            aiFixModalData={aiFixModalData}
            setAIFixModalData={setAIFixModalData}
            saveConfirmOpened={saveConfirmOpened}
            setSaveConfirmOpened={setSaveConfirmOpened}
          />
        </PanelBoundary>

        <UnsavedChangesGuard
          onSave={() => saveMutation.mutateAsync({ leaving: true })}
          restartsOnSave={!isNew && active}
        />
      </Box>
    </WorkflowContext.Provider>
  );
}

export default function WorkflowEditorPage() {
  return (
    <ReactFlowProvider>
      <EditorInner />
    </ReactFlowProvider>
  );
}


