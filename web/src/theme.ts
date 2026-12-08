// Tema claro/oscuro: respeta la preferencia del sistema y recuerda la elección del usuario.
const KEY = "tema";

type Theme = "light" | "dark";

function preferred(): Theme {
  const saved = localStorage.getItem(KEY);
  if (saved === "light" || saved === "dark") return saved;
  return window.matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark";
}

function apply(theme: Theme): void {
  document.documentElement.dataset.theme = theme;
}

/** Aplica el tema guardado y conecta el botón que lo alterna. */
export function setupTheme(button: HTMLElement | null): void {
  apply(preferred());
  button?.addEventListener("click", () => {
    const next: Theme = document.documentElement.dataset.theme === "light" ? "dark" : "light";
    localStorage.setItem(KEY, next);
    apply(next);
  });
}
