import type { WorkflowNodeDraft } from './api.ts';
import { layeredLayout } from './graph.ts';

const layerGap = 56;
const nodeGap = 12;
/** Fits kind, name, and optional Probe status chip inside each dag node. */
const boxH = 88;
const padX = 0;
const padY = 0;

function boxW(label: string): number {
  const len = label.length;
  return Math.min(220, Math.max(120, len * 7.2 + 64));
}

interface DagBox {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface DagGeometry {
  width: number;
  height: number;
  positions: Record<string, DagBox>;
  layout: string[][];
}

export function dagGeometry(nodes: WorkflowNodeDraft[]): DagGeometry {
  const layout = layeredLayout(nodes);
  const byId = Object.fromEntries(nodes.map(node => [node.id, node])) as Record<string, WorkflowNodeDraft>;
  const rowWidths = layout.map(layer =>
    layer.reduce((sum, id, i) => {
      const w = boxW((byId[id]?.name.trim() || id).slice(0, 80));
      return sum + w + (i > 0 ? nodeGap : 0);
    }, 0)
  );
  const maxRow = Math.max(120, ...rowWidths);
  const positions: Record<string, DagBox> = {};
  layout.forEach((layer, layerIndex) => {
    const y = padY + layerIndex * (boxH + layerGap);
    const widths = layer.map(id => boxW((byId[id]?.name.trim() || id).slice(0, 80)));
    const rowWidth = widths.reduce((sum, w, i) => sum + w + (i > 0 ? nodeGap : 0), 0);
    let x = padX + Math.max(0, (maxRow - rowWidth) / 2);
    layer.forEach((id, i) => {
      const w = widths[i] ?? 120;
      positions[id] = { x, y, w, h: boxH };
      x += w + nodeGap;
    });
  });
  let width = maxRow + padX * 2;
  let height = padY * 2;
  if (layout.length > 0) {
    height = padY * 2 + layout.length * boxH + (layout.length - 1) * layerGap;
  } else {
    height = 80;
    width = 200;
  }
  return { width, height, positions, layout };
}