package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ldJSONRe   = regexp.MustCompile(`(?is)<script[^>]*type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	nextDataRe = regexp.MustCompile(`(?is)<script[^>]*id=["']__NEXT_DATA__["'][^>]*>(.*?)</script>`)
	metaTagRe  = regexp.MustCompile(`(?is)<meta\s+([^>]+)>`)
	attrRe     = regexp.MustCompile(`(?is)(property|name|content)=["']([^"']*)["']`)
)

// FetchGoodreadsURL fetches a Goodreads book page and extracts metadata via __NEXT_DATA__, JSON-LD, and OpenGraph tags.
func (c *Client) FetchGoodreadsURL(ctx context.Context, rawURL string) (*Candidate, error) {
	trimmed := strings.TrimSpace(rawURL)
	if !IsGoodreadsURL(trimmed) {
		return nil, fmt.Errorf("invalid Goodreads book URL")
	}

	// If tests override GoodreadsBase, rewrite host to point to test server
	targetURL := trimmed
	if c.GoodreadsBase != "" && c.GoodreadsBase != "https://www.goodreads.com" {
		if parsed, err := url.Parse(trimmed); err == nil {
			targetURL = strings.TrimRight(c.GoodreadsBase, "/") + parsed.RequestURI()
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,vi;q=0.8")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to reach Goodreads: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("Goodreads blocked the automated request (HTTP %d); try searching by title/ISBN", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Goodreads returned HTTP %d", resp.StatusCode)
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	body := string(bodyBytes)

	cand := ParseGoodreadsHTML(body, trimmed)
	if cand == nil || strings.TrimSpace(cand.Title) == "" {
		return nil, fmt.Errorf("could not extract book metadata from Goodreads page")
	}
	return cand, nil
}

type goodreadsAutoCompleteItem struct {
	BookID       string `json:"bookId"`
	Title        string `json:"title"`
	BookTitleBare string `json:"bookTitleBare"`
	BookURL      string `json:"bookUrl"`
	ImageURL     string `json:"imageUrl"`
	Author       struct {
		Name string `json:"name"`
	} `json:"author"`
}

// SearchGoodreads attempts Goodreads autocomplete search (best-effort, may be rate-limited).
func (c *Client) SearchGoodreads(ctx context.Context, query string) ([]Candidate, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	endpoint := fmt.Sprintf("%s/book/auto_complete?format=json&q=%s", strings.TrimRight(c.GoodreadsBase, "/"), url.QueryEscape(q))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Goodreads search returned HTTP %d", resp.StatusCode)
	}

	var items []goodreadsAutoCompleteItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&items); err != nil {
		return nil, fmt.Errorf("Goodreads returned non-JSON response")
	}

	out := make([]Candidate, 0, len(items))
	for _, it := range items {
		title := strings.TrimSpace(it.BookTitleBare)
		if title == "" {
			title = strings.TrimSpace(it.Title)
		}
		if title == "" {
			continue
		}

		bookURL := it.BookURL
		if bookURL != "" && strings.HasPrefix(bookURL, "/") {
			bookURL = "https://www.goodreads.com" + bookURL
		}

		cover := strings.TrimSpace(it.ImageURL)
		// Upgrade thumbnail size suffix if Goodreads small thumbnail is returned
		cover = upgradeGoodreadsCoverURL(cover)

		var authors []string
		if name := strings.TrimSpace(it.Author.Name); name != "" {
			authors = []string{name}
		}

		out = append(out, Candidate{
			Source:      "goodreads",
			SourceLabel: "Goodreads",
			SourceID:    it.BookID,
			SourceURL:   bookURL,
			Title:       title,
			Authors:     authors,
			CoverURL:    cover,
		})
	}
	return out, nil
}

// ParseGoodreadsHTML extracts a Candidate from Goodreads HTML content.
func ParseGoodreadsHTML(htmlContent string, pageURL string) *Candidate {
	cand := &Candidate{
		Source:      "goodreads",
		SourceLabel: "Goodreads",
		SourceURL:   pageURL,
	}
	if m := goodreadsURLRe.FindStringSubmatch(pageURL); len(m) > 1 {
		cand.SourceID = m[1]
	}

	// 1. Parse __NEXT_DATA__ if present (richest data on modern Goodreads)
	if m := nextDataRe.FindStringSubmatch(htmlContent); len(m) > 1 {
		parseGoodreadsNextData(m[1], cand)
	}

	// 2. Parse JSON-LD (<script type="application/ld+json">) to fill missing fields
	for _, match := range ldJSONRe.FindAllStringSubmatch(htmlContent, -1) {
		if len(match) > 1 {
			parseGoodreadsLDJSON(match[1], cand)
		}
	}

	// 3. Parse OpenGraph / meta fallback
	parseMetaFallback(htmlContent, cand)

	cand.Title = strings.TrimSpace(cand.Title)
	cand.Description = cleanText(cand.Description)
	cand.Authors = dedupeStrings(cand.Authors, 10)
	cand.Tags = dedupeStrings(cand.Tags, 6)
	cand.Language = normalizeLanguage(cand.Language)
	cand.CoverURL = upgradeGoodreadsCoverURL(cand.CoverURL)

	if cand.Title == "" {
		return nil
	}
	return cand
}

