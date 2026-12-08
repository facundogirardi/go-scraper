import type { Limits, Preset, ScrapeEvent, Validation } from "./types";

async function errorMessage(resp: Response): Promise<string> {
  try {
    const body = (await resp.json()) as { error?: string };
    if (body.error) return body.error;
  } catch {
    // sin JSON
  }
  return `${resp.status} ${resp.statusText}`;
}

async function getJSON<T>(url: string): Promise<T> {
  const resp = await fetch(url);
  if (!resp.ok) throw new Error(await errorMessage(resp));
  return (await resp.json()) as T;
}

export const presets = () => getJSON<Preset[]>("/api/presets");
export const limits = () => getJSON<Limits>("/api/limits");

export async function validate(yaml: string, signal?: AbortSignal): Promise<Validation> {
  const resp = await fetch("/api/validate", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ yaml }),
    signal,
  });
  if (!resp.ok) throw new Error(await errorMessage(resp));
  return (await resp.json()) as Validation;
}

/** Ejecuta el trabajo y llama a onEvent por cada línea NDJSON a medida que llega. */
export async function scrape(yaml: string, onEvent: (ev: ScrapeEvent) => void, signal: AbortSignal): Promise<void> {
  const resp = await fetch("/api/scrape", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ yaml }),
    signal,
  });
  if (!resp.ok || !resp.body) throw new Error(await errorMessage(resp));

  const reader = resp.body.pipeThrough(new TextDecoderStream()).getReader();
  let buffer = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += value;
    let nl: number;
    while ((nl = buffer.indexOf("\n")) >= 0) {
      const line = buffer.slice(0, nl).trim();
      buffer = buffer.slice(nl + 1);
      if (line) onEvent(JSON.parse(line) as ScrapeEvent);
    }
  }
  if (buffer.trim()) onEvent(JSON.parse(buffer) as ScrapeEvent);
}
