import "./theme.css";
import "./app.css";
import * as api from "./api";
import { byId, fmt, h } from "./dom";
import { download } from "./export";
import { setupTheme } from "./theme";
import type { Item, ScrapeEvent, Stats } from "./types";

setupTheme(document.getElementById("theme"));

const form = byId<HTMLFormElement>("form");
const presetSelect = byId<HTMLSelectElement>("preset");
const yamlArea = byId<HTMLTextAreaElement>("yaml");
const validity = byId<HTMLSpanElement>("validity");
const limitsList = byId<HTMLUListElement>("limits");
const runButton = byId<HTMLButtonElement>("run");
const stopButton = byId<HTMLButtonElement>("stop");
const result = byId<HTMLDivElement>("result");

// ---------- ejemplos y límites ----------

async function init(): Promise<void> {
  try {
    const [presets, limits] = await Promise.all([api.presets(), api.limits()]);
    presetSelect.replaceChildren(...presets.map((p) => h("option", { value: p.nombre }, p.nombre)));
    const byName = new Map(presets.map((p) => [p.nombre, p.yaml]));
    const load = () => {
      yamlArea.value = byName.get(presetSelect.value) ?? "";
      void runValidate();
    };
    presetSelect.addEventListener("change", load);

    // #ejemplo=citas carga ese ejemplo; con &ejecutar además lo corre (links para compartir la demo).
    const params = new URLSearchParams(location.hash.slice(1));
    const wanted = params.get("ejemplo");
    if (wanted && byName.has(wanted)) presetSelect.value = wanted;
    load();
    if (wanted && params.has("ejecutar")) form.requestSubmit();

    const chips: string[] = [
      `${limits.max_paginas} páginas`,
      `profundidad ${limits.max_profundidad}`,
      `${limits.concurrencia} workers`,
      `${limits.pedidos_por_segundo} req/s por host`,
      `${limits.segundos_por_trabajo} s por trabajo`,
    ];
    const hosts = limits.hosts_permitidos ?? [];
    chips.push(hosts.length ? `solo ${hosts.join(", ")}` : "cualquier sitio público");
    limitsList.replaceChildren(...chips.map((c) => h("li", { class: "chip" }, c)));
  } catch (e) {
    showError(message(e));
  }
}

// ---------- validación en vivo ----------

let validateTimer: number | undefined;
let validateAbort: AbortController | null = null;

async function runValidate(): Promise<void> {
  validateAbort?.abort();
  validateAbort = new AbortController();
  try {
    const v = await api.validate(yamlArea.value, validateAbort.signal);
    setValidity(`válido · ${v.campos.length - 1} campos`, "ok", (v.avisos ?? []).join("\n"));
  } catch (e) {
    if (e instanceof DOMException && e.name === "AbortError") return;
    setValidity("con errores", "err", message(e));
  }
}

function setValidity(text: string, tone: string, title: string): void {
  validity.textContent = text;
  validity.className = `badge ${tone}`;
  validity.title = title;
}

yamlArea.addEventListener("input", () => {
  window.clearTimeout(validateTimer);
  setValidity("validando…", "muted", "");
  validateTimer = window.setTimeout(() => void runValidate(), 350);
});

// Tab inserta dos espacios en lugar de salir del editor.
yamlArea.addEventListener("keydown", (e) => {
  if (e.key !== "Tab" || e.shiftKey) return;
  e.preventDefault();
  yamlArea.setRangeText("  ", yamlArea.selectionStart, yamlArea.selectionEnd, "end");
});

// ---------- ejecución ----------

interface Run {
  name: string;
  columns: string[];
  items: Item[];
  started: number;
}

let abort: AbortController | null = null;
let filter = "";

