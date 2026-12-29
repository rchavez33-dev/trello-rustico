import { resolveShortcodes } from './emoji.js';

/**
 * Escape-first Markdown renderer returning a branded SafeHtml object (DOM-free).
 * Supports headings, bold, italic, strikethrough, inline/fenced code, lists,
 * blockquotes, horizontal rules, safe links, bare URL autolinking, and safe images.
 */
export function escapeHtml(str) {
  return String(str ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

export function sanitizeUrl(raw, { allowRelativeApi = false } = {}) {
  const trimmed = String(raw || '').trim();
  if (!trimmed) return null;
  if (allowRelativeApi && trimmed.startsWith('/api/attachments/')) {
    return trimmed;
  }
  const lower = trimmed.toLowerCase();
  if (lower.startsWith('http://') || lower.startsWith('https://') || lower.startsWith('mailto:')) {
    return trimmed;
  }
  return null;
}

function renderInline(rawLine) {
  // 1. Escape all raw HTML first so no tag/event handler can ever survive.
  let line = escapeHtml(resolveShortcodes(rawLine));

  // Protect inline code spans from further formatting.
  const codeTokens = [];
  line = line.replace(/`([^`]+)`/g, (_, code) => {
    const idx = codeTokens.length;
    codeTokens.push(`<code>${code}</code>`);
    return `\u0000CODE${idx}\u0000`;
  });

  // Images ![alt](url)
  line = line.replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, (_, alt, url) => {
    const safe = sanitizeUrl(url.replace(/&amp;/g, '&'), { allowRelativeApi: true });
    if (!safe) return alt;
    return `<img src="${escapeHtml(safe)}" alt="${alt}" loading="lazy">`;
  });

  // Links [label](url)
  line = line.replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (_, label, url) => {
    const safe = sanitizeUrl(url.replace(/&amp;/g, '&'));
    if (!safe) return label;
    return `<a href="${escapeHtml(safe)}" target="_blank" rel="noopener noreferrer">${label}</a>`;
  });

  // Autolink bare http(s) URLs not already inside an href/src attribute
  line = line.replace(/(^|[\s(>])(https?:\/\/[^\s<)"']+)/g, (match, prefix, url) => {
    const safe = sanitizeUrl(url.replace(/&amp;/g, '&'));
    if (!safe) return match;
    return `${prefix}<a href="${escapeHtml(safe)}" target="_blank" rel="noopener noreferrer">${url}</a>`;
  });

  // Bold, italic, strikethrough
  line = line.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  line = line.replace(/~~([^~]+)~~/g, '<del>$1</del>');
  line = line.replace(/(^|[^*])\*([^*]+)\*(?!\*)/g, '$1<em>$2</em>');

  // Restore inline code spans
  line = line.replace(/\u0000CODE(\d+)\u0000/g, (_, i) => codeTokens[Number(i)] || '');

  return line;
}

export function renderMarkdown(rawText) {
  const text = String(rawText ?? '').replace(/\r\n?/g, '\n');
  if (!text.trim()) {
    return Object.freeze({ __safeHtml: true, html: '' });
  }

  const lines = text.split('\n');
  const out = [];
  let inCode = false;
  let codeLines = [];
  let listType = null;

  const closeList = () => {
    if (listType) {
      out.push(`</${listType}>`);
      listType = null;
    }
  };

  for (const line of lines) {
    if (line.trim().startsWith('```')) {
      closeList();
      if (!inCode) {
        inCode = true;
        codeLines = [];
      } else {
        out.push(`<pre><code>${escapeHtml(codeLines.join('\n'))}</code></pre>`);
        inCode = false;
        codeLines = [];
      }
      continue;
    }
    if (inCode) {
      codeLines.push(line);
      continue;
    }

    const trimmed = line.trim();
    if (!trimmed) {
      closeList();
      continue;
    }

    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      closeList();
      out.push('<hr>');
      continue;
    }

    const heading = trimmed.match(/^(#{1,3})\s+(.+)$/);
    if (heading) {
      closeList();
      const level = heading[1].length;
      out.push(`<h${level}>${renderInline(heading[2])}</h${level}>`);
      continue;
    }

    if (trimmed.startsWith('> ')) {
      closeList();
      out.push(`<blockquote>${renderInline(trimmed.slice(2))}</blockquote>`);
      continue;
    }

    const ulMatch = trimmed.match(/^[-*+]\s+(.+)$/);
    if (ulMatch) {
      if (listType !== 'ul') {
        closeList();
        listType = 'ul';
        out.push('<ul>');
      }
      out.push(`<li>${renderInline(ulMatch[1])}</li>`);
      continue;
    }

    const olMatch = trimmed.match(/^\d+\.\s+(.+)$/);
    if (olMatch) {
      if (listType !== 'ol') {
        closeList();
        listType = 'ol';
        out.push('<ol>');
      }
      out.push(`<li>${renderInline(olMatch[1])}</li>`);
      continue;
    }

    closeList();
    out.push(`<p>${renderInline(line)}</p>`);
  }

  if (inCode) {
    out.push(`<pre><code>${escapeHtml(codeLines.join('\n'))}</code></pre>`);
  }
  closeList();

  return Object.freeze({ __safeHtml: true, html: out.join('\n') });
}

export function isSafeHtml(value) {
  return Boolean(value && typeof value === 'object' && value.__safeHtml === true && typeof value.html === 'string');
}
