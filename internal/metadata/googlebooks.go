package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type googleBooksResponse struct {
	Items []struct {
		ID         string `json:"id"`
		VolumeInfo struct {
			Title               string   `json:"title"`
			Subtitle            string   `json:"subtitle"`
			Authors             []string `json:"authors"`
			Publisher           string   `json:"publisher"`
			PublishedDate       string   `json:"publishedDate"`
			Description         string   `json:"description"`
			Categories          []string `json:"categories"`
			Language            string   `json:"language"`
			InfoLink            string   `json:"infoLink"`
			IndustryIdentifiers []struct {
				Type       string `json:"type"`
				Identifier string `json:"identifier"`
			} `json:"industryIdentifiers"`
			ImageLinks struct {
				ExtraLarge string `json:"extraLarge"`
				Large      string `json:"large"`
				Medium     string `json:"medium"`
				Small      string `json:"small"`
				Thumbnail  string `json:"thumbnail"`
			} `json:"imageLinks"`
		} `json:"volumeInfo"`
	} `json:"items"`
}

// SearchGoogleBooks queries the Google Books Volumes API.
func (c *Client) SearchGoogleBooks(ctx context.Context, query string) ([]Candidate, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	isbn := ExtractISBN(q)
	searchQuery := q
	if isbn != "" {
		searchQuery = "isbn:" + isbn
	}

	items, err := c.fetchGoogleBooks(ctx, searchQuery)
	if err != nil {
		return nil, err
	}
	// Fallback to plain query if isbn: lookup returned nothing
	if len(items) == 0 && isbn != "" {
		items, err = c.fetchGoogleBooks(ctx, isbn)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (c *Client) fetchGoogleBooks(ctx context.Context, q string) ([]Candidate, error) {
	endpoint := fmt.Sprintf("%s/volumes?q=%s&maxResults=10&printType=books", c.GoogleBooksBase, url.QueryEscape(q))
	if strings.TrimSpace(c.GoogleBooksAPIKey) != "" {
		endpoint += "&key=" + url.QueryEscape(strings.TrimSpace(c.GoogleBooksAPIKey))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Lyostar/1.0")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	var payload googleBooksResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	out := make([]Candidate, 0, len(payload.Items))
	for _, it := range payload.Items {
		vi := it.VolumeInfo
		title := strings.TrimSpace(vi.Title)
		if title == "" {
			continue
		}
		if sub := strings.TrimSpace(vi.Subtitle); sub != "" {
			title = title + ": " + sub
		}

		var isbn13, isbn10 string
		for _, id := range vi.IndustryIdentifiers {
			switch id.Type {
			case "ISBN_13":
				isbn13 = id.Identifier
			case "ISBN_10":
				isbn10 = id.Identifier
			}
		}
		chosenISBN := isbn13
		if chosenISBN == "" {
			chosenISBN = isbn10
		}

		cover := firstNonEmpty(
			vi.ImageLinks.ExtraLarge,
			vi.ImageLinks.Large,
			vi.ImageLinks.Medium,
			vi.ImageLinks.Small,
			vi.ImageLinks.Thumbnail,
		)
		if cover != "" {
			if strings.HasPrefix(cover, "http://books.google.") {
				cover = strings.Replace(cover, "http://", "https://", 1)
			}
			cover = strings.ReplaceAll(cover, "&edge=curl", "")
		}

		// Split hierarchical categories like "Computers / Programming"
		var rawTags []string
		for _, cat := range vi.Categories {
			for _, part := range strings.Split(cat, "/") {
				rawTags = append(rawTags, part)
			}
		}

		out = append(out, Candidate{
			Source:      "google_books",
			SourceLabel: "Google Books",
			SourceID:    it.ID,
			SourceURL:   vi.InfoLink,
			Title:       title,
			Authors:     dedupeStrings(vi.Authors, 10),
			Tags:        dedupeStrings(rawTags, 6),
			Description: cleanText(vi.Description),
			Publisher:   strings.TrimSpace(vi.Publisher),
			Language:    normalizeLanguage(vi.Language),
			PubDate:     strings.TrimSpace(vi.PublishedDate),
			ISBN:        chosenISBN,
			CoverURL:    cover,
		})
	}

	return out, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
