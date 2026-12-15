// Package quotes orchestrates fund NAV fetching and the index-derived intraday
// estimate.
package quotes

import (
	"log/slog"
	"sync"
	"time"

	"fund-trace/internal/fetcher"
	"fund-trace/internal/model"
	"fund-trace/internal/store"
)

const (
	// metaRetryInterval keeps a permanently failing fund from triggering a
	// benchmark lookup on every refresh cycle.
	metaRetryInterval = 10 * time.Minute
	metaFetchWorkers  = 4

	// indexFreshTTL is how long a fetched index snapshot is considered
	// current. Past it the estimate is still shown but flagged stale.
	indexFreshTTL = 3 * time.Minute

	// indexMaxTTL bounds how long a snapshot may be reused at all. Past it the
	// estimate is dropped rather than presented as if it were live.
	indexMaxTTL = 10 * time.Minute

	// indexRetryBackoff spaces out index requests after a failure so a flaky
	// endpoint is not hammered on every refresh cycle.
	indexRetryBackoff = 2 * time.Minute
)

// FundFetcher is the subset of fetcher.Client the service needs.
type FundFetcher interface {
	FetchFundNAVs(codes []string) map[string]*model.RealTimeFund
	FetchFundMeta(code string) (*model.FundMeta, error)
	FetchIndexQuotes(secids []string) (map[string]model.IndexQuote, error)
}

type indexSnapshot struct {
	quotes map[string]model.IndexQuote
	at     time.Time
}

// Service fetches confirmed fund NAVs and derives each fund's intraday move
// from its benchmark index. Benchmark metadata is cached in the database, so
// the extra lookups only happen once per fund. Index quotes are cached in
// memory so a flaky endpoint does not immediately blank the estimates.
type Service struct {
	client       FundFetcher
	store        *store.Store
	freshTTL     time.Duration
	maxTTL       time.Duration
	retryBackoff time.Duration

	mu      sync.Mutex
	metas   map[string]model.FundMeta
	tried   map[string]time.Time
	index   *indexSnapshot
	retryAt time.Time
}

// New builds a Service. st may be nil, in which case metadata is kept in memory
// only.
func New(client FundFetcher, st *store.Store) *Service {
	s := &Service{
		client:       client,
		store:        st,
		freshTTL:     indexFreshTTL,
		maxTTL:       indexMaxTTL,
		retryBackoff: indexRetryBackoff,
		metas:        make(map[string]model.FundMeta),
		tried:        make(map[string]time.Time),
	}
	if st != nil {
		if metas, err := st.FundMetas(); err == nil {
			s.metas = metas
		} else {
			slog.Warn("load fund meta cache failed", "error", err)
		}
	}
	return s
}

// FundQuotes returns the latest confirmed NAV for each fund plus the intraday
// estimate derived from its benchmark index.
func (s *Service) FundQuotes(codes []string) map[string]*model.RealTimeFund {
	funds := s.client.FetchFundNAVs(codes)
	metas := s.metasFor(codes)
	quotes, age := s.indexQuotes(metas)

	stale := age > s.freshTTL
	if age > s.maxTTL {
		// The snapshot is too old to present as an intraday estimate.
		quotes = nil
	}

	if n := fetcher.ApplyIndexEstimate(funds, metas, quotes); n > 0 && stale {
		for _, fund := range funds {
			if fund != nil && fund.HasEstimate {
				fund.IndexStale = true
			}
		}
		// Debug level on purpose: the TUI owns the terminal, so anything
		// written to stderr corrupts the alt-screen layout.
		slog.Debug("index estimates served from a stale snapshot", "funds", n, "age", age.Round(time.Second))
	}
	return funds
}

// metasFor returns cached metadata for the requested codes, fetching and
// caching anything that is missing.
func (s *Service) metasFor(codes []string) map[string]model.FundMeta {
	metas := make(map[string]model.FundMeta, len(codes))

	s.mu.Lock()
	var missing []string
	for _, code := range codes {
		if meta, ok := s.metas[code]; ok {
			metas[code] = meta
			continue
		}
		if at, ok := s.tried[code]; ok && time.Since(at) < metaRetryInterval {
			continue
		}
		missing = append(missing, code)
	}
	s.mu.Unlock()

	if len(missing) > 0 {
		s.fetchMetas(missing)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, code := range codes {
		if meta, ok := s.metas[code]; ok {
			metas[code] = meta
		}
	}
	return metas
}

func (s *Service) fetchMetas(codes []string) {
	type result struct {
		code string
		meta *model.FundMeta
		err  error
	}

	results := make(chan result, len(codes))
	sem := make(chan struct{}, metaFetchWorkers)
	var wg sync.WaitGroup

	for _, code := range codes {
		wg.Add(1)
		go func(code string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			meta, err := s.client.FetchFundMeta(code)
			results <- result{code: code, meta: meta, err: err}
		}(code)
	}
	wg.Wait()
	close(results)

	s.mu.Lock()
	defer s.mu.Unlock()
	for r := range results {
		if r.err != nil {
			slog.Warn("fetch fund meta failed", "code", r.code, "error", r.err)
			s.tried[r.code] = time.Now()
			continue
		}
		s.metas[r.code] = *r.meta
		delete(s.tried, r.code)
		if s.store != nil {
			if err := s.store.SaveFundMeta(*r.meta); err != nil {
				slog.Warn("cache fund meta failed", "code", r.code, "error", err)
			}
		}
	}
}

// indexQuotes returns the benchmark index moves plus the age of the snapshot
// they come from. A nil map means no usable data is available.
func (s *Service) indexQuotes(metas map[string]model.FundMeta) (map[string]model.IndexQuote, time.Duration) {
	secids := make([]string, 0, len(metas))
	for _, meta := range metas {
		if meta.Confidence != model.ConfidenceNone && meta.IndexSecID != "" {
			secids = append(secids, meta.IndexSecID)
		}
	}
	if len(secids) == 0 {
		return nil, 0
	}

	s.mu.Lock()
	now := time.Now()
	if s.index != nil && now.Before(s.retryAt) {
		quotes := copyQuotes(s.index.quotes)
		age := now.Sub(s.index.at)
		s.mu.Unlock()
		return quotes, age
	}
	s.mu.Unlock()

	quotes, err := s.client.FetchIndexQuotes(secids)

	s.mu.Lock()
	defer s.mu.Unlock()
	now = time.Now()

	if len(quotes) == 0 {
		s.retryAt = now.Add(s.retryBackoff)
		if s.index == nil {
			slog.Warn("fetch index quotes failed, no cached snapshot", "error", err)
			return nil, 0
		}
		slog.Debug("fetch index quotes failed, using cached snapshot",
			"error", err, "age", now.Sub(s.index.at).Round(time.Second))
		return copyQuotes(s.index.quotes), now.Sub(s.index.at)
	}

	s.retryAt = time.Time{}
	switch {
	case s.index == nil:
		s.index = &indexSnapshot{quotes: quotes, at: now}
	case len(quotes) >= len(secids):
		s.index = &indexSnapshot{quotes: quotes, at: now}
	default:
		// Partial response: merge, but keep the older timestamp because part
		// of the snapshot is still from the previous fetch.
		for secid, quote := range quotes {
			s.index.quotes[secid] = quote
		}
	}
	return copyQuotes(s.index.quotes), now.Sub(s.index.at)
}

func copyQuotes(src map[string]model.IndexQuote) map[string]model.IndexQuote {
	dst := make(map[string]model.IndexQuote, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
