import { MAX_DOCUMENT_BYTES } from '../document-limit.ts';

export { MAX_DOCUMENT_BYTES };

/** Accepted Document types for the OCR Playground. */
export const DOCUMENT_ACCEPT =
  '.pdf,.jpg,.jpeg,.png,.docx,application/pdf,image/jpeg,image/png,application/vnd.openxmlformats-officedocument.wordprocessingml.document';

export const CHOOSE_DOCUMENT = 'Choose a PDF, JPEG, PNG, or DOCX file.';

const MIME_FOR_EXTENSION: Record<string, readonly string[]> = {
  pdf: ['application/pdf'],
  jpg: ['image/jpeg'],
  jpeg: ['image/jpeg'],
  png: ['image/png'],
  docx: ['application/vnd.openxmlformats-officedocument.wordprocessingml.document']
};

function mimeMatchesExtension(file: File, ext: string): boolean {
  if (!file.type) return true;
  const allowed = MIME_FOR_EXTENSION[ext];
  if (!allowed) return false;
  return allowed.includes(file.type.toLowerCase());
}

/** @returns A user-facing message, or null when valid. */
export function validateDocument(file: File): string | null {
  if (file.size === 0) return CHOOSE_DOCUMENT;
  if (file.size > MAX_DOCUMENT_BYTES) return 'Request is too large.';
  const ext = file.name.includes('.') ? file.name.split('.').pop()?.toLowerCase() : '';
  if (!ext || !Object.hasOwn(MIME_FOR_EXTENSION, ext)) {
    return CHOOSE_DOCUMENT;
  }
  if (!mimeMatchesExtension(file, ext)) {
    return CHOOSE_DOCUMENT;
  }
  return null;
}
