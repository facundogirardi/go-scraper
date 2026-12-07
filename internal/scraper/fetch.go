package scraper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/temoto/robotstxt"
	"golang.org/x/time/rate"
)

const maxBodyBytes = 10 << 20 // 10 MiB

// fetcher hace los pedidos HTTP con rate limit por host, reintentos y robots.txt.
type fetcher struct {
	client       *http.Client
	userAgent    string
	retries      int
	rate         float64
	ignoreRobots bool
	baseBackoff  time.Duration

	mu       sync.Mutex
	limiters map[string]*rate.Limiter
	robots   map[string]*robotstxt.Group
}

func newFetcher(client *http.Client, userAgent string, retries int, ratePerHost float64, ignoreRobots bool) *fetcher {
	return &fetcher{
		client:       client,
		userAgent:    userAgent,
		retries:      retries,
		rate:         ratePerHost,
		ignoreRobots: ignoreRobots,
		baseBackoff:  500 * time.Millisecond,
		limiters:     map[string]*rate.Limiter{},
		robots:       map[string]*robotstxt.Group{},
	}
}

// ErrDisallowed indica que robots.txt prohíbe la URL.
var ErrDisallowed = errors.New("bloqueado por robots.txt")

// statusError es una respuesta HTTP no exitosa.
type statusError struct{ code int }

func (e statusError) Error() string { return fmt.Sprintf("HTTP %d", e.code) }

func retryable(err error) bool {
	var se statusError
	if errors.As(err, &se) {
		return se.code == http.StatusTooManyRequests || se.code >= 500
	}
	return !errors.Is(err, context.Canceled) && !errors.Is(err, ErrDisallowed)
}

func (f *fetcher) limiter(host string) *rate.Limiter {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.limiters[host]
	if !ok {
		if f.rate <= 0 {
			l = rate.NewLimiter(rate.Inf, 1)
		} else {
			l = rate.NewLimiter(rate.Limit(f.rate), 1)
		}
		f.limiters[host] = l
	}
	return l
}

// allowed consulta (y cachea) el robots.txt del host.
func (f *fetcher) allowed(ctx context.Context, u *url.URL) bool {
	if f.ignoreRobots {
		return true
	}
	key := u.Scheme + "://" + u.Host
	f.mu.Lock()
	g, ok := f.robots[key]
	f.mu.Unlock()
	if !ok {
		g = f.loadRobots(ctx, key)
		f.mu.Lock()
		f.robots[key] = g
		f.mu.Unlock()
	}
	return g == nil || g.Test(u.EscapedPath())
}

func (f *fetcher) loadRobots(ctx context.Context, base string) *robotstxt.Group {
	body, status, err := f.do(ctx, base+"/robots.txt")
	if err != nil && status == 0 {
		return nil // sin robots.txt accesible: se permite todo
	}
	data, err := robotstxt.FromStatusAndBytes(status, body)
	if err != nil {
		return nil
	}
	return data.FindGroup(f.userAgent)
}

// Get descarga una URL respetando robots.txt, rate limit y reintentos.
func (f *fetcher) Get(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if !f.allowed(ctx, u) {
		return nil, ErrDisallowed
	}
	var lastErr error
	for attempt := 0; attempt <= f.retries; attempt++ {
		if attempt > 0 {
			// backoff exponencial con jitter
			d := f.baseBackoff * time.Duration(1<<(attempt-1))
			d += time.Duration(rand.Int64N(int64(d/2) + 1))
			select {
			case <-time.After(d):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		body, status, err := f.do(ctx, raw)
		if err == nil && status >= 200 && status < 300 {
			return body, nil
		}
		if err == nil {
			err = statusError{status}
		}
		lastErr = err
		if !retryable(err) {
			break
		}
	}
	return nil, lastErr
}

func (f *fetcher) do(ctx context.Context, raw string) ([]byte, int, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, 0, err
	}
	if err := f.limiter(u.Host).Wait(ctx); err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if ra := resp.Header.Get("Retry-After"); resp.StatusCode == http.StatusTooManyRequests && ra != "" {
		if secs, err := strconv.Atoi(ra); err == nil && secs > 0 && secs <= 60 {
			select {
			case <-time.After(time.Duration(secs) * time.Second):
			case <-ctx.Done():
			}
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	return body, resp.StatusCode, err
}
