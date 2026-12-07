# go-scraper

[![CI](https://github.com/facundogirardi/go-scraper/actions/workflows/ci.yml/badge.svg)](https://github.com/facundogirardi/go-scraper/actions/workflows/ci.yml)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)

Crawler concurrente en **Go** que recorre un sitio y extrae datos estructurados a **JSON Lines** o **CSV**. Cada trabajo se define en un archivo **YAML** con selectores CSS, sin escribir código.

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
docker run --rm go-scraper -config /examples/books.yaml > libros.jsonl
```

## Arquitectura

```
cmd/go-scraper/      CLI
internal/config/     carga, valores por defecto y validación del YAML
internal/scraper/    cola, workers, extracción con goquery
  └── fetch.go       HTTP: rate limit por host, robots.txt, reintentos
internal/output/     escritores JSONL y CSV
```

## Uso responsable

Antes de scrapear un sitio, revisá sus términos de uso. Mantené una velocidad baja y no recolectes datos personales. El ejemplo usa [books.toscrape.com](https://books.toscrape.com), un sitio creado para practicar.

## Licencia

MIT
