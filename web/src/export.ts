import type { Item } from "./types";

function save(content: string, type: string, filename: string): void {
  const url = URL.createObjectURL(new Blob([content], { type }));
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function csvCell(v: string, sep: string): string {
  return /["\r\n]/.test(v) || v.includes(sep) ? `"${v.replaceAll('"', '""')}"` : v;
}

/** CSV con BOM para que Excel respete los acentos. */
export function toCSV(items: Item[], columns: string[], sep = ","): string {
  const rows = [columns.map((c) => csvCell(c, sep)).join(sep)];
  for (const it of items) rows.push(columns.map((c) => csvCell(it[c] ?? "", sep)).join(sep));
  return "﻿" + rows.join("\r\n") + "\r\n";
}

export function download(items: Item[], columns: string[], format: "csv" | "csv-excel" | "json" | "jsonl", name: string): void {
  const base = name || "resultado";
  switch (format) {
    case "csv":
      return save(toCSV(items, columns, ","), "text/csv;charset=utf-8", `${base}.csv`);
    case "csv-excel":
      return save(toCSV(items, columns, ";"), "text/csv;charset=utf-8", `${base}.csv`);
    case "json":
      return save(JSON.stringify(items, null, 2), "application/json", `${base}.json`);
    case "jsonl":
      return save(items.map((i) => JSON.stringify(i)).join("\n") + "\n", "application/x-ndjson", `${base}.jsonl`);
  }
}
