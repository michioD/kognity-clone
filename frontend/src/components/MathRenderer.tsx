"use client";

import React, { useMemo } from "react";
import katex from "katex";

function escapeHtml(str: string): string {
  return str
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function renderKatexSafe(tex: string, displayMode: boolean): string {
  try {
    return katex.renderToString(tex.trim(), {
      displayMode,
      throwOnError: false,
      strict: false,
    });
  } catch {
    return `<code class="text-rose-600">${escapeHtml(tex)}</code>`;
  }
}

function renderInline(line: string): string {
  // Replace inline images first: ![alt](url)
  const placeholders: string[] = [];
  let work = line.replace(/!\[([^\]]*)\]\(([^)]+)\)/g, (_m, alt, url) => {
    const idx = placeholders.length;
    const safeUrl = url.startsWith("/") || url.startsWith("http") ? escapeHtml(url) : "";
    placeholders.push(
      `<figure class="my-3 rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-800/70 p-2 inline-block max-w-full">` +
        `<img src="${safeUrl}" alt="${escapeHtml(alt)}" class="max-h-96 rounded object-contain bg-white" />` +
        (alt ? `<figcaption class="mt-1 text-xs text-slate-500 dark:text-slate-400">${escapeHtml(alt)}</figcaption>` : "") +
        `</figure>`
    );
    return `@@PH_${idx}@@`;
  });

  // Inline code
  work = work.replace(/`([^`]+)`/g, (_m, code) => {
    const idx = placeholders.length;
    placeholders.push(
      `<code class="rounded bg-slate-100 dark:bg-slate-800 px-1.5 py-0.5 font-mono text-[0.85em] text-slate-800 dark:text-slate-200">${escapeHtml(code)}</code>`
    );
    return `@@PH_${idx}@@`;
  });

  // Display math $$...$$ inside a line
  work = work.replace(/\$\$([\s\S]+?)\$\$/g, (_m, tex) => {
    const idx = placeholders.length;
    placeholders.push(`<div class="my-2 overflow-x-auto">${renderKatexSafe(tex, true)}</div>`);
    return `@@PH_${idx}@@`;
  });

  // Inline math $...$
  work = work.replace(/\$([^$\n]+?)\$/g, (_m, tex) => {
    const idx = placeholders.length;
    placeholders.push(renderKatexSafe(tex, false));
    return `@@PH_${idx}@@`;
  });

  work = escapeHtml(work);
  work = work.replace(/\*\*([^*]+)\*\*/g, "<strong class='font-semibold text-slate-900 dark:text-slate-100'>$1</strong>");
  work = work.replace(/\*([^*]+)\*/g, "<em>$1</em>");

  placeholders.forEach((html, idx) => {
    work = work.replace(`@@PH_${idx}@@`, html);
  });
  return work;
}

function markdownToHtml(md: string): string {
  if (!md) return "";
  const lines = md.replace(/\r\n/g, "\n").split("\n");
  const out: string[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    // Fenced code block
    if (line.trim().startsWith("```")) {
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith("```")) {
        codeLines.push(lines[i]);
        i++;
      }
      i++;
      out.push(
        `<pre class="my-3 overflow-x-auto rounded-lg bg-slate-900 p-3 text-xs text-slate-100 font-mono"><code>${escapeHtml(
          codeLines.join("\n")
        )}</code></pre>`
      );
      continue;
    }

    // Multi-line display math $$
    if (line.trim() === "$$") {
      const mathLines: string[] = [];
      i++;
      while (i < lines.length && lines[i].trim() !== "$$") {
        mathLines.push(lines[i]);
        i++;
      }
      i++;
      out.push(`<div class="my-3 overflow-x-auto">${renderKatexSafe(mathLines.join("\n"), true)}</div>`);
      continue;
    }

    // Markdown table
    if (line.trim().startsWith("|") && i + 1 < lines.length && lines[i + 1].trim().startsWith("|") && lines[i + 1].includes("---")) {
      const headerCells = line
        .trim()
        .replace(/^\||\|$/g, "")
        .split("|")
        .map((c) => `<th class="border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-800 px-3 py-1.5 text-left text-xs font-semibold text-slate-700 dark:text-slate-200">${renderInline(c.trim())}</th>`)
        .join("");
      i += 2;
      const bodyRows: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith("|")) {
        const rowCells = lines[i]
          .trim()
          .replace(/^\||\|$/g, "")
          .split("|")
          .map((c) => `<td class="border border-slate-200 dark:border-slate-700 px-3 py-1.5 text-xs text-slate-700 dark:text-slate-300">${renderInline(c.trim())}</td>`)
          .join("");
        bodyRows.push(`<tr>${rowCells}</tr>`);
        i++;
      }
      out.push(
        `<div class="my-3 overflow-x-auto"><table class="w-full border-collapse rounded-lg overflow-hidden"><thead><tr>${headerCells}</tr></thead><tbody>${bodyRows.join("")}</tbody></table></div>`
      );
      continue;
    }

    // Headings
    const headingMatch = line.match(/^(#{1,4})\s+(.*)$/);
    if (headingMatch) {
      const level = headingMatch[1].length;
      const cls =
        level === 1
          ? "text-lg font-bold mt-4 mb-2 text-slate-900 dark:text-slate-100"
          : level === 2
          ? "text-base font-bold mt-3 mb-1.5 text-slate-900 dark:text-slate-100"
          : "text-sm font-semibold mt-2.5 mb-1 text-slate-800 dark:text-slate-200";
      out.push(`<h${level} class="${cls}">${renderInline(headingMatch[2])}</h${level}>`);
      i++;
      continue;
    }

    // Unordered list
    if (/^\s*[-*]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
        items.push(`<li class="ml-5 list-disc leading-relaxed">${renderInline(lines[i].replace(/^\s*[-*]\s+/, ""))}</li>`);
        i++;
      }
      out.push(`<ul class="my-2 space-y-1">${items.join("")}</ul>`);
      continue;
    }

    // Ordered list
    if (/^\s*\d+\.\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        items.push(`<li class="ml-5 list-decimal leading-relaxed">${renderInline(lines[i].replace(/^\s*\d+\.\s+/, ""))}</li>`);
        i++;
      }
      out.push(`<ol class="my-2 space-y-1">${items.join("")}</ol>`);
      continue;
    }

    if (!line.trim()) {
      i++;
      continue;
    }

    out.push(`<p class="my-1.5 leading-relaxed text-slate-800 dark:text-slate-200">${renderInline(line)}</p>`);
    i++;
  }

  return out.join("\n");
}

export function MathRenderer({ content, className = "" }: { content: string; className?: string }) {
  const html = useMemo(() => markdownToHtml(content || ""), [content]);
  return <div className={`text-sm ${className}`} dangerouslySetInnerHTML={{ __html: html }} />;
}
