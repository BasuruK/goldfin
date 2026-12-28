/**
 * Shared fetch transport for frontend API clients (CODING_STANDARDS Frontend async).
 */

type RequestErrorKind =
  'timeout' | 'unreachable' | 'rejected' | 'unavailable' | 'provider' | 'canceled';

function requestSignal(timeoutMs: number, callerSignal: AbortSignal | undefined): AbortSignal {
  const timeoutSignal = AbortSignal.timeout(timeoutMs);
  if (!callerSignal) return timeoutSignal;
  return AbortSignal.any([callerSignal, timeoutSignal]);
}

/** The body as a JSON object, or null when it is not one. A body that does not arrive throws. */
async function readJsonRecord(response: Response): Promise<Record<string, unknown> | null> {
  let body: unknown = null;
  try {
    body = await response.json();
  } catch (error) {
    // Only bad JSON is the server's answer; a timeout or a dropped connection is not.
    if (!(error instanceof SyntaxError)) throw error;
  }
  return isJsonRecord(body) ? body : null;
}

export interface FetchApiRequestOptions {
  path: string;
  init: RequestInit;
  timeoutMs: number;
  callerSignal?: AbortSignal;
  messages: Record<Exclude<RequestErrorKind, 'canceled' | 'provider'>, string>;
  createError: (kind: RequestErrorKind, message: string) => Error;
  canceledKind?: RequestErrorKind;
  canceledMessage?: string;
  httpTimeoutStatuses?: boolean;
  /** When set, HTTP 502 uses kind `provider` and may carry the server `message`. */
  surface502ProviderMessage?: boolean;
  providerFallback?: string;
  statusMessage?: (status: number) => string;
}

/** A fetch that threw: the caller's cancel (when the caller maps one), a timeout, or no connection. */
function transportError(error: unknown, options: FetchApiRequestOptions): Error {
  const name = error instanceof Error ? error.name : '';
  if (name === 'AbortError' && options.canceledKind && options.canceledMessage) {
    return options.createError(options.canceledKind, options.canceledMessage);
  }
  const kind = name === 'TimeoutError' ? 'timeout' : 'unreachable';
  return options.createError(kind, options.messages[kind]);
}

function statusErrorKind(
  status: number,
  options: Pick<FetchApiRequestOptions, 'httpTimeoutStatuses' | 'surface502ProviderMessage'>
): 'timeout' | 'unavailable' | 'rejected' | 'provider' {
  if (options.httpTimeoutStatuses && (status === 408 || status === 504)) return 'timeout';
  if (status === 502 && options.surface502ProviderMessage) return 'provider';
  return status >= 500 ? 'unavailable' : 'rejected';
}

function statusFallback(
  kind: ReturnType<typeof statusErrorKind>,
  status: number,
  options: FetchApiRequestOptions
): string {
  if (options.statusMessage) return options.statusMessage(status);
  if (kind === 'provider') return options.providerFallback ?? options.messages.unavailable;
  return options.messages[kind];
}

/** An error status. Rejections and probe 502s may carry the server's own message. */
function statusError(
  status: number,
  record: Record<string, unknown> | null,
  options: FetchApiRequestOptions
): Error {
  const kind = statusErrorKind(status, options);
  const serverMessage = typeof record?.message === 'string' ? record.message : null;
  const message =
    (kind === 'rejected' || kind === 'provider') && serverMessage
      ? serverMessage
      : statusFallback(kind, status, options);
  return options.createError(kind, message);
}

export async function fetchApiRequest(
  options: FetchApiRequestOptions
): Promise<{ response: Response; record: Record<string, unknown> | null }> {
  let response: Response;
  let record: Record<string, unknown> | null;
  try {
    response = await fetch(options.path, {
      ...options.init,
      signal: requestSignal(options.timeoutMs, options.callerSignal)
    });
    record = await readJsonRecord(response).catch((error: unknown) => {
      // An error status already says what happened, with or without its body.
      if (response.ok) throw error;
      return null;
    });
  } catch (error) {
    throw transportError(error, options);
  }
  if (!response.ok) throw statusError(response.status, record, options);
  return { response, record };
}

export type ApiErrorKind = 'timeout' | 'unreachable' | 'rejected' | 'unavailable' | 'malformed';

/** A failed request to a Goldfin JSON route, carrying the mapped message the UI shows. */
export class ApiError extends Error {
  readonly kind: ApiErrorKind;

  constructor(kind: ApiErrorKind, message: string) {
    super(message);
    this.name = 'ApiError';
    this.kind = kind;
  }
}

/** The mapped message for an API failure, or the caller's fallback for anything else. */
export function messageFor(error: unknown, fallback: string): string {
  return error instanceof ApiError ? error.message : fallback;
}

const API_REQUEST_TIMEOUT_MS = 10_000;

const API_MESSAGES = {
  timeout: 'The request timed out. Try again.',
  unreachable: 'Could not reach the API. Check that Goldfin is running, then try again.',
  unavailable: 'Goldfin is unavailable right now. Try again.',
  malformed: 'Goldfin returned an unexpected response.'
};

export function malformed(): ApiError {
  return new ApiError('malformed', API_MESSAGES.malformed);
}

export function isJsonRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

/**
 * One request to a Goldfin JSON route. `rejected` is the caller's message for a 4xx
 * that carries no server message (CODING_STANDARDS Caller-neutral errors).
 * A route whose server budget is longer than the default passes its own `timeoutMs`.
 */
export async function requestJson(
  path: string,
  rejected: string,
  init: RequestInit = {},
  timeoutMs = API_REQUEST_TIMEOUT_MS
): Promise<Record<string, unknown>> {
  const { record } = await fetchApiRequest({
    path,
    init,
    timeoutMs,
    messages: { ...API_MESSAGES, rejected },
    // No canceledKind is passed, so fetchApiRequest never reports 'canceled' here.
    createError: (kind, message) =>
      new ApiError(
        kind === 'canceled' ? 'malformed' : kind === 'provider' ? 'unavailable' : kind,
        message
      )
  });
  if (!record) throw malformed();
  return record;
}

/** DELETE and other routes that succeed with 204 No Content; any other success is malformed. */
export async function requestNoContent(
  path: string,
  rejected: string,
  init: RequestInit = {},
  timeoutMs = API_REQUEST_TIMEOUT_MS
): Promise<void> {
  const { response } = await fetchApiRequest({
    path,
    init,
    timeoutMs,
    messages: { ...API_MESSAGES, rejected },
    createError: (kind, message) =>
      new ApiError(
        kind === 'canceled' ? 'malformed' : kind === 'provider' ? 'unavailable' : kind,
        message
      )
  });
  // A 200 here could be a proxy or a fallback page, which confirms nothing.
  if (response.status !== 204) throw malformed();
}
