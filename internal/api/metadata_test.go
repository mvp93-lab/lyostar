package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/lyostar/lyostar/internal/auth"
	"github.com/lyostar/lyostar/internal/database"
	"github.com/lyostar/lyostar/internal/metadata"
	"github.com/lyostar/lyostar/internal/scanner"
)

func TestMetadataSearchAndApplyCover(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "lyostar-meta-api-*")
	if err != nil {
		t.Fatalf("failed creating temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	booksDir := filepath.Join(tempDir, "books")
	dataDir := filepath.Join(tempDir, "data")
	uploadsDir := filepath.Join(dataDir, "uploads")
	coversDir := filepath.Join(dataDir, "cache", "covers")
	_ = os.MkdirAll(booksDir, 0755)
	_ = os.MkdirAll(uploadsDir, 0755)
	_ = os.MkdirAll(coversDir, 0755)

	db, err := database.Open(filepath.Join(dataDir, "app.db"))
	if err != nil {
		t.Fatalf("failed opening db: %v", err)
	}
	defer db.Close()

	// Create a valid 200x300 PNG cover served by mock remote server
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 200, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 200; x++ {
			img.Set(x, y, color.RGBA{R: 56, G: 189, B: 248, A: 255})
		}
	}
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("failed encoding test png: %v", err)
	}

	var remoteServer *httptest.Server
	remoteServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/volumes":
			_, _ = w.Write([]byte(`{
				"items": [{
					"id": "gb-test-1",
					"volumeInfo": {
						"title": "Châu Á Vận Hành",
						"authors": ["Joe Studwell"],
						"publisher": "NXB Thế Giới",
						"publishedDate": "2018",
						"description": "Kinh tế Đông Á",
						"categories": ["Economics"],
						"language": "vi",
						"imageLinks": {"thumbnail": "` + remoteServer.URL + `/cover.png"}
					}
				}]
			}`))
		case r.URL.Path == "/cover.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBuf.Bytes())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer remoteServer.Close()

	metaClient := &metadata.Client{
		HTTPClient:       remoteServer.Client(),
		GoogleBooksBase:  remoteServer.URL,
		OpenLibraryBase:  remoteServer.URL,
		OpenLibraryCover: remoteServer.URL,
		GoodreadsBase:    remoteServer.URL,
	}

	sc := scanner.New(booksDir, coversDir, db, uploadsDir)
	router := NewRouter(RouterConfig{
		DB:             db,
		Scanner:        sc,
		MetadataClient: metaClient,
		BooksDir:       booksDir,
		DataDir:        dataDir,
		UploadsDir:     uploadsDir,
		StaticFS: fstest.MapFS{
			"index.html": &fstest.MapFile{Data: []byte("<html></html>")},
		},
	})

	_, editorToken := createTestUserWithPerms(t, db, "editor", auth.RoleReader, auth.Permissions{
		CanRead: true, CanEdit: true,
	})
	_, readerToken := createTestUserWithPerms(t, db, "reader", auth.RoleReader, auth.Permissions{
		CanRead: true, CanEdit: false,
	})

	// Insert a dummy PDF book with no cover and poor title
	book, err := db.CreateBook(context.Background(), database.CreateBookParams{
		Title:       "unknown_scan_01",
		FilePath:    filepath.Join(uploadsDir, "unknown_scan_01.pdf"),
		FileSha256:  "deadbeefcafebabe0001",
		FileSize:    1024,
		Format:      "pdf",
		CoverPath:   "",
	})
	if err != nil {
		t.Fatalf("failed creating book: %v", err)
	}

	// 1. Reader without can_edit gets 403 on /api/metadata/search
	req := httptest.NewRequest(http.MethodGet, "/api/metadata/search?q=chau+a&source=google_books", nil)
	req.Header.Set("Authorization", "Bearer "+readerToken)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for user without can_edit, got %d", rr.Code)
	}

	// 2. Editor searches metadata successfully
	req = httptest.NewRequest(http.MethodGet, "/api/metadata/search?q=chau+a&source=google_books", nil)
	req.Header.Set("Authorization", "Bearer "+editorToken)
	rr = httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 from metadata search, got %d: %s", rr.Code, rr.Body.String())
	}

	var searchRes metadata.SearchResult
	if err := json.Unmarshal(rr.Body.Bytes(), &searchRes); err != nil {
		t.Fatalf("failed decoding search response: %v", err)
	}
	if len(searchRes.Items) != 1 || searchRes.Items[0].Title != "Châu Á Vận Hành" {
		t.Fatalf("unexpected metadata items: %+v", searchRes.Items)
	}

	// 3. Apply metadata + cover_url via PUT /api/books/{id}
	updatePayload, _ := json.Marshal(UpdateBookMetadataRequest{
		Title:       searchRes.Items[0].Title,
		Authors:     searchRes.Items[0].Authors,
		Tags:        searchRes.Items[0].Tags,
		Description: searchRes.Items[0].Description,
		Publisher:   searchRes.Items[0].Publisher,
		Language:    searchRes.Items[0].Language,
		PubDate:     searchRes.Items[0].PubDate,
		CoverURL:    searchRes.Items[0].CoverURL,
	})
	req = httptest.NewRequest(http.MethodPut, "/api/books/1", bytes.NewReader(updatePayload))
	req.Header.Set("Authorization", "Bearer "+editorToken)
	req.Header.Set("Content-Type", "application/json")
	rr = httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 from PUT /api/books/1, got %d: %s", rr.Code, rr.Body.String())
	}

	var updated BookDetailResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &updated); err != nil {
		t.Fatalf("failed decoding updated book: %v", err)
	}
	if !updated.HasCover || updated.CoverURL == "" {
		t.Fatalf("expected HasCover=true and CoverURL set, got %+v", updated)
	}

	expectedWebP := filepath.Join(coversDir, book.FileSha256+".webp")
	if _, err := os.Stat(expectedWebP); err != nil {
		t.Fatalf("expected cover WebP file at %s, err: %v", expectedWebP, err)
	}

	// 4. Verify GET /api/books/1/cover serves the saved WebP image
	req = httptest.NewRequest(http.MethodGet, "/api/books/1/cover", nil)
	req.Header.Set("Authorization", "Bearer "+editorToken)
	rr = httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 from GET /api/books/1/cover, got %d", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/webp" {
		t.Fatalf("expected Content-Type image/webp, got %q", ct)
	}
}
