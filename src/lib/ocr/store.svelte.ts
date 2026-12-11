import { connectorKind } from '../connector-kind.ts';
import {
  listConnectors,
  type SavedConnector
} from '#lib/connectors/api.ts';
import { ApiError } from '#lib/request-core.ts';
import { OcrError, pagesHint, pickConnectorId, planAnalysis, submitOcr, type AnalysisPlan } from './api.ts';

interface ExtractionView {
  content: string;
  pages: number;
  characters: number;
  elapsedSeconds: string;
  sourceName: string;
}

interface PlaygroundStoreState {
  connectors: SavedConnector[];
  listState: 'idle' | 'loading' | 'loaded' | 'failed';
  listError: string;
  connectorId: string;
  modelId: string;
  document: File | null;
  documentError: string;
  busy: boolean;
  statusLabel: string;
  statusHint: string;
  error: string;
  stoppedNotice: string;
  extraction: ExtractionView | null;
}

export const playgroundStore = $state<PlaygroundStoreState>({
  connectors: [],
  listState: 'idle',
  listError: '',
  connectorId: '',
  modelId: '',
  document: null,
  documentError: '',
  busy: false,
  statusLabel: 'Idle',
  statusHint: 'Choose a Connector and Document.',
  error: '',
  stoppedNotice: '',
  extraction: null
});

let activeOperation = 0;
let listOperation = 0;
let abortController: AbortController | null = null;
let startedAt: number | null = null;
let elapsedTimer: ReturnType<typeof setInterval> | null = null;

function selectedConnector(): SavedConnector | undefined {
  return playgroundStore.connectors.find(connector => connector.id === playgroundStore.connectorId);
}

function enabledModelIds(connector: SavedConnector | undefined): string[] {
  return connector?.models?.filter(model => model.enabled).map(model => model.id) ?? [];
}

function syncModelId(): void {
  const enabled = enabledModelIds(selectedConnector());
  const current = playgroundStore.modelId;
  playgroundStore.modelId = enabled.includes(current) ? current : (enabled[0] ?? '');
}

function clearElapsedTimer(): void {
  if (elapsedTimer) clearInterval(elapsedTimer);
  elapsedTimer = null;
}

function resetBusyUi(): void {
  playgroundStore.busy = false;
  clearElapsedTimer();
  startedAt = null;
}

export async function loadOcrConnectors(): Promise<void> {
  const operation = ++listOperation;
  playgroundStore.listState = 'loading';
  playgroundStore.listError = '';
  try {
    const all = await listConnectors();
    if (operation !== listOperation) return;

    playgroundStore.connectors = all.filter(connector => connectorKind(connector) === 'ocr');
    playgroundStore.listState = 'loaded';
    playgroundStore.connectorId = pickConnectorId(playgroundStore.connectorId, playgroundStore.connectors);
    syncModelId();
  } catch (error) {
    if (operation !== listOperation) return;
    playgroundStore.listState = 'failed';
    playgroundStore.listError = error instanceof ApiError ? error.message : 'Could not load Connectors. Try again.';
  }
}

export function clearOcrExtraction(): void {
  playgroundStore.extraction = null;
  playgroundStore.error = '';
  playgroundStore.stoppedNotice = '';
  playgroundStore.statusLabel = 'Idle';
  playgroundStore.statusHint = 'Choose a Connector and Document.';
}

export function selectOcrConnector(connectorId: string): void {
  playgroundStore.connectorId = connectorId;
  const enabled = enabledModelIds(selectedConnector());
  playgroundStore.modelId = enabled[0] ?? '';
}

export function disposePlayground(): void {
  invalidateOperation();
  listOperation += 1;
  abortController?.abort();
  abortController = null;
  resetBusyUi();
  playgroundStore.document = null;
  playgroundStore.documentError = '';
  playgroundStore.connectorId = '';
  playgroundStore.modelId = '';
  playgroundStore.error = '';
  playgroundStore.stoppedNotice = '';
  playgroundStore.extraction = null;
  playgroundStore.statusLabel = 'Idle';
  playgroundStore.statusHint = 'Choose a Connector and Document.';
}

function invalidateOperation(): void {
  activeOperation += 1;
}

function tickElapsed(): void {
  if (!startedAt || !playgroundStore.busy) return;
  const seconds = ((Date.now() - startedAt) / 1000).toFixed(1);
  playgroundStore.statusHint = `${seconds}s elapsed`;
}

function isStale(operation: number): boolean {
  return operation !== activeOperation;
}

function showInvalidPlan(plan: Extract<AnalysisPlan, { kind: 'invalid' }>): void {
  if (plan.field === 'document') playgroundStore.documentError = plan.message;
  else playgroundStore.error = plan.message;
}

function beginOcrRun(): number {
  const operation = ++activeOperation;
  abortController?.abort();
  abortController = new AbortController();
  playgroundStore.extraction = null;
  playgroundStore.busy = true;
  playgroundStore.statusLabel = 'Running';
  playgroundStore.statusHint = 'Submitting Document…';
  startedAt = Date.now();
  clearElapsedTimer();
  elapsedTimer = setInterval(tickElapsed, 100);
  return operation;
}

async function executeOcrRun(plan: Extract<AnalysisPlan, { kind: 'run' }>, operation: number): Promise<void> {
  try {
    const result = await submitOcr(plan.connectorId, plan.document, plan.modelId, abortController?.signal);
    if (isStale(operation)) return;
    const elapsedSeconds = ((Date.now() - (startedAt ?? Date.now())) / 1000).toFixed(1);
    playgroundStore.extraction = {
      content: result.content,
      pages: result.pages,
      characters: result.content.length,
      elapsedSeconds,
      sourceName: plan.document.name
    };
    playgroundStore.statusLabel = 'Succeeded';
    playgroundStore.statusHint = pagesHint(result.pages);
    resetBusyUi();
  } catch (error) {
    if (isStale(operation)) return;
    resetBusyUi();
    playgroundStore.statusLabel = 'Failed';
    playgroundStore.statusHint = 'See the message below.';
    playgroundStore.error = error instanceof OcrError ? error.message : 'Could not run OCR. Try again.';
  } finally {
    if (!isStale(operation)) abortController = null;
  }
}

export async function analyzeDocument(): Promise<void> {
  if (playgroundStore.busy) return;
  playgroundStore.error = '';
  playgroundStore.stoppedNotice = '';
  const plan = planAnalysis(
    playgroundStore.document,
    playgroundStore.connectorId,
    selectedConnector(),
    playgroundStore.modelId
  );
  if (plan.kind === 'invalid') {
    showInvalidPlan(plan);
    return;
  }

  playgroundStore.modelId = plan.modelId ?? '';
  await executeOcrRun(plan, beginOcrRun());
}

export function stopAnalyze(): void {
  if (!playgroundStore.busy) return;
  invalidateOperation();
  abortController?.abort();
  abortController = null;
  resetBusyUi();
  playgroundStore.statusLabel = 'Stopped';
  playgroundStore.statusHint = 'Browser request aborted';
  playgroundStore.stoppedNotice = 'Stopped locally. Azure may still process a submitted operation.';
}

export function downloadExtraction(): void {
  const content = playgroundStore.extraction?.content;
  if (!content) return;
  const baseName = playgroundStore.extraction?.sourceName ?? 'document';
  const stem = baseName.replace(/\.(pdf|jpe?g|png|docx)$/i, '') || 'document';
  const url = URL.createObjectURL(new Blob([content], { type: 'text/plain' }));
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `${stem}.txt`;
  anchor.click();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}
