package metadata

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractISBN(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"978-0-13-468599-1", "9780134685991"},
		{"ISBN: 9780134685991", "9780134685991"},
		{"0-201-63361-2", "0201633612"},
		{"030640615X", "030640615X"},
		{"Clean Code Robert Martin", ""},
		{"https://www.goodreads.com/book/show/3735293-clean-code", ""},
	}
	for _, tc := range tests {
		got := ExtractISBN(tc.in)
		if got != tc.want {
			t.Errorf("ExtractISBN(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsGoodreadsURL(t *testing.T) {
	if !IsGoodreadsURL("https://www.goodreads.com/book/show/3735293-clean-code") {
		t.Fatal("expected valid Goodreads URL to match")
	}
	if !IsGoodreadsURL("http://goodreads.com/en/book/show/12345.Title") {
		t.Fatal("expected localized Goodreads URL to match")
	}
	if IsGoodreadsURL("https://google.com/book/show/123") {
		t.Fatal("expected non-goodreads URL not to match")
	}
}

func TestParseGoodreadsHTML_NextDataAndLDJSON(t *testing.T) {
	sampleHTML := `<!DOCTYPE html>
<html>
<head>
<script type="application/ld+json">
{
  "@type": "Book",
  "name": "Designing Data-Intensive Applications",
  "author": [{"name": "Martin Kleppmann"}],
  "isbn": "9781449373320",
  "inLanguage": "English",
  "image": "https://images-na.ssl-images-amazon.com/images/S/compressed.photo.goodreads.com/books/1415816873i/23463279.jpg"
}
</script>
<script id="__NEXT_DATA__" type="application/json">
{
  "props": {
    "pageProps": {
      "apolloState": {
        "Contributor:1": {"name": "Martin Kleppmann"},
        "Series:99": {"title": "O'Reilly Data Series"},
        "Book:23463279": {
          "title": "Designing Data-Intensive Applications",
          "description": "<p>Data is at the center of many challenges in system design.</p><br/>Highly scalable systems.",
          "imageUrl": "https://images-na.ssl-images-amazon.com/images/S/compressed.photo.goodreads.com/books/1415816873i/23463279._SX50_.jpg",
          "bookSeries": [{"userPosition": "1", "series": {"__ref": "Series:99"}}],
          "bookGenres": [{"genre": {"name": "Computer Science"}}, {"genre": {"name": "Programming"}}],
          "details": {
            "publisher": "O'Reilly Media",
            "isbn13": "9781449373320",
            "language": {"name": "English"},
            "publicationTime": 1489622400000
          },
          "primaryContributorEdge": {"node": {"__ref": "Contributor:1"}}
        }
      }
    }
  }
}
</script>
</head>
<body></body>
</html>`

	cand := ParseGoodreadsHTML(sampleHTML, "https://www.goodreads.com/book/show/23463279-designing-data-intensive-applications")
	if cand == nil {
		t.Fatal("expected non-nil candidate")
	}
	if cand.Title != "Designing Data-Intensive Applications" {
		t.Errorf("unexpected title: %q", cand.Title)
	}
	if len(cand.Authors) != 1 || cand.Authors[0] != "Martin Kleppmann" {
		t.Errorf("unexpected authors: %+v", cand.Authors)
	}
	if cand.Series != "O'Reilly Data Series" || cand.SeriesIndex != 1 {
		t.Errorf("unexpected series: %q #%v", cand.Series, cand.SeriesIndex)
	}
	if cand.Publisher != "O'Reilly Media" {
		t.Errorf("unexpected publisher: %q", cand.Publisher)
	}
	if cand.Language != "en" {
		t.Errorf("unexpected language: %q", cand.Language)
	}
	if cand.ISBN != "9781449373320" {
		t.Errorf("unexpected ISBN: %q", cand.ISBN)
	}
	if cand.PubDate != "2017-03-16" {
		t.Errorf("unexpected pub_date: %q", cand.PubDate)
	}
	if strings.Contains(cand.CoverURL, "_SX50_") {
		t.Errorf("expected small Goodreads thumbnail suffix to be stripped: %q", cand.CoverURL)
	}
	if len(cand.Tags) != 2 || cand.Tags[0] != "Computer Science" {
		t.Errorf("unexpected tags: %+v", cand.Tags)
	}
	if strings.Contains(cand.Description, "<p>") {
		t.Errorf("expected HTML tags to be stripped from description: %q", cand.Description)
	}
}

func TestSearchProvidersMocked(t *testing.T) {
	gbServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "q=isbn%3A9780134685991") {
			t.Errorf("expected isbn: query, got %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{
			"items": [{
				"id": "gb1",
				"volumeInfo": {
					"title": "Effective Java",
					"authors": ["Joshua Bloch"],
					"publisher": "Addison-Wesley",
					"publishedDate": "2018",
					"description": "<b>Best practices</b> for Java.",
					"categories": ["Computers / Programming"],
					"language": "en",
					"infoLink": "https://books.google.com/gb1",
					"industryIdentifiers": [{"type": "ISBN_13", "identifier": "9780134685991"}],
					"imageLinks": {"thumbnail": "http://books.google.com/cover?id=gb1&edge=curl"}
				}
			}]
		}`))
	}))
	defer gbServer.Close()

	olServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"docs": [{
				"key": "/works/OL123W",
				"title": "Effective Java",
				"author_name": ["Joshua Bloch"],
				"first_publish_year": 2018,
				"publisher": ["Addison-Wesley Professional"],
				"language": ["eng"],
				"subject": ["Java (Computer program language)", "Accessible book"],
				"isbn": ["9780134685991"],
				"cover_i": 8231856
			}]
		}`))
	}))
	defer olServer.Close()

	grServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/book/auto_complete" {
			_, _ = w.Write([]byte(`[{
				"bookId": "34927404",
				"bookTitleBare": "Effective Java",
				"bookUrl": "/book/show/34927404-effective-java",
				"imageUrl": "https://example.com/gr._SX50_.jpg",
				"author": {"name": "Joshua Bloch"}
			}]`))
			return
		}
		_, _ = w.Write([]byte(`<html><head>
			<meta property="og:title" content="Effective Java"/>
			<meta property="og:description" content="Definitive guide"/>
			<meta property="og:image" content="https://example.com/cover.jpg"/>
		</head></html>`))
	}))
	defer grServer.Close()

	client := &Client{
		HTTPClient:       gbServer.Client(),
		GoogleBooksBase:  gbServer.URL,
		OpenLibraryBase:  olServer.URL,
		OpenLibraryCover: "https://covers.openlibrary.org",
		GoodreadsBase:    grServer.URL,
	}

	res, err := client.Search(context.Background(), "978-0-13-468599-1", "all")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(res.Items) != 3 {
		t.Fatalf("expected 3 items (1 GR + 1 GB + 1 OL), got %d", len(res.Items))
	}

	grItem := res.Items[0]
	if grItem.Source != "goodreads" || grItem.CoverURL != "https://example.com/gr.jpg" {
		t.Errorf("unexpected Goodreads search item: %+v", grItem)
	}

	gbItem := res.Items[1]
	if gbItem.Source != "google_books" || gbItem.CoverURL != "https://books.google.com/cover?id=gb1" {
		t.Errorf("unexpected Google Books item: %+v", gbItem)
	}
	if gbItem.Description != "Best practices for Java." {
		t.Errorf("unexpected cleaned description: %q", gbItem.Description)
	}

	olItem := res.Items[2]
	if olItem.Source != "open_library" || olItem.Language != "en" {
		t.Errorf("unexpected Open Library item: %+v", olItem)
	}
	if olItem.CoverURL != "https://covers.openlibrary.org/b/id/8231856-L.jpg" {
		t.Errorf("unexpected Open Library cover URL: %q", olItem.CoverURL)
	}
	if len(olItem.Tags) != 1 || olItem.Tags[0] != "Java (Computer program language)" {
		t.Errorf("expected noisy 'Accessible book' subject to be filtered out, got %+v", olItem.Tags)
	}

	// Test direct Goodreads URL lookup
	grRes, err := client.Search(context.Background(), "https://www.goodreads.com/book/show/34927404-effective-java", "all")
	if err != nil {
		t.Fatalf("Goodreads URL search failed: %v", err)
	}
	if len(grRes.Items) != 1 || grRes.Items[0].Title != "Effective Java" {
		t.Fatalf("unexpected Goodreads result: %+v", grRes)
	}
}
