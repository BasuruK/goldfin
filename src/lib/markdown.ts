import DOMPurify from 'isomorphic-dompurify';
import { marked } from 'marked';

marked.setOptions({
  gfm: true,
  breaks: false
});

export function renderMarkdown(source: string): string {
  if (!source.trim()) return '';
  const raw = marked.parse(source, { async: false });
  if (typeof raw !== 'string') return '';
  return DOMPurify.sanitize(raw, { USE_PROFILES: { html: true } });
}