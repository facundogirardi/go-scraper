export type Item = Record<string, string>;

export interface Stats {
  pages: number;
  items: number;
  errors: number;
  skipped: number;
}

export type ScrapeEvent =
  | { tipo: "inicio"; campos: string[]; avisos?: string[] }
  | { tipo: "item"; item: Item }
  | { tipo: "fin"; stats: Stats; duracion_ms?: number; motivo?: string };

export interface Preset {
  nombre: string;
  yaml: string;
}

export interface Limits {
  max_paginas: number;
  max_profundidad: number;
  concurrencia: number;
  pedidos_por_segundo: number;
  segundos_por_trabajo: number;
  trabajos_simultaneos: number;
  hosts_permitidos: string[] | null;
}

export interface Validation {
  campos: string[];
  avisos: string[] | null;
}
