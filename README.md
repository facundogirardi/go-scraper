# go-scraper

[![CI](https://github.com/facundogirardi/go-scraper/actions/workflows/ci.yml/badge.svg)](https://github.com/facundogirardi/go-scraper/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)

**Demo:** <https://go-scraper-web-copognmqpa-uc.a.run.app> · [ejemplo corriendo](https://go-scraper-web-copognmqpa-uc.a.run.app/#ejemplo=citas&ejecutar)

Crawler concurrente en **Go**, con CLI y [versión web](#versión-web), que recorre un sitio y extrae datos estructurados a **JSON Lines** o **CSV**. Cada trabajo se define en un archivo **YAML** con selectores CSS, sin escribir código.

Está pensado para ser un buen ciudadano de la web: **respeta `robots.txt`**, limita la velocidad **por host**, se identifica con un User-Agent propio y reintenta con *backoff* solo cuando tiene sentido.

```
$ go-scraper -config examples/books.yaml -o libros.csv
level=INFO msg=iniciando trabajo=catalogo-libros concurrencia=4
level=INFO msg=terminado duracion=25.5s stats="{\"pages\":50,\"items\":1000,\"errors\":0,\"skipped\":0}"

$ head -3 libros.csv
titulo,precio,stock,rating,url,_url
A Light in the Attic,£51.77,In stock,star-rating Three,https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html,https://books.toscrape.com/
Tipping the Velvet,£53.74,In stock,star-rating One,https://books.toscrape.com/catalogue/tipping-the-velvet_999/index.html,https://books.toscrape.com/
```

## Objetivo

- Extraer datos estructurados de un sitio web **sin escribir código**: el trabajo se describe en un YAML con selectores CSS.
- Mostrar concurrencia en Go aplicada a un caso real, respetando `robots.txt` y limitando la velocidad por host.

## Características

- **Concurrencia** con un pool de *workers* configurable y deduplicación de URLs
- **Rate limiting por host** (token bucket, `golang.org/x/time/rate`)
- **`robots.txt`** respetado y cacheado por host
- **Reintentos** con backoff exponencial y *jitter*, solo ante errores de red, `429` y `5xx`; respeta `Retry-After`
- **Límites**: profundidad máxima, cantidad máxima de páginas, dominios permitidos y tamaño máximo de respuesta
- **Salida en streaming** a JSONL o CSV: no acumula todo en memoria
- **Cancelación limpia** con Ctrl+C: escribe lo extraído hasta ese momento
- Tests con un sitio simulado (`httptest`) que cubren paginación, robots.txt, reintentos y dominios externos; el CI los corre con el detector de *race conditions*

## Configuración

```yaml
name: catalogo-libros
start_urls: [https://books.toscrape.com/]
max_depth: 50          # niveles de links a seguir
max_pages: 60
concurrency: 4
rate_per_host: 2       # pedidos por segundo
follow:                # links a seguir (paginación, páginas de detalle)
  - li.next a
item: article.product_pod   # contenedor de cada registro
fields:
  - {name: titulo, selector: h3 a, attr: title}
  - {name: precio, selector: p.price_color}
  - {name: url,    selector: h3 a, attr: href, absolute: true}
```

| Clave | Por defecto | Descripción |
|---|---|---|
| `allowed_domains` | hosts de `start_urls` | Dominios que se pueden visitar |
| `max_depth` | `2` | Profundidad máxima de links |
| `max_pages` | `500` | Tope de páginas por corrida |
| `concurrency` | `4` | Workers en paralelo (1-64) |
| `rate_per_host` | `2` | Pedidos por segundo a cada host |
| `timeout` | `15s` | Timeout por pedido |
| `retries` | `3` | Reintentos ante errores transitorios |
| `user_agent` | `go-scraper/1.0 (+repo)` | Identificación del bot |
| `ignore_robots` | `false` | Solo para sitios propios |

## Instalación y uso

```bash
go install github.com/facundogirardi/go-scraper/cmd/go-scraper@latest

go-scraper -config examples/books.yaml -o libros.jsonl
go-scraper -config examples/books.yaml -o libros.csv -v
```

Con Docker:

```bash
docker build -t go-scraper .
docker run --rm --entrypoint /go-scraper go-scraper -config /examples/books.yaml > libros.jsonl
```

## Versión web

Además de la CLI, el repo incluye una **aplicación web** con backend en Go y frontend en TypeScript:

- Editor YAML con ejemplos y **validación en vivo**: muestra los ajustes que aplicaría el servidor.
- **Resultados en tiempo real.** La API devuelve los ítems en *streaming* (NDJSON) a medida que se extraen, y la
  tabla se llena sola. Se puede detener el trabajo en cualquier momento.
- Contador de ítems, ítems por segundo, páginas, errores y URLs omitidas por `robots.txt`.
- Filtro y exportación a **CSV** (también con `;` para Excel), **JSON** y **JSON Lines**.
- Tema oscuro y claro.

```bash
go run ./cmd/server                       # API en :8080 (sin frontend si no se compiló)
cd web && npm install && npm run dev      # frontend con recarga en caliente en :5173
cd web && npm run build                   # build que queda embebido en el binario
```

| Método | Ruta | Descripción |
|---|---|---|
| `POST` | `/api/scrape` | `{"yaml": "..."}` → stream NDJSON: `inicio` (campos y avisos), un `item` por registro y `fin` (estadísticas) |
| `POST` | `/api/validate` | Valida el YAML y devuelve los campos y los ajustes que aplicaría el servidor |
| `GET` | `/api/presets` | Trabajos de ejemplo |
| `GET` | `/api/limits` | Límites de la instancia |
| `GET` | `/health` | Health check |

### Seguridad de la demo pública

Un scraper expuesto en Internet puede usarse para atacar a terceros o para llegar a la red interna. Por eso la
versión web aplica estas protecciones:

- **Anti-SSRF:** solo se conecta a IPs públicas. Rechaza redes privadas, loopback, link-local (incluido el servidor
  de metadata de GCP) y CGNAT. El control se hace en cada conexión, después de resolver el DNS, así que también
  cubre las redirecciones.
- **Hosts permitidos** (`SCRAPER_ALLOWED_HOSTS`): la demo solo scrapea `books.toscrape.com` y `quotes.toscrape.com`,
  dos sitios hechos para practicar.
- **Límites del servidor**, configurables por variables `SCRAPER_*`: páginas, profundidad, concurrencia,
  pedidos por segundo, tiempo por trabajo y trabajos simultáneos.
- **`robots.txt` obligatorio** y User-Agent propio. El YAML no puede desactivar ninguno de los dos.

### Despliegue en Cloud Run

La imagen Docker levanta la web por defecto; la CLI queda en `/go-scraper`. Cada push a `main` que pasa la CI se
despliega solo ([deploy.yml](.github/workflows/deploy.yml)), con autenticación por Workload Identity Federation,
escala a cero y una sola instancia. La configuración inicial se hace una única vez desde Cloud Shell:

```bash
gh auth login
gh repo clone facundogirardi/go-scraper && cd go-scraper
gcloud config set project MI-PROJECT-ID
./deploy/setup-gcp.sh MI-PROJECT-ID     # APIs, Artifact Registry, cuentas de servicio, WIF y variables del repo
gh workflow run deploy -R facundogirardi/go-scraper
```

La demo pública está en <https://go-scraper-web-copognmqpa-uc.a.run.app>. La URL también se ve en la consola, en ☰ → Cloud Run → `go-scraper-web`.

## Arquitectura

```
cmd/go-scraper/      CLI
cmd/server/          servidor web (API + frontend embebido)
internal/api/        API HTTP con streaming, límites y protección anti-SSRF
internal/webui/      frontend compilado (go:embed)
internal/config/     carga, valores por defecto y validación del YAML
internal/scraper/    cola, workers, extracción con goquery
  └── fetch.go       HTTP: rate limit por host, robots.txt, reintentos
internal/output/     escritores JSONL y CSV
web/                 frontend TypeScript (Vite)
deploy/              configuración inicial de GCP
```

## Uso responsable

Antes de scrapear un sitio, revisá sus términos de uso. Mantené una velocidad baja y no recolectes datos personales. El ejemplo usa [books.toscrape.com](https://books.toscrape.com), un sitio creado para practicar.

## Flujo de trabajo con Git

- `main` es la rama estable: siempre compila y pasa los tests.
- Cada cambio se hace en una rama corta que sale de `main`, con un prefijo según el tipo: `feat/`, `fix/`, `docs/` o `chore/`.
- Los commits son chicos y describen qué cambia y por qué (por ejemplo, `fix: redondeo de importes negativos`).
- Se abre un Pull Request contra `main`. GitHub Actions corre `gofmt`, `go vet`, los tests con `-race` y cobertura, el build de la CLI y el server, y el typecheck + build del frontend. Se mergea solo con el CI en verde.

```bash
git switch main && git pull
git switch -c feat/mi-cambio
# cambios + tests; antes de subir, lo mismo que corre el CI:
gofmt -l . && go vet ./... && go test -race ./...
cd web && npm ci && npm run typecheck && npm run build
git add -A && git commit -m "feat: descripción del cambio"
git push -u origin feat/mi-cambio
gh pr create --fill
```

Cuando el CI de `main` termina en verde, el workflow `deploy` construye la imagen y la publica en **Cloud Run** (servicio `go-scraper-web`) sin pasos manuales. También se puede lanzar a mano desde *Actions → deploy → Run workflow*. Para volver atrás, se revierte el commit (`git revert`) y el pipeline despliega la versión anterior.

## Licencia

MIT

<!-- portfolio:start -->
---

### Más proyectos

Este repo forma parte de mi portfolio de **Go, Cloud (GCP), Python e IA aplicada a la modernización mainframe**.

| Proyecto | Qué hace | Stack |
|---|---|---|
| [legacy2go-ai](https://github.com/facundogirardi/legacy2go-ai) | Traduce Natural, COBOL y JCL a Go idiomático usando Claude | Go · IA |
| [mainframe-mcp](https://github.com/facundogirardi/mainframe-mcp) | Servidor MCP para que agentes de IA analicen JCL de z/OS | Python · MCP |
| [recordlayout-web](https://github.com/facundogirardi/recordlayout-web) | Diseños de registro COBOL/Natural en la web ([demo](https://recordlayout-web-copognmqpa-uc.a.run.app/#ejemplo=MOVIM.cbl)) | Go · TypeScript · Cloud Run |
| [recordlayout](https://github.com/facundogirardi/recordlayout) | CLI de diseños de registro a JSON/CSV con totales | Go |
| [gcp-mainframe-ingest](https://github.com/facundogirardi/gcp-mainframe-ingest) | Pipeline serverless GCS → Eventarc → Cloud Run → BigQuery con Terraform | Go · GCP |
| [mfconv](https://github.com/facundogirardi/mfconv) | Conversor de archivos mainframe (EBCDIC, COMP-3) a CSV/JSONL | Rust |
| [go-para-natural](https://github.com/facundogirardi/go-para-natural) | Curso de Go para programadores Natural/ADABAS | Go |

[Perfil de GitHub](https://github.com/facundogirardi) · [CV](https://storage.googleapis.com/cv-facundo-2026/CV-Facundo-Girardi.pdf) · [LinkedIn](https://www.linkedin.com/in/facundo-girardi/)
<!-- portfolio:end -->
