package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type openLibraryResponse struct {
	Docs []struct {
		Key              string   `json:"key"`
		Title            string   `json:"title"`
		Subtitle         string   `json:"subtitle"`
		AuthorName       []string `json:"author_name"`
		FirstPublishYear int      `json:"first_publish_year"`
		PublishDate      []string `json:"publish_date"`
		Publisher        []string `json:"publisher"`
		Language         []string `json:"language"`
		Subject          []string `json:"subject"`
		ISBN             []string `json:"isbn"`
		CoverI           int64    `json:"cover_i"`
	} `json:"docs"`
}

// SearchOpenLibrary queries the Open Library Search API.
func (c *Client) SearchOpenLibrary(ctx context.Context, query string) ([]Candidate, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	param := "q=" + url.QueryEscape(q)
	if isbn := ExtractISBN(q); isbn != "" {
		param = "isbn=" + url.QueryEscape(isbn)
	}

	fields := "key,title,subtitle,author_name,first_publish_year,publish_date,publisher,language,subject,isbn,cover_i"
	endpoint := fmt.Sprintf("%s/search.json?%s&limit=10&fields=%s", c.OpenLibraryBase, param, fields)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Lyostar/1.0 (self-hosted ebook server)")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	var payload openLibraryResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	out := make([]Candidate, 0, len(payload.Docs))
	for _, d := range payload.Docs {
		title := strings.TrimSpace(d.Title)
		if title == "" {
			continue
		}
		if sub := strings.TrimSpace(d.Subtitle); sub != "" {
			title = title + ": " + sub
		}

		var chosenISBN string
		for _, candidateISBN := range d.ISBN {
			if len(candidateISBN) == 13 {
				chosenISBN = candidateISBN
				break
			}
			if chosenISBN == "" {
				chosenISBN = candidateISBN
			}
		}

		var coverURL string
		if d.CoverI > 0 {
			coverURL = fmt.Sprintf("%s/b/id/%d-L.jpg", c.OpenLibraryCover, d.CoverI)
		} else if chosenISBN != "" {
			coverURL = fmt.Sprintf("%s/b/isbn/%s-L.jpg?default=false", c.OpenLibraryCover, chosenISBN)
		}

		var pubDate string
		if d.FirstPublishYear > 0 {
			pubDate = strconv.Itoa(d.FirstPublishYear)
		} else if len(d.PublishDate) > 0 {
			pubDate = strings.TrimSpace(d.PublishDate[0])
		}

		var publisher string
		if len(d.Publisher) > 0 {
			publisher = strings.TrimSpace(d.Publisher[0])
		}

		var lang string
		if len(d.Language) > 0 {
			lang = normalizeLanguage(d.Language[0])
		}

		// Filter out overly noisy Open Library subjects (very long or containing "accessible book" etc.)
		var filteredTags []string
		for _, s := range d.Subject {
			lower := strings.ToLower(strings.TrimSpace(s))
			if lower == "" || len(lower) > 35 || strings.Contains(lower, "accessible book") || strings.Contains(lower, "protected daisy") {
				continue
			}
			filteredTags = append(filteredTags, s)
		}

		sourceURL := ""
		if d.Key != "" {
			sourceURL = c.OpenLibraryBase + d.Key
		}

		out = append(out, Candidate{
			Source:      "open_library",
			SourceLabel: "Open Library",
			SourceID:    d.Key,
			SourceURL:   sourceURL,
			Title:       title,
			Authors:     dedupeStrings(d.AuthorName, 10),
			Tags:        dedupeStrings(filteredTags, 5),
			Publisher:   publisher,
			Language:    lang,
			PubDate:     pubDate,
			ISBN:        chosenISBN,
			CoverURL:    coverURL,
		})
	}

	return out, nil
}