func parseGoodreadsNextData(rawJSON string, cand *Candidate) {
	var root map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &root); err != nil {
		return
	}

	props, _ := root["props"].(map[string]any)
	pageProps, _ := props["pageProps"].(map[string]any)
	apolloState, _ := pageProps["apolloState"].(map[string]any)
	if apolloState == nil {
		return
	}

	// Find the primary Book object in Apollo state
	for key, val := range apolloState {
		if !strings.HasPrefix(key, "Book:") {
			continue
		}
		bookMap, ok := val.(map[string]any)
		if !ok {
			continue
		}
		if title, ok := bookMap["title"].(string); ok && title != "" && cand.Title == "" {
			cand.Title = title
		}
		if desc, ok := bookMap["description"].(string); ok && desc != "" && cand.Description == "" {
			cand.Description = desc
		}
		if img, ok := bookMap["imageUrl"].(string); ok && img != "" && cand.CoverURL == "" {
			cand.CoverURL = img
		}

		// Series
		if bookSeries, ok := bookMap["bookSeries"].([]any); ok && len(bookSeries) > 0 && cand.Series == "" {
			if first, ok := bookSeries[0].(map[string]any); ok {
				if userPos, ok := first["userPosition"].(string); ok {
					cand.SeriesIndex = parseSeriesFloat(userPos)
				}
				if seriesRef, ok := first["series"].(map[string]any); ok {
					if refKey, ok := seriesRef["__ref"].(string); ok {
						if sObj, ok := apolloState[refKey].(map[string]any); ok {
							if sTitle, ok := sObj["title"].(string); ok {
								cand.Series = strings.TrimSpace(sTitle)
							}
						}
					} else if sTitle, ok := seriesRef["title"].(string); ok {
						cand.Series = strings.TrimSpace(sTitle)
					}
				}
			}
		}

		// Genres / Tags
		if genres, ok := bookMap["bookGenres"].([]any); ok && len(cand.Tags) == 0 {
			for _, g := range genres {
				gMap, ok := g.(map[string]any)
				if !ok {
					continue
				}
				if genreObj, ok := gMap["genre"].(map[string]any); ok {
					if name, ok := genreObj["name"].(string); ok && name != "" {
						cand.Tags = append(cand.Tags, name)
					}
				}
			}
		}

		// Details (publisher, pub_date, language, isbn)
		if details, ok := bookMap["details"].(map[string]any); ok {
			if pub, ok := details["publisher"].(string); ok && pub != "" && cand.Publisher == "" {
				cand.Publisher = strings.TrimSpace(pub)
			}
			if isbn13, ok := details["isbn13"].(string); ok && isbn13 != "" && cand.ISBN == "" {
				cand.ISBN = strings.TrimSpace(isbn13)
			} else if isbn, ok := details["isbn"].(string); ok && isbn != "" && cand.ISBN == "" {
				cand.ISBN = strings.TrimSpace(isbn)
			}
			if langObj, ok := details["language"].(map[string]any); ok {
				if lName, ok := langObj["name"].(string); ok && lName != "" && cand.Language == "" {
					cand.Language = mapLanguageName(lName)
				}
			}
			if pubTime, ok := details["publicationTime"].(float64); ok && pubTime != 0 && cand.PubDate == "" {
				t := time.UnixMilli(int64(pubTime)).UTC()
				cand.PubDate = t.Format("2006-01-02")
			}
		}

		// Authors via Contributor edges
		if len(cand.Authors) == 0 {
			if primary, ok := bookMap["primaryContributorEdge"].(map[string]any); ok {
				if name := resolveContributorName(primary, apolloState); name != "" {
					cand.Authors = append(cand.Authors, name)
				}
			}
			if secondaries, ok := bookMap["secondaryContributorEdges"].([]any); ok {
				for _, sec := range secondaries {
					if secMap, ok := sec.(map[string]any); ok {
						if role, _ := secMap["role"].(string); role == "" || strings.EqualFold(role, "Author") {
							if name := resolveContributorName(secMap, apolloState); name != "" {
								cand.Authors = append(cand.Authors, name)
							}
						}
					}
				}
			}
		}

		// Stop after first primary Book entry with title
		if cand.Title != "" {
			break
		}
	}
}

