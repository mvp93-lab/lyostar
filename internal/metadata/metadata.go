package metadata

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Candidate represents a normalized book metadata search result from an online provider.
type Candidate struct {
	Source      string   `json:"source"`
	SourceLabel string   `json:"source_label"`
	SourceID    string   `json:"source_id"`
	SourceURL   string   `json:"source_url"`
	Title       string   `json:"title"`
	Authors     []string `json:"authors"`
	Tags        []string `json:"tags"`
	Description string   `json:"description"`
	Publisher   string   `json:"publisher"`
	Language    string   `json:"language"`
	PubDate     string   `json:"pub_date"`
	Series      string   `json:"series"`
	SeriesIndex float64  `json:"series_index"`
	ISBN        string   `json:"isbn"`
	CoverURL    string   `json:"cover_url"`
}

// SearchResult wraps candidates and optional per-provider warnings (non-fatal).
type SearchResult struct {
	Items    []Candidate `json:"items"`
	Warnings []string    `json:"warnings,omitempty"`
}

// Client fetches online book metadata and cover images.
type Client struct {
	HTTPClient        *http.Client
	GoogleBooksBase   string
	GoogleBooksAPIKey string
	OpenLibraryBase   string
	OpenLibraryCover  string
	GoodreadsBase     string
}

// NewClient constructs a Client with sensible timeouts.
func NewClient() *Client {
	return &Client{
		HTTPClient: &http.Client{
			Timeout: 12 * time.Second,
		},
		GoogleBooksBase:   "https://www.googleapis.com/books/v1",
		GoogleBooksAPIKey: strings.TrimSpace(os.Getenv("GOOGLE_BOOKS_API_KEY")),
		OpenLibraryBase:   "https://openlibrary.org",
		OpenLibraryCover:  "https://covers.openlibrary.org",
		GoodreadsBase:     "https://www.goodreads.com",
	}
}

var (
	isbnCleanRe    = regexp.MustCompile(`[^0-9Xx]`)
	goodreadsURLRe = regexp.MustCompile(`(?i)^https?://(?:www\.)?goodreads\.com/(?:[a-z]{2}/)?book/show/([^/?#]+)`)
	htmlTagRe      = regexp.MustCompile(`<[^>]+>`)
	multiSpaceRe   = regexp.MustCompile(`[ \t]+`)
	multiNewlineRe = regexp.MustCompile(`\n{3,}`)
)

// IsGoodreadsURL reports whether input looks like a Goodreads book URL.
func IsGoodreadsURL(raw string) bool {
	return goodreadsURLRe.MatchString(strings.TrimSpace(raw))
}

// ExtractISBN returns a normalized ISBN-10 or ISBN-13 if input is purely an ISBN, else "".
func ExtractISBN(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return ""
	}
	// Strip optional "isbn:" prefix
	lower := strings.ToLower(trimmed)
	trimmed = strings.TrimSpace(strings.TrimPrefix(lower, "isbn:"))

	cleaned := isbnCleanRe.ReplaceAllString(trimmed, "")
	if len(cleaned) == 13 && isDigitsOnly(cleaned) {
		return cleaned
	}
	if len(cleaned) == 10 && isDigitsOnly(cleaned[:9]) {
		last := cleaned[9]
		if (last >= '0' && last <= '9') || last == 'X' || last == 'x' {
			return strings.ToUpper(cleaned)
		}
	}
	return ""
}

func isDigitsOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// Search queries online metadata providers according to source ("all", "google_books", "open_library", "goodreads")
// or parses a direct Goodreads book URL when supplied as query.
func (c *Client) Search(ctx context.Context, query string, source string) (*SearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return &SearchResult{Items: []Candidate{}}, nil
	}

	// Direct Goodreads URL lookup
	if IsGoodreadsURL(q) {
		cand, err := c.FetchGoodreadsURL(ctx, q)
		if err != nil {
			return &SearchResult{
				Items:    []Candidate{},
				Warnings: []string{fmt.Sprintf("Goodreads: %v", err)},
			}, nil
		}
		return &SearchResult{Items: []Candidate{*cand}}, nil
	}

	src := strings.ToLower(strings.TrimSpace(source))
	if src == "" {
		src = "all"
	}

	type providerResult struct {
		items   []Candidate
		warning string
	}

	var providers []string
	switch src {
	case "google", "google_books":
		providers = []string{"google_books"}
	case "openlibrary", "open_library":
		providers = []string{"open_library"}
	case "goodreads":
		providers = []string{"goodreads"}
	default:
		// Query all supported providers in parallel so if one is rate-limited or unreachable, others still return results
		providers = []string{"goodreads", "google_books", "open_library"}
	}

	results := make([]providerResult, len(providers))
	var wg sync.WaitGroup
	for idx, p := range providers {
		wg.Add(1)
		go func(i int, prov string) {
			defer wg.Done()
			var items []Candidate
			var err error
			switch prov {
			case "google_books":
				items, err = c.SearchGoogleBooks(ctx, q)
			case "open_library":
				items, err = c.SearchOpenLibrary(ctx, q)
			case "goodreads":
				items, err = c.SearchGoodreads(ctx, q)
			}
			if err != nil {
				results[i].warning = fmt.Sprintf("%s: %v", prov, err)
				return
			}
			results[i].items = items
		}(idx, p)
	}
	wg.Wait()

	out := &SearchResult{
		Items: make([]Candidate, 0),
	}
	for _, r := range results {
		if r.warning != "" {
			out.Warnings = append(out.Warnings, r.warning)
		}
		out.Items = append(out.Items, r.items...)
	}

	return out, nil
}

// DownloadCover downloads an image from coverURL (max 10MB).
func (c *Client) DownloadCover(ctx context.Context, coverURL string) ([]byte, error) {
	parsed, err := url.Parse(strings.TrimSpace(coverURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid cover URL")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Lyostar/1.0)")
	req.Header.Set("Accept", "image/webp,image/jpeg,image/png,image/*;q=0.8")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download cover: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cover download returned status %d", resp.StatusCode)
	}

	// Limit to 10MB
	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, fmt.Errorf("failed reading cover response: %w", err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty cover image response")
	}
	return data, nil
}

func cleanText(raw string) string {
	if raw == "" {
		return ""
	}
	s := strings.ReplaceAll(raw, "<br>", "\n")
	s = strings.ReplaceAll(s, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br />", "\n")
	s = strings.ReplaceAll(s, "</p>", "\n\n")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(multiSpaceRe.ReplaceAllString(lines[i], " "))
	}
	s = strings.Join(lines, "\n")
	s = multiNewlineRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func normalizeLanguage(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == "" {
		return ""
	}
	// Handle BCP-47 tags like "en-US"
	if idx := strings.IndexAny(l, "-_"); idx > 0 {
		l = l[:idx]
	}
	map3to2 := map[string]string{
		"eng": "en",
		"vie": "vi",
		"fre": "fr",
		"fra": "fr",
		"ger": "de",
		"deu": "de",
		"jpn": "ja",
		"chi": "zh",
		"zho": "zh",
		"spa": "es",
		"ita": "it",
		"kor": "ko",
		"rus": "ru",
	}
	if mapped, ok := map3to2[l]; ok {
		return mapped
	}
	return l
}

func dedupeStrings(items []string, maxCount int) []string {
	seen := make(map[string]bool)
	var out []string
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
		if maxCount > 0 && len(out) >= maxCount {
			break
		}
	}
	return out
}

func parseSeriesFloat(raw string) float64 {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	if raw == "" {
		return 0
	}
	if idx := strings.IndexAny(raw, ",- "); idx > 0 {
		raw = raw[:idx]
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return v
}
