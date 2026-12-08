import { defineConfig } from "vite";

// El build queda dentro del módulo Go para que se embeba en el binario.
export default defineConfig({
  build: {
    outDir: "../internal/webui/dist",
    emptyOutDir: true,
  },
  server: {
    proxy: { "/api": "http://localhost:8080" },
  },
});