func resolveContributorName(edge map[string]any, apolloState map[string]any) string {
	node, ok := edge["node"].(map[string]any)
	if !ok {
		return ""
	}
	if name, ok := node["name"].(string); ok && name != "" {
		return strings.TrimSpace(name)
	}
	if refKey, ok := node["__ref"].(string); ok {
		if cObj, ok := apolloState[refKey].(map[string]any); ok {
			if name, ok := cObj["name"].(string); ok {
				return strings.TrimSpace(name)
			}
		}
	}
	return ""
}

func parseGoodreadsLDJSON(rawJSON string, cand *Candidate) {
	var data map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &data); err != nil {
		return
	}
	if typ, _ := data["@type"].(string); typ != "" && !strings.EqualFold(typ, "Book") {
		return
	}

	if name, ok := data["name"].(string); ok && name != "" && cand.Title == "" {
		cand.Title = html.UnescapeString(strings.TrimSpace(name))
	}
	if img, ok := data["image"].(string); ok && img != "" && cand.CoverURL == "" {
		cand.CoverURL = strings.TrimSpace(img)
	}
	if isbn, ok := data["isbn"].(string); ok && isbn != "" && cand.ISBN == "" {
		cand.ISBN = strings.TrimSpace(isbn)
	}
	if lang, ok := data["inLanguage"].(string); ok && lang != "" && cand.Language == "" {
		cand.Language = mapLanguageName(lang)
	}
	if desc, ok := data["description"].(string); ok && desc != "" && cand.Description == "" {
		cand.Description = desc
	}
	if pubDate, ok := data["datePublished"].(string); ok && pubDate != "" && cand.PubDate == "" {
		cand.PubDate = strings.TrimSpace(pubDate)
	}
	if pub, ok := data["publisher"].(map[string]any); ok && cand.Publisher == "" {
		if pName, ok := pub["name"].(string); ok {
			cand.Publisher = strings.TrimSpace(pName)
		}
	}
	if len(cand.Authors) == 0 {
		switch a := data["author"].(type) {
		case []any:
			for _, item := range a {
				if m, ok := item.(map[string]any); ok {
					if name, ok := m["name"].(string); ok && name != "" {
						cand.Authors = append(cand.Authors, html.UnescapeString(name))
					}
				}
			}
		case map[string]any:
			if name, ok := a["name"].(string); ok && name != "" {
				cand.Authors = append(cand.Authors, html.UnescapeString(name))
			}
		}
	}
}

func parseMetaFallback(htmlContent string, cand *Candidate) {
	metaTags := metaTagRe.FindAllStringSubmatch(htmlContent, -1)
	for _, mt := range metaTags {
		if len(mt) < 2 {
			continue
		}
		attrs := map[string]string{}
		for _, am := range attrRe.FindAllStringSubmatch(mt[1], -1) {
			if len(am) == 3 {
				attrs[strings.ToLower(am[1])] = am[2]
			}
		}
		key := strings.ToLower(firstNonEmpty(attrs["property"], attrs["name"]))
		val := html.UnescapeString(strings.TrimSpace(attrs["content"]))
		if key == "" || val == "" {
			continue
		}
		switch key {
		case "og:title":
			if cand.Title == "" {
				// Goodreads og:title sometimes includes "by Author"
				cand.Title = strings.TrimSpace(val)
			}
		case "og:description", "description":
			if cand.Description == "" {
				cand.Description = val
			}
		case "og:image":
			if cand.CoverURL == "" && !strings.Contains(val, "nophoto") {
				cand.CoverURL = val
			}
		case "books:isbn":
			if cand.ISBN == "" && !strings.EqualFold(val, "null") {
				cand.ISBN = val
			}
		}
	}
}

func mapLanguageName(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "english":
		return "en"
	case "vietnamese", "tiếng việt":
		return "vi"
	case "french", "français":
		return "fr"
	case "german", "deutsch":
		return "de"
	case "japanese":
		return "ja"
	case "chinese":
		return "zh"
	case "spanish":
		return "es"
	default:
		return normalizeLanguage(lower)
	}
}

var grSizeSuffixRe = regexp.MustCompile(`\._(S[XY]\d+|U[XY]\d+)_\.`)

func upgradeGoodreadsCoverURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" || strings.Contains(u, "nophoto") {
		return ""
	}
	// Strip small thumbnail resize token like ._SX50_. or ._SY75_. to get full image
	return grSizeSuffixRe.ReplaceAllString(u, ".")
}