function message(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

function showError(msg: string): void {
  result.replaceChildren(h("div", { class: "error", role: "alert" }, h("strong", {}, "Error: "), msg));
}

function jobName(yaml: string): string {
  return /^name:\s*["']?([\w.-]+)/m.exec(yaml)?.[1] ?? "resultado";
}

function isURL(v: string): boolean {
  return /^https?:\/\//.test(v);
}

function cell(col: string, v: string): HTMLTableCellElement {
  if (isURL(v)) {
    const short = v.replace(/^https?:\/\//, "");
    return h("td", { class: "mono" }, h("a", { href: v, target: "_blank", rel: "noopener noreferrer", title: v }, short.length > 60 ? short.slice(0, 57) + "…" : short));
  }
  return h("td", { class: v.length > 60 ? "wrap" : col.startsWith("_") ? "mono" : undefined }, v);
}

function row(run: Run, it: Item, i: number): HTMLTableRowElement {
  return h("tr", { class: "row-in" }, h("td", { class: "num" }, i + 1), ...run.columns.map((c) => cell(c, it[c] ?? "")));
}

function matches(it: Item, f: string): boolean {
  return Object.values(it).some((v) => v.toLowerCase().includes(f));
}

function stat(label: string, value: string | number, tone = ""): HTMLElement {
  return h("div", { class: `stat ${tone}` }, h("span", { class: "value" }, value), h("span", { class: "label" }, label));
}

/** Arma el panel de resultados y devuelve funciones para actualizarlo durante la corrida. */
function mountRun(run: Run, notices: string[]) {
  const status = h("span", { class: "badge accent live" }, "scrapeando");
  const itemsValue = h("span", { class: "value" }, "0");
  const timeValue = h("span", { class: "value" }, "0,0 s");
  const rateValue = h("span", { class: "value" }, "—");
  const stats = h(
    "div",
    { class: "stats" },
    h("div", { class: "stat" }, itemsValue, h("span", { class: "label" }, "ítems")),
    h("div", { class: "stat" }, timeValue, h("span", { class: "label" }, "tiempo")),
    h("div", { class: "stat" }, rateValue, h("span", { class: "label" }, "ítems / s")),
  );

  const tbody = h("tbody", {});
  const search = h("input", { type: "search", placeholder: "Filtrar resultados…", "aria-label": "Filtrar resultados", value: filter });
  const counter = h("span", { class: "muted" }, "");
  const redraw = () => {
    const f = filter.trim().toLowerCase();
    const shown: HTMLTableRowElement[] = [];
    run.items.forEach((it, i) => {
      if (!f || matches(it, f)) shown.push(row(run, it, i));
    });
    tbody.replaceChildren(...shown);
    counter.textContent = f ? `${shown.length} de ${run.items.length}` : "";
  };
  search.addEventListener("input", () => {
    filter = search.value;
    redraw();
  });

  const exportSelect = h(
    "select",
    { "aria-label": "Formato de exportación" },
    h("option", { value: "csv" }, "CSV"),
    h("option", { value: "csv-excel" }, "CSV para Excel (;)"),
    h("option", { value: "json" }, "JSON"),
    h("option", { value: "jsonl" }, "JSON Lines"),
  );
  const exportButton = h("button", { type: "button", disabled: true }, "Descargar");
  exportButton.addEventListener("click", () =>
    download(run.items, run.columns, exportSelect.value as "csv" | "csv-excel" | "json" | "jsonl", run.name),
  );

  result.replaceChildren(
    h(
      "div",
      { class: "result-head fade-in" },
      h("h2", {}, h("code", {}, run.name), " "),
      status,
    ),
    stats,
    ...notices.map((n) => h("p", { class: "notice block" }, n)),
    h("div", { class: "row-between block" }, h("div", { class: "actions" }, search, counter), h("div", { class: "actions" }, exportSelect, exportButton)),
    h(
      "div",
      { class: "table-wrap block" },
      h("table", {}, h("thead", {}, h("tr", {}, h("th", { class: "num" }, "#"), ...run.columns.map((c) => h("th", { scope: "col" }, c)))), tbody),
    ),
  );

  const tick = window.setInterval(() => {
    const secs = (performance.now() - run.started) / 1000;
    timeValue.textContent = `${secs.toLocaleString("es-AR", { minimumFractionDigits: 1, maximumFractionDigits: 1 })} s`;
    rateValue.textContent = secs > 0.5 ? (run.items.length / secs).toFixed(1) : "—";
  }, 100);

  return {
    add(it: Item) {
      run.items.push(it);
      itemsValue.textContent = fmt.format(run.items.length);
      exportButton.disabled = false;
      const f = filter.trim().toLowerCase();
      if (!f || matches(it, f)) tbody.append(row(run, it, run.items.length - 1));
    },
    finish(final: Stats | null, durationMs: number | undefined, reason: string | undefined, cancelled: boolean) {
      window.clearInterval(tick);
      status.className = cancelled ? "badge warn" : "badge ok";
      status.textContent = cancelled ? "detenido" : "terminado";
      if (final) {
        const secs = (durationMs ?? performance.now() - run.started) / 1000;
        stats.replaceChildren(
          stat("ítems", fmt.format(final.items)),
          stat("páginas", fmt.format(final.pages)),
          stat("tiempo", `${secs.toLocaleString("es-AR", { maximumFractionDigits: 1 })} s`),
          stat("ítems / s", secs > 0 ? (final.items / secs).toFixed(1) : "—"),
          stat("errores", final.errors, final.errors > 0 ? "warn" : "ok"),
          stat("robots.txt", final.skipped, final.skipped > 0 ? "warn" : ""),
        );
      }
      if (reason) stats.after(h("p", { class: "notice block" }, reason));
    },
  };
}

function setRunning(running: boolean): void {
  runButton.disabled = running;
  stopButton.hidden = !running;
  runButton.replaceChildren(
    running ? h("span", { class: "spinner", "aria-hidden": "true" }) : document.createTextNode("▶"),
    running ? " Scrapeando…" : " Ejecutar",
  );
}

form.addEventListener("submit", async (e) => {
  e.preventDefault();
  abort?.abort();
  abort = new AbortController();
  const yaml = yamlArea.value;
  // Objeto mutable: TypeScript no sigue asignaciones hechas dentro del callback.
  const job: { view: ReturnType<typeof mountRun> | null; finished: boolean } = { view: null, finished: false };
  setRunning(true);
  try {
    await api.scrape(
      yaml,
      (ev: ScrapeEvent) => {
        switch (ev.tipo) {
          case "inicio":
            job.view = mountRun({ name: jobName(yaml), columns: ev.campos, items: [], started: performance.now() }, ev.avisos ?? []);
            break;
          case "item":
            job.view?.add(ev.item);
            break;
          case "fin":
            job.finished = true;
            job.view?.finish(ev.stats, ev.duracion_ms, ev.motivo, false);
            break;
        }
      },
      abort.signal,
    );
  } catch (err) {
    const cancelled = err instanceof DOMException && err.name === "AbortError";
    if (job.view && !job.finished) job.view.finish(null, undefined, cancelled ? undefined : message(err), cancelled);
    else if (!cancelled) showError(message(err));
  } finally {
    setRunning(false);
  }
});

stopButton.addEventListener("click", () => abort?.abort());

void init();
