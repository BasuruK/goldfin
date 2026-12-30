/**
 * Dataset API client: Datasets and the Documents they hold.
 */

import { isJsonRecord, malformed, requestJson, requestNoContent } from '../request-core.ts';

const DATASETS_PATH = '/api/v1/datasets';
const REJECTED = 'The Dataset request was rejected.';
// Outlasts the server's 2-minute delete budget by the 30 s it allows itself to answer.
const DELETE_DATASET_TIMEOUT_MS = 150_000;
// Outlasts the server's 5-minute upload budget by the same 30 s.
const UPLOAD_TIMEOUT_MS = 330_000;

interface Dataset {
  id: string;
  name: string;
  createdAt: string;
}

export const TEST_DATA_PATH = '/evaluations/test-data/';
export const datasetHref = (id: string) => `${TEST_DATA_PATH}?dataset=${encodeURIComponent(id)}`;

export interface DatasetSummary extends Dataset {
  documentCount: number;
}

export interface DatasetDocument {
  id: string;
  name: string;
  mediaType: string;
  size: number;
  uploadedAt: string;
}

export interface DatasetDetail extends Dataset {
  documents: DatasetDocument[];
}

// The server stores sizes and counts as whole numbers, and no Document is empty.
function isWholeFrom(min: number, value: unknown): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value >= min;
}

function parseDataset(record: Record<string, unknown>): Dataset {
  const { id, name, createdAt } = record;
  if (typeof id !== 'string' || typeof name !== 'string' || typeof createdAt !== 'string') {
    throw malformed();
  }
  return { id, name, createdAt };
}

function parseSummary(value: unknown): DatasetSummary {
  if (!isJsonRecord(value) || !isWholeFrom(0, value.documentCount)) throw malformed();
  return { ...parseDataset(value), documentCount: value.documentCount };
}

function parseDocument(value: unknown): DatasetDocument {
  if (!isJsonRecord(value)) throw malformed();
  const { id, name, mediaType, size, uploadedAt } = value;
  if (
    typeof id !== 'string' ||
    typeof name !== 'string' ||
    typeof mediaType !== 'string' ||
    !isWholeFrom(1, size) ||
    typeof uploadedAt !== 'string'
  ) {
    throw malformed();
  }
  return { id, name, mediaType, size, uploadedAt };
}

function parseDetail(value: unknown): DatasetDetail {
  if (!isJsonRecord(value) || !Array.isArray(value.documents)) throw malformed();
  return { ...parseDataset(value), documents: value.documents.map(parseDocument) };
}

function datasetPath(datasetId: string): string {
  return `${DATASETS_PATH}/${encodeURIComponent(datasetId)}`;
}

export async function listDatasets(): Promise<DatasetSummary[]> {
  const { datasets } = await requestJson(DATASETS_PATH, REJECTED);
  if (!Array.isArray(datasets)) throw malformed();
  return datasets.map(parseSummary);
}

const JSON_HEADERS = { 'Content-Type': 'application/json; charset=utf-8' };

export async function createDataset(name: string): Promise<DatasetSummary> {
  const record = await requestJson(DATASETS_PATH, REJECTED, {
    method: 'POST',
    headers: JSON_HEADERS,
    body: JSON.stringify({ name })
  });
  return parseSummary(record);
}

export async function getDataset(datasetId: string): Promise<DatasetDetail> {
  return parseDetail(await requestJson(datasetPath(datasetId), REJECTED));
}

export async function renameDataset(datasetId: string, name: string): Promise<DatasetSummary> {
  const record = await requestJson(datasetPath(datasetId), REJECTED, {
    method: 'PATCH',
    headers: JSON_HEADERS,
    body: JSON.stringify({ name })
  });
  return parseSummary(record);
}

export async function deleteDataset(datasetId: string): Promise<void> {
  await requestNoContent(
    datasetPath(datasetId),
    REJECTED,
    { method: 'DELETE' },
    DELETE_DATASET_TIMEOUT_MS
  );
}

/** One request per file, so a refusal (an `ApiError` of kind `rejected`) names why that file was refused. */
export async function uploadDocument(datasetId: string, file: File): Promise<DatasetDocument> {
  const form = new FormData();
  form.set('document', file, file.name);
  const record = await requestJson(
    `${datasetPath(datasetId)}/documents`,
    'The Document was rejected.',
    { method: 'POST', body: form },
    UPLOAD_TIMEOUT_MS
  );
  return parseDocument(record);
}

export async function deleteDocument(datasetId: string, documentId: string): Promise<void> {
  await requestNoContent(
    `${datasetPath(datasetId)}/documents/${encodeURIComponent(documentId)}`,
    'The Document request was rejected.',
    { method: 'DELETE' }
  );
}
